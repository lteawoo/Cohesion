package handler

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/browse"
	"taeu.kr/cohesion/internal/externalstorage"
	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/apiroute"
	"taeu.kr/cohesion/internal/platform/web"
	"taeu.kr/cohesion/internal/space"
)

// BrowseService 인터페이스 정의 (browse handler 의존성)
type BrowseService interface {
	ListSpaceDirectory(ctx context.Context, root, path string, directoriesOnly bool) ([]browse.FileInfo, error)
}

type SpaceAccessService interface {
	AccessibleSpaceIDs(context.Context, string, []int64, account.Permission) (map[int64]bool, error)
	CanAccessSpaceByID(ctx context.Context, username string, spaceID int64, required account.Permission) (bool, error)
}

type SpaceMembershipService interface {
	ListSpaceMembers(ctx context.Context, spaceID int64) ([]*account.SpaceMember, error)
	ReplaceSpaceMembers(ctx context.Context, spaceID int64, permissions []*account.UserSpacePermission) error
}

type SearchIndexService interface {
	SearchPage(ctx context.Context, spaceIDs []int64, options space.SearchOptions, limit int) ([]space.SearchIndexResult, error)
	MarkSpaceDirty(ctx context.Context, spaceID int64) error
	MarkAllDirty(ctx context.Context) error
}

type Handler struct {
	storage           storageJobs
	batches           listingBatches
	listings          listingSnapshots
	externalStorage   *externalstorage.Manager
	installChannel    string
	libraryIndex      *libraryindex.Service
	playback          playbackService
	canShareFiles     func(context.Context, int64, int64) (bool, error)
	canReceiveFiles   func(context.Context, int64, int64) (bool, error)
	spaceService      *space.Service
	quotaService      *space.QuotaService
	trashService      *space.TrashService
	browseService     BrowseService
	accountService    SpaceAccessService
	searchIndexer     SearchIndexService
	ticketStore       *downloadTicketStore
	downloadTicketTTL time.Duration
	archiveDownloads  *archiveDownloadManager
	transferRuntime   *TransferRuntime
	auditRecorder     audit.Recorder
	moveRename        func(*os.Root, string, *os.Root, string, bool) error
}

func (h *Handler) lockTransferSpaces(sourceID, destinationID int64) func() {
	return h.spaceService.LockWrites(sourceID, destinationID)
}

type spaceResponse struct {
	SourceKind             string  `json:"source_kind,omitempty"`
	CanWriteFiles          bool    `json:"can_write_files"`
	CanManageDownloadLinks bool    `json:"can_manage_download_links"`
	ID                     int64   `json:"id"`
	SpaceName              string  `json:"space_name"`
	Icon                   *string `json:"icon,omitempty"`
	SpaceCategory          *string `json:"space_category,omitempty"`
	QuotaBytes             *int64  `json:"quota_bytes,omitempty"`
}

type spaceRootValidationErrorResponse struct {
	Error string                        `json:"error"`
	Code  space.SpaceRootValidationCode `json:"code,omitempty"`
}

// 의존성 주입 생성자 생성
func NewHandler(spaceService *space.Service, browseService BrowseService, accountService SpaceAccessService, trashService ...*space.TrashService) *Handler {
	var resolvedTrashService *space.TrashService
	if len(trashService) > 0 {
		resolvedTrashService = trashService[0]
	}

	return &Handler{
		spaceService:      spaceService,
		quotaService:      space.NewQuotaService(spaceService),
		trashService:      resolvedTrashService,
		browseService:     browseService,
		accountService:    accountService,
		ticketStore:       newDownloadTicketStore(),
		downloadTicketTTL: 5 * time.Minute,
		archiveDownloads:  newArchiveDownloadManager(defaultArchiveDownloadWorkerLimit, defaultArchiveDownloadTTL),
	}
}

func (h *Handler) SetDownloadLinkAccess(check func(context.Context, int64, int64) (bool, error)) {
	h.canShareFiles = check
}

func (h *Handler) SetFileRequestAccess(check func(context.Context, int64, int64) (bool, error)) {
	h.canReceiveFiles = check
}

func (h *Handler) SetAuditRecorder(recorder audit.Recorder) {
	h.auditRecorder = recorder
}

func (h *Handler) SetLibraryIndex(index *libraryindex.Service) {
	h.libraryIndex = index
	h.searchIndexer = index
}

func newSpaceResponse(item *space.Space) spaceResponse {
	return spaceResponse{
		SourceKind:    item.SourceKind,
		ID:            item.ID,
		SpaceName:     item.SpaceName,
		Icon:          item.Icon,
		SpaceCategory: item.SpaceCategory,
		QuotaBytes:    item.QuotaBytes,
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) *web.Error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Failed to encode response",
			Err:     err,
		}
	}
	return nil
}

func spaceRootValidationStatusCode(result space.SpaceRootValidationResult) int {
	switch result.Code {
	case space.SpaceRootValidationCodePermissionDenied, space.SpaceRootValidationCodeReservedStorageOverlap:
		return http.StatusForbidden
	default:
		return http.StatusBadRequest
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("/api/shared-file", web.Handler(h.handleSharedFile))
	mux.Handle("/api/file-drop", web.Handler(h.handleFileDrop))
	mux.Handle("/api/me/shares", web.Handler(h.handleMyShares))
	mux.Handle("/api/me/shares/{kind}/{id}", web.Handler(h.handleMyShares))
	mux.Handle("/api/me/shares/history/{kind}/{id}", web.Handler(h.handleMyShares))
	mux.Handle("/api/spaces", web.Handler(h.handleSpaces))
	mux.Handle("/api/spaces/validate-root", web.Handler(h.handleValidateSpaceRoot))
	mux.Handle("/api/spaces/", web.Handler(h.handleSpaceByID))
	mux.Handle("/api/external-storage/", web.Handler(h.handleExternalStorage))
	mux.Handle("/api/external-tools", web.Handler(h.handleExternalTools))
	mux.Handle("/api/external-tools/ffmpeg/{action}", web.Handler(h.handleExternalTools))
	mux.Handle("/api/library/processing", web.Handler(h.handleLibraryProcessing))
	mux.Handle("/api/library/processing/{id}/failures", web.Handler(h.handleLibraryProcessing))
	mux.Handle("/api/library/favorites", web.Handler(h.handleFavorites))
	mux.Handle("/api/library/storage", web.Handler(h.handleStorage))
	mux.Handle("/api/library/storage/trash", web.Handler(h.handleStorageTrash))
	mux.Handle("/api/library/progress/query", web.Handler(h.handleQueryProgress))
	mux.Handle("/api/library/progress", web.Handler(h.handleSaveProgress))
	mux.Handle("/api/library/recent", web.Handler(h.handleRecentFiles))
	mux.Handle("/api/library/recent/opened", web.Handler(h.handleRecordOpened))
	mux.Handle("/api/library/index", web.Handler(h.handleLibraryControls))
	mux.Handle("/api/library/workers", web.Handler(h.handleLibraryControls))
	mux.Handle("/api/library/connection", web.Handler(h.handleLibraryConnection))
	mux.Handle("/api/library/activity", web.Handler(h.handleLibraryActivity))
	mux.Handle("/api/search/files", web.Handler(h.handleSearchFiles))
	mux.Handle("/api/downloads/", web.Handler(h.handleDownloadByTicket))
}

// handleSpaces는 HTTP 메서드에 따라 요청을 라우팅합니다
func (h *Handler) handleSpaces(w http.ResponseWriter, r *http.Request) *web.Error {
	switch r.Method {
	case http.MethodGet:
		return h.handleGetSpaces(w, r)
	case http.MethodPost:
		return h.handleCreateSpace(w, r)
	default:
		return &web.Error{
			Code:    http.StatusMethodNotAllowed,
			Message: "Method not allowed",
			Err:     nil,
		}
	}
}

// Space 목록 조회
func (h *Handler) handleGetSpaces(w http.ResponseWriter, r *http.Request) *web.Error {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{
			Code:    http.StatusUnauthorized,
			Message: "Unauthorized",
		}
	}

	spaces, err := h.spaceService.GetAllSpaces(r.Context())

	if err != nil {
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Failed to get spaces",
			Err:     err,
		}
	}

	filteredSpaces := make([]*space.Space, 0, len(spaces))
	for _, item := range spaces {
		allowed, err := h.accountService.CanAccessSpaceByID(r.Context(), claims.Username, item.ID, account.PermissionRead)
		if err != nil {
			return &web.Error{
				Code:    http.StatusInternalServerError,
				Message: "Failed to evaluate space access",
				Err:     err,
			}
		}
		if allowed {
			filteredSpaces = append(filteredSpaces, item)
		}
	}

	response := make([]spaceResponse, 0, len(filteredSpaces))
	for _, item := range filteredSpaces {
		row := newSpaceResponse(item)
		if item.SourceKind == "" && h.canReceiveFiles != nil {
			row.CanWriteFiles, err = h.canReceiveFiles(r.Context(), claims.UserID, item.ID)
			if err != nil {
				return &web.Error{Code: 500, Message: "Failed to evaluate space access", Err: err}
			}
		}
		if item.SourceKind == "" && h.canShareFiles != nil {
			row.CanManageDownloadLinks, err = h.canShareFiles(r.Context(), claims.UserID, item.ID)
			if err != nil {
				return &web.Error{Code: 500, Message: "Failed to evaluate space access", Err: err}
			}
		}
		response = append(response, row)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(response)

	return nil
}

// handleCreateSpace는 새로운 Space를 생성합니다
func (h *Handler) handleCreateSpace(w http.ResponseWriter, r *http.Request) *web.Error {
	// 요청 본문 파싱
	var req space.CreateSpaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return &web.Error{
			Code:    http.StatusBadRequest,
			Message: "Invalid request body",
			Err:     err,
		}
	}
	defer r.Body.Close()

	// 서비스 호출
	createdSpace, err := h.spaceService.CreateSpace(r.Context(), &req)
	if err != nil {
		var rootValidationErr *space.SpaceRootValidationError
		if errors.As(err, &rootValidationErr) {
			result := rootValidationErr.Result()
			return writeJSON(w, spaceRootValidationStatusCode(result), spaceRootValidationErrorResponse{
				Error: result.Message,
				Code:  result.Code,
			})
		}

		// 에러 타입에 따라 상태 코드 결정
		statusCode := http.StatusInternalServerError
		message := "Failed to create Space"
		if strings.Contains(err.Error(), "validation failed") {
			statusCode = http.StatusBadRequest
			message = "Invalid Space request"
		} else if strings.Contains(err.Error(), "already exists") {
			statusCode = http.StatusConflict
			message = "Space already exists"
		}

		return &web.Error{
			Code:    statusCode,
			Message: message,
			Err:     err,
		}
	}

	// 응답 생성
	response := space.CreateSpaceResponse{
		ID:        createdSpace.ID,
		SpaceName: createdSpace.SpaceName,
		Message:   "Space created successfully",
	}

	if h.searchIndexer != nil {
		if err := h.searchIndexer.MarkSpaceDirty(r.Context(), createdSpace.ID); err != nil {
			return &web.Error{
				Code:    http.StatusInternalServerError,
				Message: "Failed to update search index state",
				Err:     err,
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(response)

	return nil
}

func (h *Handler) handleValidateSpaceRoot(w http.ResponseWriter, r *http.Request) *web.Error {
	if r.Method != http.MethodPost {
		return &web.Error{
			Code:    http.StatusMethodNotAllowed,
			Message: "Method not allowed",
			Err:     nil,
		}
	}

	var req space.ValidateSpaceRootRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return &web.Error{
			Code:    http.StatusBadRequest,
			Message: "Invalid request body",
			Err:     err,
		}
	}
	defer r.Body.Close()

	result, err := h.spaceService.ValidateSpaceRoot(r.Context(), req.SpacePath)
	if err != nil {
		if strings.Contains(err.Error(), "validation failed") {
			return &web.Error{
				Code:    http.StatusBadRequest,
				Message: "Invalid Space request",
				Err:     err,
			}
		}
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Failed to validate Space root",
			Err:     err,
		}
	}

	return writeJSON(w, http.StatusOK, result)
}

// handleSpaceByID는 /api/spaces/{id} 요청을 처리합니다
func (h *Handler) handleSpaceByID(w http.ResponseWriter, r *http.Request) *web.Error {
	// /api/spaces (슬래시 없음) 요청은 handleSpaces로 리다이렉트
	if r.URL.Path == "/api/spaces" {
		return h.handleSpaces(w, r)
	}

	if r.URL.Path == "/api/spaces/usage" {
		return h.handleSpaceUsage(w, r)
	}
	route, ok := apiroute.ParseSpace(r.URL.Path)
	if !ok {
		return &web.Error{Code: http.StatusNotFound, Message: "Unknown space route"}
	}
	id := route.ID
	switch route.Resource {
	case "browse":
		if r.Method != http.MethodGet {
			return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
		}
		return h.handleSpaceBrowse(w, r, id)
	case "jobs", "jobs/retry":
		return h.handleLibraryJobs(w, r, id, route.Resource == "jobs/retry")
	case "preview-status":
		return h.handlePreviewStatus(w, r, id)
	case "preview":
		return h.handleFilePreview(w, r, id)
	case "quota":
		return h.handleSpaceQuota(w, r, id)
	case "members":
		return h.handleSpaceMembers(w, r, id)
	case "files":
		return h.handleSpaceFiles(w, r, id, route.FileAction)
	}

	switch r.Method {
	case http.MethodPatch:
		return h.handleUpdateSpace(w, r, id)
	case http.MethodDelete:
		return h.handleDeleteSpace(w, r, id)
	default:
		return &web.Error{
			Code:    http.StatusMethodNotAllowed,
			Message: "Method not allowed",
			Err:     nil,
		}
	}
}

func (h *Handler) handleSpaceMembers(w http.ResponseWriter, r *http.Request, spaceID int64) *web.Error {
	if h.accountService == nil {
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Space membership service unavailable",
		}
	}

	membershipService, ok := h.accountService.(SpaceMembershipService)
	if !ok {
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Space membership service unavailable",
		}
	}

	if _, err := h.spaceService.GetSpaceByID(r.Context(), spaceID); err != nil {
		return &web.Error{
			Code:    http.StatusNotFound,
			Message: "Space not found",
			Err:     err,
		}
	}

	switch r.Method {
	case http.MethodGet:
		members, err := membershipService.ListSpaceMembers(r.Context(), spaceID)
		if err != nil {
			return &web.Error{
				Code:    http.StatusInternalServerError,
				Message: "Failed to load space members",
				Err:     err,
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(members)
		return nil
	case http.MethodPut:
		var req struct {
			Members []*account.UserSpacePermission `json:"members"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return &web.Error{
				Code:    http.StatusBadRequest,
				Message: "Invalid request body",
				Err:     err,
			}
		}
		for _, member := range req.Members {
			if member != nil {
				member.SpaceID = spaceID
			}
		}
		if err := membershipService.ReplaceSpaceMembers(r.Context(), spaceID, req.Members); err != nil {
			h.recordSpaceAudit(r, audit.Event{
				Action: "space.members.replace",
				Result: audit.ResultFailure,
				Target: fmt.Sprintf("space:%d", spaceID),
				Metadata: map[string]any{
					"count":  len(req.Members),
					"reason": "replace_members_failed",
				},
			}, spaceID)
			if errors.Is(err, account.ErrManagementForbidden) {
				return &web.Error{Code: http.StatusForbidden, Message: "Forbidden"}
			}
			return &web.Error{
				Code:    http.StatusBadRequest,
				Message: "Failed to update space members",
				Err:     err,
			}
		}

		userIDs := make([]int64, 0, len(req.Members))
		permissions := make([]string, 0, len(req.Members))
		for _, member := range req.Members {
			if member == nil {
				continue
			}
			userIDs = append(userIDs, member.UserID)
			permissions = append(permissions, string(member.Permission))
		}
		h.recordSpaceAudit(r, audit.Event{
			Action: "space.members.replace",
			Result: audit.ResultSuccess,
			Target: fmt.Sprintf("space:%d", spaceID),
			Metadata: map[string]any{
				"count":       len(userIDs),
				"userIds":     userIDs,
				"permissions": permissions,
			},
		}, spaceID)
		w.WriteHeader(http.StatusNoContent)
		return nil
	default:
		return &web.Error{
			Code:    http.StatusMethodNotAllowed,
			Message: "Method not allowed",
		}
	}
}

func (h *Handler) handleUpdateSpace(w http.ResponseWriter, r *http.Request, id int64) *web.Error {
	var req space.UpdateSpaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return &web.Error{
			Code:    http.StatusBadRequest,
			Message: "Invalid request body",
			Err:     err,
		}
	}
	defer r.Body.Close()

	updatedSpace, err := h.spaceService.UpdateSpace(r.Context(), id, &req)
	if err != nil {
		statusCode := http.StatusInternalServerError
		message := "Failed to update Space"
		switch {
		case strings.Contains(err.Error(), "validation failed"):
			statusCode = http.StatusBadRequest
			message = "Invalid Space request"
		case strings.Contains(err.Error(), "already exists"):
			statusCode = http.StatusConflict
			message = "Space already exists"
		case strings.Contains(err.Error(), "not found"):
			statusCode = http.StatusNotFound
			message = "Space not found"
		}

		return &web.Error{
			Code:    statusCode,
			Message: message,
			Err:     err,
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(struct {
		spaceResponse
		Message string `json:"message"`
	}{
		spaceResponse: newSpaceResponse(updatedSpace),
		Message:       fmt.Sprintf("Space updated for '%s'", updatedSpace.SpaceName),
	}); err != nil {
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Failed to encode response",
			Err:     err,
		}
	}

	return nil
}

// handleDeleteSpace는 Space를 삭제합니다
func (h *Handler) handleDeleteSpace(w http.ResponseWriter, r *http.Request, id int64) *web.Error {
	unlock := h.lockTransferSpaces(id, id)
	defer unlock()
	if current, err := h.spaceService.GetSpaceByID(r.Context(), id); err == nil && h.quotaService.HasUploadStageWithin(current.SpacePath) {
		return &web.Error{Code: http.StatusConflict, Message: errActiveWrite.Error(), Err: errActiveWrite}
	}
	if err := h.spaceService.DeleteSpace(r.Context(), id); err != nil {
		statusCode := http.StatusInternalServerError
		message := "Failed to delete Space"
		if strings.Contains(err.Error(), "not found") {
			statusCode = http.StatusNotFound
			message = "Space not found"
		} else if strings.Contains(err.Error(), "invalid") {
			statusCode = http.StatusBadRequest
			message = "Invalid Space request"
		}

		return &web.Error{
			Code:    statusCode,
			Message: message,
			Err:     err,
		}
	}

	if h.searchIndexer != nil {
		if err := h.searchIndexer.MarkAllDirty(r.Context()); err != nil {
			return &web.Error{
				Code:    http.StatusInternalServerError,
				Message: "Failed to update search index state",
				Err:     err,
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{
		"message": "Space deleted successfully",
	})

	return nil
}

// isPathWithinSpace는 경로가 Space 내부에 있는지 검증 (디렉토리 트래버셜 방지)
func isPathWithinSpace(path, spacePath string) bool {
	cleanPath := filepath.Clean(path)
	cleanSpace := filepath.Clean(spacePath)

	// 상대 경로 계산
	rel, err := filepath.Rel(cleanSpace, cleanPath)
	if err != nil {
		return false
	}

	// ".."로 시작하면 Space 외부 경로
	return filepath.IsLocal(rel)
}

// handleSpaceBrowse는 Space 내부 디렉토리 탐색을 처리
func (h *Handler) handleSpaceBrowse(w http.ResponseWriter, r *http.Request, spaceID int64) *web.Error {
	spaceData, webErr := h.lookupSpace(r, spaceID)
	if webErr != nil {
		return webErr
	}

	if spaceData.SourceKind != "" {
		return h.handleRemoteBrowse(w, r, spaceID)
	}

	// 상대 경로 가져오기
	relativePath := r.URL.Query().Get("path")
	if err := ensurePathOutsideTrash(relativePath); err != nil {
		return &web.Error{
			Code:    http.StatusForbidden,
			Message: "Access denied: invalid path",
			Err:     err,
		}
	}

	// 절대 경로 계산
	absolutePath := filepath.Join(spaceData.SpacePath, relativePath)

	// 경로 검증 (디렉토리 트래버셜 방지)
	if !isPathWithinSpace(absolutePath, spaceData.SpacePath) {
		return &web.Error{
			Code:    http.StatusForbidden,
			Message: "Access denied: path is outside of Space",
		}
	}

	if webErr := h.checkDownloadStorage(absolutePath); webErr != nil {
		return webErr
	}

	// 디렉토리 목록 조회
	directoriesOnly := r.URL.Query().Get("directoriesOnly") == "1"
	base := r.Header.Get(listingHeader)
	claims, authenticated := auth.ClaimsFromContext(r.Context())
	shared := base != "" && !directoriesOnly && authenticated && claims != nil
	key := listingKey{space: spaceID, root: spaceData.SpacePath, path: relativePath}
	read := func(ctx context.Context) ([]browse.FileInfo, error) {
		return h.browseService.ListSpaceDirectory(ctx, key.root, absolutePath, directoriesOnly)
	}
	var files []browse.FileInfo
	var err error
	if shared {
		key.user = claims.UserID
		files, err = h.batches.list(r.Context(), key, read)
	} else {
		files, err = read(r.Context())
	}
	if r.Context().Err() != nil {
		return nil
	}
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &web.Error{
				Code:    http.StatusNotFound,
				Message: "Directory not found",
				Err:     err,
			}
		}
		if browse.IsPermissionError(err) {
			return &web.Error{
				Code:    http.StatusForbidden,
				Message: "Permission denied",
				Err:     err,
			}
		}
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Failed to list directory",
			Err:     err,
		}
	}

	w.Header().Add("Vary", listingHeader)
	if shared {
		w.Header().Set("Cache-Control", "private, no-store")
		token, delta := h.listings.update(key, base, files, time.Now())
		if token != "" {
			w.Header().Set(listingHeader, token)
		}
		if delta != nil {
			return writeBrowseResponse(w, r, delta, len(delta.Put))
		}
	}
	return writeBrowseList(w, r, files)
}

// Small responses rarely recover the CPU and allocation cost of dynamic gzip.
const browseCompressionThreshold = 1024

func writeBrowseList(w http.ResponseWriter, r *http.Request, files []browse.FileInfo) *web.Error {
	return writeBrowseResponse(w, r, files, len(files))
}

func writeBrowseResponse(w http.ResponseWriter, r *http.Request, files any, count int) *web.Error {
	w.Header().Add("Vary", "Accept-Encoding")
	encoding := web.PreferredEncoding(r.Header.Values("Accept-Encoding"), count >= browseCompressionThreshold)
	if encoding == "" {
		return &web.Error{Code: http.StatusNotAcceptable, Message: "No acceptable encoding"}
	}
	w.Header().Set("Content-Type", "application/json")
	var err error
	if encoding == "gzip" {
		w.Header().Set("Content-Encoding", "gzip")
		writer, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		err = json.NewEncoder(writer).Encode(files)
		if closeErr := writer.Close(); err == nil {
			err = closeErr
		}
	} else {
		err = json.NewEncoder(w).Encode(files)
	}
	if err != nil {
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Failed to encode response",
			Err:     err,
		}
	}

	return nil
}
