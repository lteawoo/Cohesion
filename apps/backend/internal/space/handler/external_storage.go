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
	switch {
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
		id, err := service.CreateSMBSpace(ctx, req.Name, req.Root, req.ConnectionID, req.Config)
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
