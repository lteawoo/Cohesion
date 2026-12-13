package handler

import (
	"net/http"
	"strconv"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/web"
)

func (h *Handler) handleLibraryProcessing(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}
	// Authentication middleware reloads the account and sets its current role on every request.
	if claims.Role != account.RoleAdmin {
		return &web.Error{Code: http.StatusForbidden, Message: "Administrator access required"}
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}
	if h.libraryIndex == nil {
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Library index unavailable"}
	}
	if raw := r.PathValue("id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return &web.Error{Code: http.StatusBadRequest, Message: "Invalid space ID"}
		}
		if _, err := h.getSpace(r, id); err != nil {
			return err
		}
		q := r.URL.Query()
		limit := 50
		if q.Has("limit") {
			limit, err = strconv.Atoi(q.Get("limit"))
			if err != nil || limit < 1 || limit > libraryindex.MaxFailurePage {
				return &web.Error{Code: http.StatusBadRequest, Message: "Invalid page size"}
			}
		}
		after, ok := libraryindex.ParseFailureCursor(q.Get("cursor"))
		if !ok {
			return &web.Error{Code: http.StatusBadRequest, Message: "Invalid cursor"}
		}
		page, err := h.libraryIndex.ProcessingFailures(r.Context(), id, after, limit)
		if err != nil {
			return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to read processing failures", Err: err}
		}
		return writeJSON(w, http.StatusOK, page)
	}
	spaces, err := h.libraryIndex.ProcessingSpaces(r.Context(), h.spaceService.OverlapsDownloadStorage)
	if err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to read processing status", Err: err}
	}
	slots, err := h.libraryIndex.Workers(r.Context())
	if err != nil {
		return &web.Error{Code: 503, Message: "Worker settings unavailable"}
	}
	return writeJSON(w, http.StatusOK, struct {
		Slots           int                            `json:"slots"`
		FFmpegAvailable bool                           `json:"ffmpegAvailable"`
		Spaces          []libraryindex.ProcessingSpace `json:"spaces"`
	}{slots, ThumbnailToolSignature() != "", spaces})
}
