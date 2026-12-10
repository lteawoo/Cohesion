package handler

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/platform/web"
)

// A settings reload creates a new HTTP handler in the same process. The
// shared store keeps existing tickets and their expiry cleanup together.
type downloadTicketStore struct {
	mu      sync.Mutex
	byToken map[string]downloadTicket
}

func newDownloadTicketStore() *downloadTicketStore {
	return &downloadTicketStore{byToken: make(map[string]downloadTicket)}
}

func (s *downloadTicketStore) cleanup(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanupLocked(now)
}

type downloadTicket struct {
	Token          string
	Owner          string
	FilePath       string
	FileName       string
	Action         string
	SpaceID        *int64
	ContentType    string
	ContentSize    int64
	RemoveAfterUse bool
	ExpiresAt      time.Time
}

func generateDownloadTicketToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func (h *Handler) issueDownloadTicket(
	owner string,
	filePath string,
	fileName string,
	action string,
	spaceID *int64,
	contentType string,
	contentSize int64,
	removeAfterUse bool,
) (*downloadTicket, error) {
	token, err := generateDownloadTicketToken()
	if err != nil {
		return nil, err
	}

	now := time.Now()
	ticket := downloadTicket{
		Token:          token,
		Owner:          owner,
		FilePath:       filePath,
		FileName:       fileName,
		Action:         strings.TrimSpace(action),
		SpaceID:        spaceID,
		ContentType:    contentType,
		ContentSize:    contentSize,
		RemoveAfterUse: removeAfterUse,
		ExpiresAt:      now.Add(h.downloadTicketTTL),
	}
	if ticket.Action == "" {
		ticket.Action = "file.download-ticket"
	}

	h.ticketStore.mu.Lock()
	defer h.ticketStore.mu.Unlock()
	h.ticketStore.cleanupLocked(now)
	h.ticketStore.byToken[token] = ticket
	return &ticket, nil
}

func (s *downloadTicketStore) cleanupLocked(now time.Time) {
	for token, ticket := range s.byToken {
		if ticket.ExpiresAt.After(now) {
			continue
		}
		if ticket.RemoveAfterUse && ticket.FilePath != "" {
			if err := os.Remove(ticket.FilePath); err != nil && !os.IsNotExist(err) {
				continue
			}
		}
		delete(s.byToken, token)
	}
}

func (h *Handler) getDownloadTicketForOwner(token string, owner string) (*downloadTicket, *web.Error) {
	h.ticketStore.mu.Lock()
	defer h.ticketStore.mu.Unlock()

	now := time.Now()
	h.ticketStore.cleanupLocked(now)

	ticket, ok := h.ticketStore.byToken[token]
	if !ok || !ticket.ExpiresAt.After(now) {
		return nil, &web.Error{Code: http.StatusNotFound, Message: "Download ticket not found"}
	}
	if ticket.Owner != owner {
		ticketCopy := ticket
		return &ticketCopy, &web.Error{Code: http.StatusForbidden, Message: "Download ticket access denied"}
	}

	ticketCopy := ticket
	return &ticketCopy, nil
}

func (h *Handler) handleDownloadByTicket(w http.ResponseWriter, r *http.Request) *web.Error {
	if r.Method != http.MethodGet {
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}

	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}

	token := strings.TrimPrefix(r.URL.Path, "/api/downloads/")
	if token == "" || strings.Contains(token, "/") {
		return &web.Error{Code: http.StatusBadRequest, Message: "Invalid download ticket"}
	}

	ticket, webErr := h.getDownloadTicketForOwner(token, claims.Username)
	if webErr != nil {
		if webErr.Code == http.StatusForbidden {
			r = h.recordDownloadTicketDeniedAudit(r, ticket)
		}
		return webErr
	}
	if ticket.SpaceID == nil || h.accountService == nil {
		return &web.Error{Code: 403, Message: "Download ticket access denied"}
	}
	if e := h.ensureSpacePermission(r, *ticket.SpaceID, account.PermissionRead); e != nil {
		if e.Code == 403 {
			h.recordDownloadTicketDeniedAudit(r, ticket)
		}
		return e
	}
	var file *os.File
	var err error
	if ticket.Action == "file.download-ticket" && !ticket.RemoveAfterUse {
		data, e := h.lookupSpace(r, *ticket.SpaceID)
		if e != nil {
			return e
		}
		if data.SourceKind != "" {
			return h.handleRemoteDownload(w, r, *ticket.SpaceID, ticket.FilePath)
		}
		if e := h.checkDownloadStorage(ticket.FilePath); e != nil {
			return e
		}
		file, err = spaceTree(data.SpacePath).openFile(filepath.Clean(ticket.FilePath))
	} else {
		if _, e := h.getSpace(r, *ticket.SpaceID); e != nil {
			return e
		}
		file, err = os.Open(ticket.FilePath)
	}
	if err != nil {
		return storageAccessWebError(err, "Download file not found", "Failed to open download file")
	}
	defer file.Close()

	fileInfo, err := file.Stat()
	if err != nil {
		return storageAccessWebError(err, "Download file not found", "Failed to inspect download file")
	}

	serveAttachmentContent(w, r, file, fileInfo, ticket.FileName, ticket.ContentType)
	return nil
}

func (h *Handler) recordDownloadTicketDeniedAudit(r *http.Request, ticket *downloadTicket) *http.Request {
	if h.auditRecorder == nil || auth.DeniedAuditRecorded(r.Context()) {
		return r
	}

	action := "file.download-ticket"
	target := "download-ticket"
	var spaceID *int64
	if ticket != nil {
		if strings.TrimSpace(ticket.Action) != "" {
			action = strings.TrimSpace(ticket.Action)
		}
		if strings.TrimSpace(ticket.FileName) != "" {
			target = strings.TrimSpace(ticket.FileName)
		}
		spaceID = ticket.SpaceID
	}

	event := audit.Event{
		Action:    action,
		Result:    audit.ResultDenied,
		Target:    target,
		RequestID: strings.TrimSpace(r.Header.Get("X-Request-Id")),
		SpaceID:   spaceID,
		Metadata: map[string]any{
			"reason": "ticket_access_denied",
			"code":   "download.ticket_access_denied",
			"status": http.StatusForbidden,
		},
	}
	if claims, ok := auth.ClaimsFromContext(r.Context()); ok {
		event.Actor = claims.Username
	}

	h.auditRecorder.RecordBestEffort(event)
	return r.WithContext(auth.WithDeniedAuditRecorded(r.Context()))
}
