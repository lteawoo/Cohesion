package system

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
)

func TestServiceAccess(t *testing.T) {
	h := &Handler{meta: Meta{InstallChannel: "docker"}}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	for _, tc := range []struct {
		role         account.Role
		method, path string
		code         int
	}{
		{"user", "GET", "", 403}, {"user", "POST", "/restart", 403}, {"user", "PUT", "/autostart", 403}, {"admin", "GET", "", 200}, {"admin", "POST", "/restart", 409}, {"admin", "PUT", "/autostart", 409},
	} {
		r := httptest.NewRequest(tc.method, "/api/system/service"+tc.path, nil)
		r = r.WithContext(auth.WithClaims(r.Context(), &auth.Claims{Role: tc.role}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.code || tc.code == 200 && !strings.Contains(w.Body.String(), `"manager":"docker"`) {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}
