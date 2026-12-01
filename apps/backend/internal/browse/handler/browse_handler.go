package handler

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"

	"taeu.kr/cohesion/internal/browse"
	"taeu.kr/cohesion/internal/platform/web"
	"taeu.kr/cohesion/internal/space"
)

type Handler struct {
	browseService BrowseService
	spaceService  *space.Service
}

type BrowseService interface {
	GetBaseDirectories() []browse.FileInfo
	GetInitialBrowseRoot() string
	ListDirectory(onlyDir bool, path string) ([]browse.FileInfo, error)
}

func NewHandler(browseService BrowseService, spaceService *space.Service) *Handler {
	return &Handler{
		browseService: browseService,
		spaceService:  spaceService,
	}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	// Space 생성용 시스템 탐색 API
	mux.Handle("GET /api/browse", web.Handler(h.handleBrowse))
	mux.Handle("GET /api/browse/base-directories", web.Handler(h.handleBaseDirectories))
}

func (h *Handler) handleBaseDirectories(w http.ResponseWriter, r *http.Request) *web.Error {
	dirs := h.browseService.GetBaseDirectories()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(dirs); err != nil {
		return &web.Error{
			Code:    http.StatusInternalServerError,
			Message: "Failed to encode response",
			Err:     err,
		}
	}
	return nil
}

func (h *Handler) handleBrowse(w http.ResponseWriter, r *http.Request) *web.Error {
	path := r.URL.Query().Get("path")

	targetPath := path
	if targetPath == "" {
		targetPath = h.browseService.GetInitialBrowseRoot()
	}

	files, err := h.browseService.ListDirectory(false, targetPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return &web.Error{Code: http.StatusNotFound, Message: "Directory not found", Err: err}
		}
		if browse.IsPermissionError(err) {
			return &web.Error{Code: http.StatusForbidden, Message: "Permission denied", Err: err}
		}
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to list directory", Err: err}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(files); err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to encode response", Err: err}
	}
	return nil
}
