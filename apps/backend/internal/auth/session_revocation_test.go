package auth_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
)

func TestSessionTokenVersionOverHTTP(t *testing.T) {
	svc, accounts, db := setupAuthTestService(t)
	defer db.Close()
	admin, member := seedAuthUsers(t, accounts)
	mux := http.NewServeMux()
	auth.NewHandler(svc).RegisterRoutes(mux)
	account.NewHandler(accounts).RegisterRoutes(mux)
	app := svc.Middleware(mux)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := url.Parse("http://cohesion.test")
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path, body string, want int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin.String()+path, strings.NewReader(body))
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	browser := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		u := origin.ResolveReference(&url.URL{Path: path})
		rec := send(method, path, body, want, jar.Cookies(u)...)
		jar.SetCookies(u, rec.Result().Cookies())
		return rec
	}
	issue := func(user *account.User) *auth.TokenPair {
		t.Helper()
		pair, err := svc.IssueTokenPair(user)
		if err != nil {
			t.Fatal(err)
		}
		return pair
	}
	checkVersion := func(token, kind string, want int64) {
		t.Helper()
		claims, err := svc.ParseToken(token, kind)
		if err != nil || claims.TokenVersion != want {
			t.Fatalf("parse %s claims: %+v, %v, want version %d", kind, claims, err, want)
		}
	}
	access := func(pair *auth.TokenPair) *http.Cookie {
		return &http.Cookie{Name: auth.AccessCookieName, Value: pair.AccessToken}
	}
	refresh := func(pair *auth.TokenPair) *http.Cookie {
		return &http.Cookie{Name: auth.RefreshCookieName, Value: pair.RefreshToken}
	}
	assertRevoked := func(pair *auth.TokenPair) {
		t.Helper()
		send("GET", "/api/auth/me", "", 401, access(pair))
		send("POST", "/api/auth/refresh", "", 401, refresh(pair))
	}
	checkRefreshCookie := func(rec *httptest.ResponseRecorder, clearing bool) {
		t.Helper()
		var refreshCookies int
		for _, cookie := range rec.Result().Cookies() {
			if cookie.Name != auth.RefreshCookieName {
				continue
			}
			refreshCookies++
			if cookie.Path != "/api/auth" || (cookie.MaxAge < 0) != clearing {
				t.Errorf("refresh cookie path = %q, deletion = %t, want /api/auth and deletion = %t", cookie.Path, cookie.MaxAge < 0, clearing)
			}
		}
		if refreshCookies != 1 {
			t.Errorf("got %d refresh cookie headers, want 1", refreshCookies)
		}
	}

	const newPassword = "replacement-password"
	body, err := json.Marshal(map[string]string{"username": testUserUsername, "password": testUserPassword})
	if err != nil {
		t.Fatal(err)
	}
	checkRefreshCookie(browser("POST", "/api/auth/login", string(body), 200), false)
	original := issue(member)
	adminPair := issue(admin)
	checkVersion(original.AccessToken, "access", 1)
	checkVersion(original.RefreshToken, "refresh", 1)
	legacy := *member
	legacy.TokenVersion = 0
	assertRevoked(issue(&legacy))

	nickname := browser("PATCH", "/api/auth/me", `{"nickname":"New nickname"}`, 200)
	if len(nickname.Result().Cookies()) != 0 {
		t.Fatal("nickname update replaced cookies")
	}
	send("GET", "/api/auth/me", "", 200, access(original))
	send("POST", "/api/auth/refresh", "", 200, refresh(original))

	passwordChange := browser("PATCH", "/api/auth/me", fmt.Sprintf(`{"currentPassword":%q,"newPassword":%q}`, testUserPassword, newPassword), 200)
	checkRefreshCookie(passwordChange, false)
	assertRevoked(original)
	browser("GET", "/api/auth/me", "", 200)
	// ProfileSettings refreshes immediately after the password change.
	checkRefreshCookie(browser("POST", "/api/auth/refresh", "", 200), false)
	updated := &auth.TokenPair{}
	for _, cookie := range jar.Cookies(origin.ResolveReference(&url.URL{Path: "/api/auth/logout"})) {
		switch cookie.Name {
		case auth.AccessCookieName:
			updated.AccessToken = cookie.Value
		case auth.RefreshCookieName:
			updated.RefreshToken = cookie.Value
		}
	}
	checkVersion(updated.AccessToken, "access", 2)
	checkVersion(updated.RefreshToken, "refresh", 2)

	// An expired/missing access cookie must not prevent logout via refresh.
	jar.SetCookies(origin, []*http.Cookie{{Name: auth.AccessCookieName, Path: "/", MaxAge: -1}})
	checkRefreshCookie(browser("POST", "/api/auth/logout", "", 204), true)
	assertRevoked(updated)
	if cookies := jar.Cookies(origin.ResolveReference(&url.URL{Path: "/api/auth/refresh"})); len(cookies) != 0 {
		t.Fatalf("logout left cookies: %v", cookies)
	}

	current, user, err := svc.Login(t.Context(), testUserUsername, newPassword)
	if err != nil || user.TokenVersion != 3 {
		t.Fatalf("login after logout: %+v, %v", user, err)
	}
	send("POST", "/api/auth/logout", "", 204, access(updated), refresh(updated))
	send("GET", "/api/auth/me", "", 200, access(current))

	send("POST", "/api/auth/logout", "", 204, access(current))
	assertRevoked(current)
	current, user, err = svc.Login(t.Context(), testUserUsername, newPassword)
	if err != nil || user.TokenVersion != 4 {
		t.Fatalf("login after access-only logout: %+v, %v", user, err)
	}
	path := fmt.Sprintf("/api/accounts/%d", member.ID)
	send("PATCH", path, `{"nickname":"Admin edited"}`, 200, access(adminPair))
	send("GET", "/api/auth/me", "", 200, access(current))
	send("PATCH", path, `{"password":"admin-reset-password"}`, 200, access(adminPair))
	assertRevoked(current)
	send("GET", "/api/auth/me", "", 200, access(adminPair))
	_, user, err = svc.Login(t.Context(), testUserUsername, "admin-reset-password")
	if err != nil || user.TokenVersion != 5 {
		t.Fatalf("login after admin reset: %+v, %v", user, err)
	}
}
