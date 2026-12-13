package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
)

func TestIndexControlsAdminOnly(t *testing.T) {
	h, dir, access := personalLibraryFixture(t)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	call := func(role account.Role, method, endpoint, body string, status int) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/library/"+endpoint, strings.NewReader(body))
		if role != "" {
			r = r.WithContext(auth.WithClaims(r.Context(), &auth.Claims{UserID: 1, Username: "reader", Role: role}))
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), dir) || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s want %d got %d %s", endpoint, status, w.Code, w.Body.String())
		}
	}
	const url = "index?id=1"
	const settings = `{"version":0,"folders":["backup"],"extensions":[".tmp"],"paused":true,"enabled":true,"thumbnails":true,"priority":0}`
	const admin = account.RoleAdmin
	call("", "GET", url, "", 401)
	call("user", "GET", url, "", 403)
	call("user", "PUT", url, settings, 403)
	call("user", "PUT", "workers", `{"slots":2}`, 403)
	call(admin, "PUT", "workers", `{"slots":0}`, 400)
	call(admin, "PUT", "workers", `{"slots":2}`, 200)
	call(admin, "GET", "index?id=2", "", 403)
	call(admin, "GET", url, "", 200)
	call(admin, "POST", url, "", 202)
	call(admin, "PUT", url, `{"version":0}`, 400)
	call(admin, "PUT", url, strings.Replace(settings, "backup", "../outside", 1), 400)
	call(admin, "PUT", url, settings, 200)
	call(admin, "POST", url, "", 409)
	call(admin, "PUT", url, settings, 409)
	access.allowedBySpace[1] = false
	call(admin, "GET", url, "", 403)
}
