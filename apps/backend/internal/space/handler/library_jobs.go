package handler

import (
	"net/http"

	"taeu.kr/cohesion/internal/platform/web"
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
