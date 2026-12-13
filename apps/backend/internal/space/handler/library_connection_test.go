package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
)

func TestConnectionAccess(t *testing.T) {
	h, dir, access := personalLibraryFixture(t)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	call := func(role account.Role, method, id, body string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/library/connection?id="+id, strings.NewReader(body))
		r = r.WithContext(auth.WithClaims(r.Context(), &auth.Claims{UserID: 1, Username: "reader", Role: role}))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), dir) {
			t.Fatalf("want %d got %d %s", want, w.Code, w.Body.String())
		}
	}
	call("user", "GET", "1", "", 403)
	call("user", "POST", "1", `{"retry":true}`, 403)
	call(account.RoleAdmin, "POST", "1", `{}`, 400)
	call(account.RoleAdmin, "POST", "1", `{"retry":true,"token":"a"}`, 400)
	call(account.RoleAdmin, "POST", "2", `{"retry":true}`, 403)
	call(account.RoleAdmin, "POST", "1", `{"token":"a"}`, 409)
	call(account.RoleAdmin, "POST", "1", `{"retry":true}`, 202)
	access.allowedBySpace[1] = false
	call(account.RoleAdmin, "GET", "1", "", 403)
}
