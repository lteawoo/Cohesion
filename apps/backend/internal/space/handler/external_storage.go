package handler

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/externalstorage"
	"taeu.kr/cohesion/internal/platform/web"
)

func (h *Handler) SetExternalStorage(storage *externalstorage.Manager) {
	h.externalStorage = storage
}

func externalStorageError(err error) *web.Error {
	switch {
	case errors.Is(err, externalstorage.ErrGoogleOAuthFile), errors.Is(err, externalstorage.ErrGoogleOAuthCallback):
		return &web.Error{Code: http.StatusBadRequest, Message: err.Error()}
	case errors.Is(err, externalstorage.ErrGoogleOAuthConfigured):
		return &web.Error{Code: http.StatusConflict, Message: "google_oauth_already_configured"}
	case errors.Is(err, externalstorage.ErrOAuthPending):
		return &web.Error{Code: http.StatusConflict, Message: "storage_oauth_pending"}
	case errors.Is(err, externalstorage.ErrOAuthCompleted):
		return &web.Error{Code: http.StatusConflict, Message: "storage_oauth_completed"}
	case errors.Is(err, externalstorage.ErrInvalid):
		return &web.Error{Code: http.StatusBadRequest, Message: "invalid_storage_selection"}
	case errors.Is(err, externalstorage.ErrConflict):
		return &web.Error{Code: http.StatusConflict, Message: "space_name_in_use"}
	case errors.Is(err, externalstorage.ErrAuth):
		return &web.Error{Code: http.StatusBadGateway, Message: "storage_authentication_failed"}
	case errors.Is(err, externalstorage.ErrPaused):
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "storage_paused"}
	case errors.Is(err, externalstorage.ErrUnavailable):
		return &web.Error{Code: http.StatusBadGateway, Message: "storage_unavailable"}
	case errors.Is(err, fs.ErrPermission):
		return &web.Error{Code: http.StatusForbidden, Message: "storage_permission_denied"}
	case errors.Is(err, fs.ErrNotExist):
		return &web.Error{Code: http.StatusNotFound, Message: "storage_item_not_found"}
	default:
		return &web.Error{Code: http.StatusInternalServerError, Message: "storage_operation_failed"}
	}
}

type remoteSpaceRequest struct {
	Kind         externalstorage.Kind    `json:"kind,omitempty"`
	GoogleState  string                  `json:"googleState,omitempty"`
	Name         string                  `json:"name"`
	Root         string                  `json:"root"`
	ConnectionID int64                   `json:"connectionId"`
	Config       *externalstorage.Config `json:"config,omitempty"`
}

func (h *Handler) handleExternalStorage(w http.ResponseWriter, r *http.Request) *web.Error {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok || claims.Role != account.RoleAdmin {
		return &web.Error{Code: http.StatusForbidden, Message: "Access denied"}
	}
	service := h.externalStorage
	if service == nil {
		return &web.Error{Code: http.StatusNotFound, Message: "External storage unavailable"}
	}
	resource := strings.TrimPrefix(r.URL.Path, "/api/external-storage/")
	ctx := r.Context()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	invalidBody := &web.Error{Code: http.StatusBadRequest, Message: "Invalid request body"}
	if strings.HasPrefix(resource, "google/") {
		return h.handleGoogleStorage(w, r, resource, claims.UserID, decoder)
	}
	switch {
	case resource == "capabilities" && r.Method == http.MethodGet:
		return writeJSON(w, http.StatusOK, map[string]bool{"googleDrive": service.GoogleEnabled()})
	case resource == "connections" && r.Method == http.MethodGet:
		items, err := service.List(ctx)
		if err != nil {
			return externalStorageError(err)
		}
		return writeJSON(w, http.StatusOK, items)
	case resource == "test" && r.Method == http.MethodPost:
		var config externalstorage.Config
		if decoder.Decode(&config) != nil {
			return invalidBody
		}
		entries, err := service.BrowseSMB(ctx, config, r.URL.Query().Get("path"))
		if err != nil {
			return externalStorageError(err)
		}
		return writeJSON(w, http.StatusOK, entries)
	case resource == "connections" && r.Method == http.MethodPost:
		var config externalstorage.Config
		if decoder.Decode(&config) != nil {
			return invalidBody
		}
		id, err := service.CreateConnection(ctx, config)
		h.auditStorage(r, "storage.connection.create", id, err)
		if err != nil {
			return externalStorageError(err)
		}
		return writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
	case resource == "spaces" && r.Method == http.MethodPost:
		var req remoteSpaceRequest
		if decoder.Decode(&req) != nil {
			return invalidBody
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || len(req.Name) > 100 || strings.ContainsRune(req.Name, 0) {
			return invalidBody
		}
		var id int64
		var err error
		switch req.Kind {
		case externalstorage.GoogleDrive:
			id, err = service.CreateGoogleSpace(ctx, claims.UserID, req.Name, req.Root, req.GoogleState, req.ConnectionID)
		case "", externalstorage.SMB:
			id, err = service.CreateSMBSpace(ctx, req.Name, req.Root, req.ConnectionID, req.Config)
		default:
			return externalStorageError(externalstorage.ErrInvalid)
		}
		h.auditStorage(r, "storage.space.create", req.ConnectionID, err)
		if err != nil {
			return externalStorageError(err)
		}
		return writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
	}

	prefix, ok := strings.CutPrefix(resource, "connections/")
	if !ok {
		return &web.Error{Code: http.StatusNotFound, Message: "Unknown external storage route"}
	}
	idText, action, _ := strings.Cut(prefix, "/")
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id < 1 {
		return &web.Error{Code: http.StatusBadRequest, Message: "Invalid connection ID"}
	}
	switch {
	case (action == "folders" || action == "test") && r.Method == http.MethodGet:
		items, err := service.BrowseConnection(ctx, id, r.URL.Query().Get("path"))
		if err != nil {
			return externalStorageError(err)
		}
		return writeJSON(w, http.StatusOK, items)
	case action == "" && r.Method == http.MethodPatch:
		var request struct {
			Paused   *bool   `json:"paused"`
			Password *string `json:"password"`
		}
		if decoder.Decode(&request) != nil || (request.Paused == nil) == (request.Password == nil) {
			return invalidBody
		}
		event := "storage.connection.pause"
		if request.Paused != nil {
			if !*request.Paused {
				event = "storage.connection.resume"
			}
			err = service.SetPaused(ctx, id, *request.Paused)
		} else {
			event = "storage.connection.credentials"
			err = service.UpdatePassword(ctx, id, *request.Password)
		}
		h.auditStorage(r, event, id, err)
		if err != nil {
			return externalStorageError(err)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	default:
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}
}

func (h *Handler) auditStorage(r *http.Request, action string, connectionID int64, err error) {
	if h.auditRecorder == nil {
		return
	}
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return
	}
	result := audit.ResultSuccess
	if err != nil {
		result = audit.ResultFailure
	}
	h.auditRecorder.RecordBestEffort(audit.Event{
		Actor: claims.Username, Action: action, Result: result,
		RequestID: strings.TrimSpace(r.Header.Get("X-Request-Id")),
		Metadata:  map[string]any{"connection_id": connectionID},
	})
}

func (h *Handler) handleRemoteBrowse(w http.ResponseWriter, r *http.Request, spaceID int64) *web.Error {
	if h.externalStorage == nil {
		return externalStorageError(externalstorage.ErrUnavailable)
	}
	if err := h.ensureSpacePermission(r, spaceID, account.PermissionRead); err != nil {
		return err
	}
	entries, err := h.externalStorage.Browse(r.Context(), spaceID, r.URL.Query().Get("path"))
	if err != nil {
		return externalStorageError(err)
	}
	return writeJSON(w, http.StatusOK, entries)
}

func (h *Handler) remoteFile(r *http.Request, spaceID int64, path string) (*externalstorage.ReadFile, *web.Error) {
	if h.externalStorage == nil {
		return nil, externalStorageError(externalstorage.ErrUnavailable)
	}
	if err := h.ensureSpacePermission(r, spaceID, account.PermissionRead); err != nil {
		return nil, err
	}
	file, err := h.externalStorage.Open(r.Context(), spaceID, path)
	if err != nil {
		return nil, externalStorageError(err)
	}
	return file, nil
}

func (h *Handler) handleRemoteDownload(w http.ResponseWriter, r *http.Request, spaceID int64, path string) *web.Error {
	file, webErr := h.remoteFile(r, spaceID, path)
	if webErr != nil {
		return webErr
	}
	defer file.Close()
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, no-store")
	if seekable, ok := file.ReadCloser.(io.ReadSeeker); ok {
		http.ServeContent(w, r, file.Name, file.ModTime, seekable)
	} else {
		if file.Size >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(file.Size, 10))
		}
		if _, err := io.Copy(w, file); err != nil {
			h.recordSpaceAudit(r, audit.Event{Action: "file.download", Result: audit.ResultFailure, Target: path}, spaceID)
			panic(http.ErrAbortHandler)
		}
	}
	h.recordSpaceAudit(r, audit.Event{Action: "file.download", Result: audit.ResultSuccess, Target: path}, spaceID)
	return nil
}

func (h *Handler) handleRemoteTicket(w http.ResponseWriter, r *http.Request, spaceID int64, path, username string) *web.Error {
	file, webErr := h.remoteFile(r, spaceID, path)
	if webErr != nil {
		return webErr
	}
	file.Close()
	ticket, err := h.issueDownloadTicket(username, path, file.Name, "file.download-ticket", &spaceID, "application/octet-stream", file.Size, false)
	if err != nil {
		return externalStorageError(err)
	}
	return writeJSON(w, http.StatusOK, map[string]string{
		"downloadUrl": "/api/downloads/" + ticket.Token,
		"fileName":    ticket.FileName,
		"expiresAt":   ticket.ExpiresAt.Format(time.RFC3339),
	})
}

func (h *Handler) handleGoogleStorage(w http.ResponseWriter, r *http.Request, resource string, actor int64, decoder *json.Decoder) *web.Error {
	service := h.externalStorage
	ctx := r.Context()
	switch {
	case resource == "google/configuration" && r.Method == http.MethodGet:
		w.Header().Set("Cache-Control", "no-store")
		return writeJSON(w, http.StatusOK, service.GoogleSetup())
	case resource == "google/configuration" && r.Method == http.MethodPost:
		var req struct {
			WebClient   json.RawMessage `json:"webClient"`
			CallbackURL string          `json:"callbackUrl"`
		}
		if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF {
			return externalStorageError(externalstorage.ErrGoogleOAuthFile)
		}
		setup, err := service.SaveGoogleSetup(ctx, req.WebClient, req.CallbackURL)
		h.auditStorage(r, "storage.google.configuration.create", 0, err)
		if err != nil {
			return externalStorageError(err)
		}
		w.Header().Set("Cache-Control", "no-store")
		return writeJSON(w, http.StatusCreated, setup)
	case resource == "google/start" && r.Method == http.MethodPost:
		var req struct {
			Name         string `json:"name"`
			ConnectionID int64  `json:"connectionId"`
		}
		if decoder.Decode(&req) != nil {
			return &web.Error{Code: http.StatusBadRequest, Message: "Invalid request body"}
		}
		state, loginURL, err := service.StartGoogle(ctx, actor, req.ConnectionID, req.Name)
		if err != nil {
			return externalStorageError(err)
		}
		w.Header().Set("Cache-Control", "no-store")
		return writeJSON(w, http.StatusOK, map[string]string{"state": state, "url": loginURL})
	case resource == "google/cancel" && r.Method == http.MethodPost:
		var req struct {
			State string `json:"state"`
		}
		if decoder.Decode(&req) != nil {
			return &web.Error{Code: http.StatusBadRequest, Message: "Invalid request body"}
		}
		if err := service.CancelGoogle(actor, req.State); err != nil {
			return externalStorageError(err)
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	case resource == "google/callback" && r.Method == http.MethodGet:
		query := r.URL.Query()
		err := service.CompleteGoogle(ctx, actor, query.Get("state"), query.Get("code"))
		h.auditStorage(r, "storage.google.oauth", 0, err)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>Google Drive</title><p>Google Drive authorization failed. Return to Cohesion.</p>")
			return nil
		}
		_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>Google Drive</title><p>Google Drive authorization complete. Return to Cohesion.</p><script>window.close()</script>")
		return nil
	case resource == "google/status" && r.Method == http.MethodGet:
		ready, err := service.GoogleStatus(actor, r.URL.Query().Get("state"))
		if err != nil {
			return externalStorageError(err)
		}
		w.Header().Set("Cache-Control", "no-store")
		return writeJSON(w, http.StatusOK, map[string]bool{"ready": ready})
	case resource == "google/folders" && r.Method == http.MethodPost:
		var req struct {
			State string `json:"state"`
			Path  string `json:"path"`
		}
		if decoder.Decode(&req) != nil {
			return &web.Error{Code: http.StatusBadRequest, Message: "Invalid request body"}
		}
		folders, err := service.BrowseGoogleDraft(ctx, actor, req.State, req.Path)
		if err != nil {
			return externalStorageError(err)
		}
		return writeJSON(w, http.StatusOK, folders)
	case resource == "google/connections" && r.Method == http.MethodPost:
		var req struct {
			State string `json:"state"`
		}
		if decoder.Decode(&req) != nil {
			return &web.Error{Code: http.StatusBadRequest, Message: "Invalid request body"}
		}
		id, err := service.CreateGoogleConnection(ctx, actor, req.State)
		h.auditStorage(r, "storage.connection.create", id, err)
		if err != nil {
			return externalStorageError(err)
		}
		return writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
	default:
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}
}
