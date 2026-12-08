package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/platform/web"
)

func recentRequest(w http.ResponseWriter, r *http.Request, method string) (*auth.Claims, *web.Error) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != method {
		w.Header().Set("Allow", method)
		return nil, &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok || claims.UserID <= 0 {
		return nil, &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}
	return claims, nil
}

func (h *Handler) handleRecentFiles(w http.ResponseWriter, r *http.Request) *web.Error {
	claims, webErr := recentRequest(w, r, http.MethodGet)
	if webErr != nil {
		return webErr
	}
	kind := r.URL.Query().Get("kind")
	if kind != "added" && kind != "opened" && kind != "continue" {
		return &web.Error{Code: http.StatusBadRequest, Message: "Expected added, opened or continue"}
	}
	spaces, webErr := h.readableLibrarySpaces(r.Context(), claims.Username)
	if webErr != nil {
		return webErr
	}
	if h.libraryIndex == nil {
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Library index unavailable"}
	}
	ids := librarySpaceIDs(spaces)
	if kind == "continue" {
		items, err := h.libraryIndex.ContinueFiles(r.Context(), claims.UserID, ids)
		if err != nil {
			return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to read continue files", Err: err}
		}
		return writeJSON(w, http.StatusOK, map[string]any{"items": items})
	}
	items, err := h.libraryIndex.Recent(r.Context(), kind, claims.UserID, ids, 80)
	if err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to read recent files", Err: err}
	}
	return writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) handleRecordOpened(w http.ResponseWriter, r *http.Request) *web.Error {
	claims, webErr := recentRequest(w, r, http.MethodPost)
	if webErr != nil {
		return webErr
	}
	var request struct {
		SpaceID int64  `json:"spaceId"`
		Path    string `json:"path"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || decoder.Decode(new(any)) != io.EOF || request.SpaceID <= 0 || request.Path == "" {
		return &web.Error{Code: http.StatusBadRequest, Message: "Expected a space and file path"}
	}
	if webErr := h.ensureSpacePermission(r, request.SpaceID, account.PermissionRead); webErr != nil {
		return webErr
	}
	sp, webErr := h.getSpace(r, request.SpaceID)
	if webErr != nil {
		return webErr
	}
	local, err := filepath.Localize(request.Path)
	if err != nil || strings.Contains("/"+request.Path, "/.") {
		return &web.Error{Code: http.StatusForbidden, Message: "Access denied: invalid path"}
	}
	path, webErr := h.resolveDownloadPath(sp.SpacePath, local)
	if webErr != nil {
		return webErr
	}
	file, err := spaceTree(sp.SpacePath).openFile(path)
	if err != nil {
		return storageAccessWebError(err, "File not found", "Failed to open file")
	}
	defer file.Close()
	if h.libraryIndex == nil {
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Library index unavailable"}
	}
	if err := h.libraryIndex.RecordOpened(r.Context(), claims.UserID, request.SpaceID, request.Path); err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to record opened file", Err: err}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
