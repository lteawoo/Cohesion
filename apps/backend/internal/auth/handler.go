package auth

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/platform/web"
)

type Handler struct {
	service *Service
	logins  *loginLimiter
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service, logins: newLoginLimiter(20, 5*time.Minute, time.Now)}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/auth/login", web.Handler(h.handleLogin))
	mux.Handle("POST /api/auth/refresh", web.Handler(h.handleRefresh))
	mux.Handle("POST /api/auth/logout", web.Handler(h.handleLogout))
	mux.Handle("GET "+mediaRenewalPath, web.Handler(h.handleMediaRenewal))
	mux.Handle("GET /api/auth/me", web.Handler(h.handleMe))
	mux.Handle("PATCH /api/auth/me", web.Handler(h.handleUpdateMe))
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type authUserResponse struct {
	ID          int64    `json:"id"`
	Username    string   `json:"username"`
	Nickname    string   `json:"nickname"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) (webErr *web.Error) {
	var req loginRequest
	event := audit.Event{Action: "auth.login", Target: "login", Result: audit.ResultFailure, Actor: "unknown"}
	defer func() {
		if webErr != nil {
			event.Metadata = map[string]any{"status": webErr.Code, "reason": webErr.Message}
			if req.Username != "" {
				event.Metadata["username"] = req.Username
			}
		}
		h.service.RecordBestEffort(r, event)
	}()
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		return &web.Error{Code: http.StatusBadRequest, Message: "Invalid request body", Err: err}
	}

	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	bucket, retryAfter := h.logins.begin(ip)
	if bucket == nil {
		seconds := (retryAfter + time.Second - 1) / time.Second
		w.Header().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
		return &web.Error{Code: http.StatusTooManyRequests, Message: "Too many login attempts"}
	}
	tokenPair, user, err := h.service.Login(r.Context(), req.Username, req.Password)
	h.logins.finish(ip, bucket, err)
	if err != nil {
		if err == ErrInvalidCredentials {
			return &web.Error{Code: http.StatusUnauthorized, Message: "Invalid credentials", Err: err}
		}
		if err == ErrSetupRequired {
			return &web.Error{Code: http.StatusPreconditionRequired, Message: "Initial setup required", Err: err}
		}
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to login", Err: err}
	}

	event.Actor = user.Username
	event.Result = audit.ResultSuccess
	event.Target = "user:" + strconv.FormatInt(user.ID, 10)
	event.Metadata = map[string]any{"userId": user.ID, "username": user.Username}
	setAuthCookies(w, r, tokenPair)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"user": authUserResponse{
			ID:          user.ID,
			Username:    user.Username,
			Nickname:    user.Nickname,
			Role:        string(user.Role),
			Permissions: h.service.PermissionsForRole(r.Context(), user.Role),
		},
	})
	return nil
}

func (h *Handler) handleRefresh(w http.ResponseWriter, r *http.Request) *web.Error {
	refreshCookie, err := r.Cookie(RefreshCookieName)
	if err != nil || refreshCookie.Value == "" {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Refresh token not found", Err: err}
	}

	tokenPair, user, err := h.service.Refresh(r.Context(), refreshCookie.Value)
	if err != nil {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Invalid refresh token", Err: err}
	}

	setAuthCookies(w, r, tokenPair)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"user": authUserResponse{
			ID:          user.ID,
			Username:    user.Username,
			Nickname:    user.Nickname,
			Role:        string(user.Role),
			Permissions: h.service.PermissionsForRole(r.Context(), user.Role),
		},
	})
	return nil
}

func (h *Handler) handleLogout(w http.ResponseWriter, r *http.Request) *web.Error {
	access, _ := r.Cookie(AccessCookieName)
	refresh, _ := r.Cookie(RefreshCookieName)
	var accessToken, refreshToken string
	if access != nil {
		accessToken = access.Value
	}
	if refresh != nil {
		refreshToken = refresh.Value
	}
	user, err := h.service.Logout(r.Context(), accessToken, refreshToken)
	event := audit.Event{Action: "auth.logout", Actor: "unknown", Target: "logout", Result: audit.ResultSuccess}
	if user != nil {
		event.Actor = user.Username
		event.Target = "user:" + strconv.FormatInt(user.ID, 10)
		event.Metadata = map[string]any{"userId": user.ID, "username": user.Username}
	}
	if err != nil {
		event.Result = audit.ResultFailure
		event.Metadata = map[string]any{"reason": "revocation_failed"}
	}
	h.service.RecordBestEffort(r, event)
	if err != nil {
		return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to logout", Err: err}
	}
	clearAuthCookies(w, r)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *Handler) handleMe(w http.ResponseWriter, r *http.Request) *web.Error {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(authUserResponse{
		ID:          claims.UserID,
		Username:    claims.Username,
		Nickname:    claims.Nickname,
		Role:        string(claims.Role),
		Permissions: h.service.PermissionsForRole(r.Context(), claims.Role),
	})
	return nil
}

func (h *Handler) handleUpdateMe(w http.ResponseWriter, r *http.Request) *web.Error {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok {
		return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized"}
	}

	var req UpdateProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return &web.Error{Code: http.StatusBadRequest, Message: "Invalid request body", Err: err}
	}

	user, err := h.service.UpdateCurrentUser(r.Context(), claims, &req)
	if err != nil {
		h.service.RecordBestEffort(r, audit.Event{
			Action: "profile.update",
			Result: audit.ResultFailure,
			Target: "user:" + strconv.FormatInt(claims.UserID, 10),
			Metadata: map[string]any{
				"userId": claims.UserID,
				"reason": "update_failed",
			},
		})
		if errors.Is(err, ErrInvalidToken) {
			return &web.Error{Code: http.StatusUnauthorized, Message: "Unauthorized", Err: err}
		}
		return &web.Error{Code: http.StatusBadRequest, Message: err.Error(), Err: err}
	}

	if req.NewPassword != nil {
		tokenPair, err := h.service.IssueTokenPair(user)
		if err != nil {
			return &web.Error{Code: http.StatusInternalServerError, Message: "Failed to issue tokens", Err: err}
		}
		setAuthCookies(w, r, tokenPair)
	}

	h.service.RecordBestEffort(r, audit.Event{
		Action: "profile.update",
		Result: audit.ResultSuccess,
		Target: "user:" + strconv.FormatInt(user.ID, 10),
		Metadata: map[string]any{
			"userId":        user.ID,
			"username":      user.Username,
			"changedFields": changedProfileFields(&req),
		},
	})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(authUserResponse{
		ID:          user.ID,
		Username:    user.Username,
		Nickname:    user.Nickname,
		Role:        string(user.Role),
		Permissions: h.service.PermissionsForRole(r.Context(), user.Role),
	})
	return nil
}

func changedProfileFields(req *UpdateProfileRequest) []string {
	fields := make([]string, 0, 2)
	if req == nil {
		return fields
	}
	if req.Nickname != nil {
		fields = append(fields, "nickname")
	}
	if req.NewPassword != nil {
		fields = append(fields, "password")
	}
	return fields
}

func setAuthCookies(w http.ResponseWriter, r *http.Request, tokenPair *TokenPair) {
	secure := isSecureRequest(r)
	now := time.Now()
	setAccessCookie(w, tokenPair.AccessToken, now.Add(15*time.Minute), secure)

	http.SetCookie(w, &http.Cookie{
		Name:     RefreshCookieName,
		Value:    tokenPair.RefreshToken,
		Path:     "/api/auth",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  now.Add(7 * 24 * time.Hour),
	})
	clearAuthCookie(w, RefreshCookieName, "/api/auth/refresh", secure)
}

func setAccessCookie(w http.ResponseWriter, token string, expires time.Time, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     AccessCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
	})
}

func clearAuthCookies(w http.ResponseWriter, r *http.Request) {
	secure := isSecureRequest(r)
	clearAuthCookie(w, AccessCookieName, "/", secure)
	clearAuthCookie(w, RefreshCookieName, "/api/auth", secure)
	clearAuthCookie(w, RefreshCookieName, "/api/auth/refresh", secure)
}

func clearAuthCookie(w http.ResponseWriter, name, path string, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Path:     path,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	})
}

func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	return false
}
