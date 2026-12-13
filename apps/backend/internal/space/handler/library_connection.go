package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/platform/web"
)

func (h *Handler) handleLibraryConnection(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{Code: 401, Message: "Unauthorized"}
	}
	if claims.Role != account.RoleAdmin {
		return &web.Error{Code: 403, Message: "Administrator access required"}
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		return &web.Error{Code: 405, Message: "Method not allowed"}
	}
	if h.libraryIndex == nil {
		return &web.Error{Code: 503, Message: "Library index unavailable"}
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		return &web.Error{Code: 400, Message: "Invalid space ID"}
	}
	if e := h.ensureSpacePermission(r, id, account.PermissionRead); e != nil {
		return e
	}
	var req struct {
		Retry bool   `json:"retry"`
		Token string `json:"token"`
	}
	if r.Method == http.MethodPost {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF || req.Retry == (req.Token != "") {
			return &web.Error{Code: 400, Message: "Specify retry or confirmation"}
		}
		unlock := h.lockTransferSpaces(id, id)
		defer unlock()
	}
	sp, e := h.getSpace(r, id)
	if e != nil {
		return e
	}
	stale := &web.Error{Code: 409, Message: "Check storage again"}
	if r.Method == http.MethodGet {
		token, err := h.libraryIndex.ConnectionToken(r.Context(), id, sp.SpacePath)
		if err != nil {
			return stale
		}
		return writeJSON(w, 200, map[string]string{"path": sp.SpacePath, "token": token})
	}
	paused, err := h.libraryIndex.Paused(r.Context(), id)
	if err != nil || paused {
		return stale
	}
	if req.Retry {
		h.libraryIndex.Notify(id)
	} else {
		if err := h.libraryIndex.Reconnect(r.Context(), id, sp.SpacePath, req.Token); err != nil {
			return stale
		}
		h.recordSpaceAudit(r, audit.Event{Action: "space.reconnect", Result: audit.ResultSuccess}, id)
	}
	return writeJSON(w, 202, map[string]bool{"checking": true})
}
