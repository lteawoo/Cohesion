package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/web"
)

func (h *Handler) handleLibraryControls(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{Code: 401, Message: "Unauthorized"}
	}
	if claims.Role != account.RoleAdmin {
		return &web.Error{Code: 403, Message: "Administrator access required"}
	}
	unavailable := &web.Error{Code: 503, Message: "Index controls unavailable"}
	if h.libraryIndex == nil {
		return unavailable
	}
	invalid := &web.Error{Code: 400, Message: "Invalid index settings"}
	method := &web.Error{Code: 405, Message: "Method not allowed"}
	decode := func(dst any) bool {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		d.DisallowUnknownFields()
		return d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
	}
	ctx := r.Context()
	if r.URL.Path == "/api/library/workers" {
		switch r.Method {
		case http.MethodGet:
		case http.MethodPut:
			var body struct {
				Slots int `json:"slots"`
			}
			if !decode(&body) || body.Slots < 1 || body.Slots > libraryindex.MaxWorkers {
				return invalid
			}
			if h.libraryIndex.SetWorkers(ctx, body.Slots) != nil {
				return unavailable
			}
			if h.auditRecorder != nil {
				h.auditRecorder.RecordBestEffort(audit.Event{Actor: claims.Username, Action: "library.workers", Result: audit.ResultSuccess})
			}
		default:
			return method
		}
		n, err := h.libraryIndex.Workers(ctx)
		if err != nil {
			return unavailable
		}
		return writeJSON(w, 200, map[string]int{"slots": n})
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		return invalid
	}
	if e := h.ensureSpacePermission(r, id, account.PermissionRead); e != nil {
		return e
	}
	if _, e := h.getSpace(r, id); e != nil {
		return e
	}
	switch r.Method {
	case http.MethodGet:
		detail, err := h.libraryIndex.IndexDetail(ctx, id)
		if err != nil {
			return unavailable
		}
		return writeJSON(w, 200, detail)
	case http.MethodPut:
		var dto struct {
			Version    *int64   `json:"version"`
			Enabled    *bool    `json:"enabled"`
			Thumbnails *bool    `json:"thumbnails"`
			Paused     *bool    `json:"paused"`
			Priority   *int     `json:"priority"`
			Folders    []string `json:"folders"`
			Extensions []string `json:"extensions"`
		}
		if !decode(&dto) || dto.Version == nil || dto.Enabled == nil || dto.Thumbnails == nil || dto.Paused == nil || dto.Priority == nil {
			return invalid
		}
		p := libraryindex.Policy{Version: *dto.Version, Enabled: *dto.Enabled, Thumbnails: *dto.Thumbnails, Paused: *dto.Paused, Priority: *dto.Priority, Folders: dto.Folders, Extensions: dto.Extensions}
		err = h.libraryIndex.SavePolicy(ctx, id, p)
		if errors.Is(err, libraryindex.ErrInvalidPolicy) {
			return invalid
		}
		if errors.Is(err, libraryindex.ErrStalePolicy) {
			return &web.Error{Code: 409, Message: "Reload settings"}
		}
		if err != nil {
			return unavailable
		}
		h.recordSpaceAudit(r, audit.Event{Action: "library.policy", Result: audit.ResultSuccess}, id)
		return writeJSON(w, 200, map[string]bool{"saved": true})
	case http.MethodPost:
		paused, err := h.libraryIndex.Paused(ctx, id)
		if err != nil {
			return unavailable
		}
		if paused {
			return &web.Error{Code: 409, Message: "Resume processing first"}
		}
		h.libraryIndex.Notify(id)
		h.recordSpaceAudit(r, audit.Event{Action: "library.rescan", Result: audit.ResultSuccess}, id)
		return writeJSON(w, 202, map[string]bool{"checking": true})
	default:
		return method
	}
}
