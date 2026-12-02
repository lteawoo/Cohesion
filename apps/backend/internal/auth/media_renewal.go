package auth

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"taeu.kr/cohesion/internal/platform/apiroute"
	"taeu.kr/cohesion/internal/platform/web"
)

const (
	mediaRenewalPath = "/api/auth/media-renewal"
	mediaRenewed     = "media_renewed"
)

func isNativeMediaRequest(r *http.Request) bool {
	if r.Method != http.MethodGet || r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		return false
	}
	dest := r.Header.Get("Sec-Fetch-Dest")
	return dest == "video" || dest == "audio"
}

func redirectExpiredMediaPreview(w http.ResponseWriter, r *http.Request) bool {
	if !isNativeMediaRequest(r) {
		return false
	}
	route, ok := apiroute.ParseSpace(r.URL.Path)
	if !ok || route.Resource != "preview" {
		return false
	}
	query := r.URL.Query()
	if query.Has(mediaRenewed) {
		return false
	}
	query.Set("spaceId", strconv.FormatInt(route.ID, 10))
	// A 307 preserves Range and lets the native player reach the refresh cookie's path.
	redirectMedia(w, mediaRenewalPath, query)
	return true
}

func (h *Handler) handleMediaRenewal(w http.ResponseWriter, r *http.Request) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	if !isNativeMediaRequest(r) {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}
	query := r.URL.Query()
	spaceID, err := strconv.ParseInt(query.Get("spaceId"), 10, 64)
	if err != nil || spaceID <= 0 {
		return &web.Error{Code: http.StatusBadRequest, Message: "Invalid space ID"}
	}
	refreshCookie, err := r.Cookie(RefreshCookieName)
	if err != nil || refreshCookie.Value == "" {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}
	user, err := h.service.refreshUser(r.Context(), refreshCookie.Value)
	if err != nil {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}
	ttl := h.service.config.AccessTokenTTL
	token, err := h.service.signToken(user, "access", ttl)
	if err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to renew media session", Err: err}
	}
	setAccessCookie(w, token, time.Now().Add(ttl), isSecureRequest(r))

	query.Del("spaceId")
	// Stop after one round trip if the player cannot store the renewed cookie.
	query.Set(mediaRenewed, "1")
	redirectMedia(w, "/api/spaces/"+strconv.FormatInt(spaceID, 10)+"/preview", query)
	return nil
}

func redirectMedia(w http.ResponseWriter, path string, query url.Values) {
	location := url.URL{Path: path, RawQuery: query.Encode()}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Location", location.String())
	w.WriteHeader(http.StatusTemporaryRedirect)
}
