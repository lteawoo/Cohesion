package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/config"
	"taeu.kr/cohesion/internal/platform/web"
	store "taeu.kr/cohesion/internal/space/store"
)

func shareUnavailable() *web.Error {
	return &web.Error{Code: http.StatusNotFound, Message: "Share unavailable"}
}

func (h *Handler) shareAllowed(ctx context.Context, kind store.ShareKind, owner, spaceID int64) (bool, error) {
	check := h.canShareFiles
	if kind == store.ShareRequest {
		check = h.canReceiveFiles
	}
	if check == nil {
		return false, nil
	}
	return check(ctx, owner, spaceID)
}

func (h *Handler) handleMyShares(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "no-store")
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok || claims.UserID <= 0 {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}
	if h.transferRuntime == nil {
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Sharing unavailable"}
	}
	if r.PathValue("id") == "" {
		if r.Method != http.MethodGet {
			return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
		}
		return h.listMyShares(w, r, claims.UserID)
	}
	kind := store.ShareKind(r.PathValue("kind"))
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 || (kind != store.ShareDownload && kind != store.ShareRequest) {
		return shareUnavailable()
	}
	return h.changeMyShare(w, r, kind, id, claims.UserID)
}

func (h *Handler) listMyShares(w http.ResponseWriter, r *http.Request, owner int64) *web.Error {
	ctx := r.Context()
	rt := h.transferRuntime
	var items []store.Share
	var err error
	var origin string
	switch r.URL.Query().Get("view") {
	case "", "active":
		items, err = rt.store.ActiveShares(ctx, owner)
		origin = config.PublicShareOrigin()
	case "history":
		now := time.Now().Unix()
		if err := rt.shared.expire(ctx, rt.store, now, owner); err != nil {
			return uploadIOError(err)
		}
		if err := rt.expireFileRequests(ctx, now, owner); err != nil {
			return uploadIOError(err)
		}
		items, err = rt.store.ShareHistory(ctx, owner)
	default:
		return &web.Error{Code: http.StatusBadRequest, Message: "Invalid share view"}
	}
	if err != nil {
		return uploadIOError(err)
	}
	checked := make(map[struct {
		kind    store.ShareKind
		spaceID int64
	}]bool)
	visible := items[:0]
	for _, item := range items {
		key := struct {
			kind    store.ShareKind
			spaceID int64
		}{item.Kind, item.SpaceID}
		allowed, ok := checked[key]
		if !ok {
			allowed, err = h.shareAllowed(ctx, item.Kind, owner, item.SpaceID)
			if err != nil {
				return uploadIOError(err)
			}
			checked[key] = allowed
		}
		if allowed {
			item.PublicOrigin = origin
			visible = append(visible, item)
		}
	}
	return writeJSON(w, http.StatusOK, map[string][]store.Share{"items": visible})
}

func (h *Handler) changeMyShare(w http.ResponseWriter, r *http.Request, kind store.ShareKind, id, owner int64) *web.Error {
	ctx := r.Context()
	rt := h.transferRuntime
	history := r.Pattern == "/api/me/shares/history/{kind}/{id}"
	if r.Method != http.MethodDelete && (history || r.Method != http.MethodPatch) {
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}
	find := rt.store.ActiveShareSpace
	if history {
		find = rt.store.ShareHistorySpace
	}
	spaceID, err := find(ctx, kind, id, owner)
	if errors.Is(err, sql.ErrNoRows) {
		return shareUnavailable()
	}
	if err != nil {
		return uploadIOError(err)
	}
	allowed, err := h.shareAllowed(ctx, kind, owner, spaceID)
	if err != nil {
		return uploadIOError(err)
	}
	if !allowed {
		if !history {
			h.recordMyShareChange(r, kind, id, spaceID, 0, audit.ResultDenied)
		}
		return shareUnavailable()
	}
	var expires int64
	switch {
	case history:
		err = rt.store.DeleteShareHistory(ctx, kind, id, owner, spaceID)
	case r.Method == http.MethodPatch:
		var input struct {
			Expires int64 `json:"expires"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
			return &web.Error{Code: http.StatusBadRequest, Message: "Invalid expiry"}
		}
		now := time.Now()
		if input.Expires <= now.Unix() || input.Expires > now.AddDate(0, 0, 365).Unix() {
			return &web.Error{Code: http.StatusBadRequest, Message: "Invalid expiry"}
		}
		expires = input.Expires
		err = rt.changeShareExpiry(ctx, kind, id, owner, spaceID, expires)
	case kind == store.ShareDownload:
		err = rt.closeDownloadLink(ctx, id, spaceID, owner)
	case kind == store.ShareRequest:
		err = rt.closeFileRequest(ctx, id, owner, spaceID)
	}
	if webErr := shareChanged(w, err); webErr != nil {
		return webErr
	}
	if !history {
		h.recordMyShareChange(r, kind, id, spaceID, expires, audit.ResultSuccess)
	}
	return nil
}

func (h *Handler) recordMyShareChange(r *http.Request, kind store.ShareKind, id, spaceID, expires int64, result audit.Result) {
	action := "my_shares.close"
	target := string(kind) + ":" + strconv.FormatInt(id, 10)
	metadata := map[string]any{"shareId": id, "kind": string(kind)}
	resourceMetadata := make(map[string]any)
	if kind == store.ShareDownload {
		resourceMetadata["linkId"] = id
	} else {
		resourceMetadata["requestId"] = id
	}
	if r.Method == http.MethodPatch {
		action = "my_shares.update"
		if expires > 0 {
			metadata["expires"] = expires
			resourceMetadata["expires"] = expires
		}
	}
	if result == audit.ResultDenied {
		metadata["reason"] = "permission_denied"
		resourceMetadata["reason"] = "permission_denied"
	}
	h.recordSpaceAudit(r, audit.Event{Action: action, Target: target, Result: result, Metadata: metadata}, spaceID)
	h.recordSpaceAudit(r, audit.Event{
		Action: auth.ShareAuditAction(string(kind), r.Method), Target: target, Result: result, Metadata: resourceMetadata,
	}, spaceID)
}

func (rt *TransferRuntime) changeShareExpiry(ctx context.Context, kind store.ShareKind, id, owner, spaceID, expires int64) error {
	mu := &rt.shared.mu
	if kind == store.ShareRequest {
		mu = &rt.requestPublishMu
	}
	mu.Lock()
	defer mu.Unlock()
	return rt.store.SetShareExpiry(ctx, kind, id, owner, spaceID, expires)
}

func shareChanged(w http.ResponseWriter, err error) *web.Error {
	if errors.Is(err, sql.ErrNoRows) {
		return shareUnavailable()
	}
	if err != nil {
		return uploadIOError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
