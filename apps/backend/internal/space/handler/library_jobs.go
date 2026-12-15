package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/platform/web"
	"taeu.kr/cohesion/internal/space"
)

func (h *Handler) handleLibraryJobs(w http.ResponseWriter, r *http.Request, id int64, retry bool) *web.Error {
	method := http.MethodGet
	if retry {
		method = http.MethodPost
	}
	if r.Method != method {
		w.Header().Set("Allow", method)
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}
	if _, err := h.getSpace(r, id); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if h.libraryIndex == nil {
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Library index unavailable"}
	}
	if retry {
		if err := h.libraryIndex.Retry(r.Context(), id); err != nil {
			return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to retry library jobs", Err: err}
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	status, err := h.libraryIndex.Status(r.Context(), id)
	if err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to read library jobs", Err: err}
	}
	return writeJSON(w, http.StatusOK, status)
}

func (h *Handler) readableLibrarySpaces(ctx context.Context, username string) ([]*space.Space, *web.Error) {
	spaces, err := h.spaceService.GetLocalSpaces(ctx)
	if err != nil {
		return nil, &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Failed to get spaces",
			Err:     err,
		}
	}

	readableSpaces := make([]*space.Space, 0, len(spaces))

	allowed, err := h.accountService.AccessibleSpaceIDs(ctx, username, librarySpaceIDs(spaces), account.PermissionRead)
	if err != nil {
		return nil, &web.Error{Code: http.StatusInternalServerError, Message: "Failed to evaluate space access", Err: err}
	}
	for _, item := range spaces {
		if !allowed[item.ID] {
			continue
		}

		overlap, err := h.spaceService.OverlapsDownloadStorage(item.SpacePath)
		if overlap || err != nil {
			continue
		}
		readableSpaces = append(readableSpaces, item)
	}

	return readableSpaces, nil
}

func librarySpaceIDs(spaces []*space.Space) []int64 {
	ids := make([]int64, len(spaces))
	for i, sp := range spaces {
		ids[i] = sp.ID
	}
	return ids
}

func (h *Handler) handleLibraryActivity(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}
	spaces, accessErr := h.readableLibrarySpaces(r.Context(), claims.Username)
	if accessErr != nil {
		return accessErr
	}
	if h.libraryIndex == nil {
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Library index unavailable"}
	}
	report, err := h.libraryIndex.Activity(r.Context(), librarySpaceIDs(spaces))
	if err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to read library activity", Err: err}
	}
	if claims.Role != account.RoleAdmin {
		report.AdminAlerts = 0
	}
	return writeJSON(w, http.StatusOK, report)
}

func (h *Handler) handlePreviewStatus(w http.ResponseWriter, r *http.Request, id int64) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}
	if _, err := h.getSpace(r, id); err != nil {
		return err
	}
	var request struct {
		Paths []string `json:"paths"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := decoder.Decode(&request); err != nil || len(request.Paths) > 128 || decoder.Decode(new(any)) != io.EOF {
		return &web.Error{Code: http.StatusBadRequest, Message: "Expected up to 128 preview paths"}
	}
	if h.libraryIndex == nil {
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Library index unavailable"}
	}
	ready, err := h.libraryIndex.ReadyPreviews(r.Context(), id, request.Paths)
	if err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to read preview status", Err: err}
	}
	return writeJSON(w, http.StatusOK, map[string]any{"ready": ready})
}
