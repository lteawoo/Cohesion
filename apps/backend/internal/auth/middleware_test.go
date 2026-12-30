package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/space"
	spacehandler "taeu.kr/cohesion/internal/space/handler"
	spacestore "taeu.kr/cohesion/internal/space/store"
)

type recordingAuditRecorder struct {
	mu     sync.Mutex
	events []audit.Event
}

func (r *recordingAuditRecorder) RecordBestEffort(event audit.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
}

func (r *recordingAuditRecorder) Count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func (r *recordingAuditRecorder) Last() (audit.Event, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.events) == 0 {
		return audit.Event{}, false
	}
	return r.events[len(r.events)-1], true
}

func issueAccessTokenForTestUser(t *testing.T, authSvc *auth.Service, username string) string {
	t.Helper()

	tokenPair, _, err := authSvc.Login(context.Background(), username, map[string]string{
		testAdminUsername: testAdminPassword,
		testUserUsername:  testUserPassword,
	}[username])
	if err != nil {
		t.Fatalf("login failed for %s: %v", username, err)
	}
	if tokenPair == nil || tokenPair.AccessToken == "" {
		t.Fatalf("expected access token for %s", username)
	}
	return tokenPair.AccessToken
}

func executeMiddlewareRequest(
	t *testing.T,
	authSvc *auth.Service,
	req *http.Request,
	next http.HandlerFunc,
) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	authSvc.Middleware(next).ServeHTTP(rec, req)
	return rec
}

func TestMiddleware_AllowsPublicAPIWithoutToken(t *testing.T) {
	authSvc, _, db := setupAuthTestService(t)
	defer db.Close()

	for _, path := range []string{"/api/health", "/api/system/version"} {
		called := false
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
			called = true
			w.WriteHeader(http.StatusNoContent)
		})

		if !called {
			t.Fatalf("expected next handler to be called for public path %s", path)
		}
		if rec.Code != http.StatusNoContent {
			t.Fatalf("expected status %d for %s, got %d", http.StatusNoContent, path, rec.Code)
		}
	}
}

func TestMiddleware_DeniesWithoutAccessCookie(t *testing.T) {
	authSvc, _, db := setupAuthTestService(t)
	defer db.Close()
	recorder := &recordingAuditRecorder{}
	authSvc.SetAuditRecorder(recorder)

	req := httptest.NewRequest(http.MethodGet, "/api/accounts", nil)
	rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, rec.Code)
	}
	if recorder.Count() != 0 {
		t.Fatalf("expected no denied audit events for missing cookie, got %d", recorder.Count())
	}
}

func TestMiddleware_DeniesWhenTokenUserNoLongerExists(t *testing.T) {
	authSvc, accountSvc, db := setupAuthTestService(t)
	defer db.Close()
	_, user := seedAuthUsers(t, accountSvc)

	userToken := issueAccessTokenForTestUser(t, authSvc, testUserUsername)
	if err := accountSvc.DeleteUser(context.Background(), user.ID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	called := false
	req := httptest.NewRequest(http.MethodGet, "/api/spaces", nil)
	req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: userToken})

	rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})

	if called {
		t.Fatal("did not expect next handler to be called")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, rec.Code)
	}
}

func TestMiddleware_DeniesWhenRolePermissionIsMissing(t *testing.T) {
	authSvc, accountSvc, db := setupAuthTestService(t)
	defer db.Close()
	_, _ = seedAuthUsers(t, accountSvc)
	recorder := &recordingAuditRecorder{}
	authSvc.SetAuditRecorder(recorder)

	userToken := issueAccessTokenForTestUser(t, authSvc, testUserUsername)
	req := httptest.NewRequest(http.MethodPost, "/api/accounts", nil)
	req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: userToken})

	rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	last, ok := recorder.Last()
	if !ok {
		t.Fatal("expected denied audit event to be recorded")
	}
	if last.Action != "account.create" {
		t.Fatalf("expected action account.create, got %s", last.Action)
	}
	if last.Result != audit.ResultDenied {
		t.Fatalf("expected denied result, got %s", last.Result)
	}
}

func TestMiddleware_DeniesWhenSpacePermissionIsMissing(t *testing.T) {
	authSvc, accountSvc, db := setupAuthTestService(t)
	defer db.Close()
	_, _ = seedAuthUsers(t, accountSvc)

	userToken := issueAccessTokenForTestUser(t, authSvc, testUserUsername)
	req := httptest.NewRequest(http.MethodPost, "/api/spaces/1/files/move", nil)
	req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: userToken})

	rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
}

func TestMiddleware_DeniesSystemBrowseEndpointsWithoutSpaceWrite(t *testing.T) {
	authSvc, accountSvc, db := setupAuthTestService(t)
	defer db.Close()
	_, _ = seedAuthUsers(t, accountSvc)

	userToken := issueAccessTokenForTestUser(t, authSvc, testUserUsername)

	tests := []struct {
		name string
		url  string
	}{
		{
			name: "browse endpoint",
			url:  "/api/browse?path=%2F",
		},
		{
			name: "base directories endpoint",
			url:  "/api/browse/base-directories",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.url, nil)
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: userToken})

			rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})

			if rec.Code != http.StatusForbidden {
				t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
			}
		})
	}
}

func TestMiddleware_DeniesAuditLogsWithoutAccountRead(t *testing.T) {
	authSvc, accountSvc, db := setupAuthTestService(t)
	defer db.Close()
	_, _ = seedAuthUsers(t, accountSvc)
	recorder := &recordingAuditRecorder{}
	authSvc.SetAuditRecorder(recorder)

	userToken := issueAccessTokenForTestUser(t, authSvc, testUserUsername)
	req := httptest.NewRequest(http.MethodGet, "/api/audit/logs?page=1&pageSize=20", nil)
	req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: userToken})

	rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	last, ok := recorder.Last()
	if !ok {
		t.Fatal("expected denied audit event to be recorded")
	}
	if last.Action != "audit.logs.read" {
		t.Fatalf("expected action audit.logs.read, got %s", last.Action)
	}
	if last.Result != audit.ResultDenied {
		t.Fatalf("expected denied result, got %s", last.Result)
	}
}

func TestMiddleware_DeniesAuditCleanupWithoutAccountWrite(t *testing.T) {
	authSvc, accountSvc, db := setupAuthTestService(t)
	defer db.Close()
	_, _ = seedAuthUsers(t, accountSvc)
	recorder := &recordingAuditRecorder{}
	authSvc.SetAuditRecorder(recorder)

	userToken := issueAccessTokenForTestUser(t, authSvc, testUserUsername)
	req := httptest.NewRequest(http.MethodPost, "/api/audit/logs/cleanup", nil)
	req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: userToken})

	rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	last, ok := recorder.Last()
	if !ok {
		t.Fatal("expected denied audit event to be recorded")
	}
	if last.Action != "audit.logs.cleanup" {
		t.Fatalf("expected action audit.logs.cleanup, got %s", last.Action)
	}
	if last.Result != audit.ResultDenied {
		t.Fatalf("expected denied result, got %s", last.Result)
	}
}

func TestMiddleware_RecordsDeniedForIncludedHighRiskReadEndpoints(t *testing.T) {
	authSvc, accountSvc, db := setupAuthTestService(t)
	defer db.Close()
	_, _ = seedAuthUsers(t, accountSvc)

	userToken := issueAccessTokenForTestUser(t, authSvc, testUserUsername)
	tests := []struct {
		name           string
		path           string
		expectedAction string
	}{
		{name: "accounts list", path: "/api/accounts", expectedAction: "account.list"},
		{name: "accounts list trailing slash", path: "/api/accounts/", expectedAction: "account.list"},
		{name: "roles list", path: "/api/roles", expectedAction: "role.list"},
		{name: "roles list trailing slash", path: "/api/roles/", expectedAction: "role.list"},
		{name: "permissions list", path: "/api/permissions", expectedAction: "permission.list"},
		{name: "config read", path: "/api/config", expectedAction: "config.read"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			recorder := &recordingAuditRecorder{}
			authSvc.SetAuditRecorder(recorder)

			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: userToken})

			rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})

			if rec.Code != http.StatusForbidden {
				t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
			}
			last, ok := recorder.Last()
			if !ok {
				t.Fatal("expected denied audit event to be recorded")
			}
			if last.Action != tc.expectedAction {
				t.Fatalf("expected action %s, got %s", tc.expectedAction, last.Action)
			}
			if last.Result != audit.ResultDenied {
				t.Fatalf("expected denied result, got %s", last.Result)
			}
			if got, _ := last.Metadata["code"].(string); got != "auth.permission_denied" {
				t.Fatalf("expected metadata code auth.permission_denied, got %v", last.Metadata["code"])
			}
		})
	}
}

func TestMiddleware_RecordsDeniedOnInvalidTokenForProtectedEndpoint(t *testing.T) {
	authSvc, _, db := setupAuthTestService(t)
	defer db.Close()
	recorder := &recordingAuditRecorder{}
	authSvc.SetAuditRecorder(recorder)

	req := httptest.NewRequest(http.MethodPost, "/api/accounts", nil)
	req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: "not-a-valid-token"})

	rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected status %d, got %d", http.StatusUnauthorized, rec.Code)
	}
	last, ok := recorder.Last()
	if !ok {
		t.Fatal("expected denied audit event to be recorded")
	}
	if last.Action != "account.create" {
		t.Fatalf("expected action account.create, got %s", last.Action)
	}
	if last.Result != audit.ResultDenied {
		t.Fatalf("expected denied result, got %s", last.Result)
	}
	if got, _ := last.Metadata["code"].(string); got != "auth.invalid_token" {
		t.Fatalf("expected metadata code auth.invalid_token, got %v", last.Metadata["code"])
	}
}

func TestMiddleware_DoesNotRecordDeniedForExcludedBrowsePath(t *testing.T) {
	authSvc, accountSvc, db := setupAuthTestService(t)
	defer db.Close()
	_, _ = seedAuthUsers(t, accountSvc)
	recorder := &recordingAuditRecorder{}
	authSvc.SetAuditRecorder(recorder)

	userToken := issueAccessTokenForTestUser(t, authSvc, testUserUsername)
	req := httptest.NewRequest(http.MethodGet, "/api/browse/base-directories", nil)
	req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: userToken})

	rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected status %d, got %d", http.StatusForbidden, rec.Code)
	}
	if recorder.Count() != 0 {
		t.Fatalf("expected no denied audit event for excluded browse path, got %d", recorder.Count())
	}
}

func TestMiddleware_AllowsAndInjectsClaims_WhenAuthorized(t *testing.T) {
	authSvc, accountSvc, db := setupAuthTestService(t)
	defer db.Close()
	_, _ = seedAuthUsers(t, accountSvc)

	adminToken := issueAccessTokenForTestUser(t, authSvc, testAdminUsername)
	req := httptest.NewRequest(http.MethodGet, "/api/accounts", nil)
	req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: adminToken})

	called := false
	rec := executeMiddlewareRequest(t, authSvc, req, func(w http.ResponseWriter, r *http.Request) {
		called = true
		claims, ok := auth.ClaimsFromContext(r.Context())
		if !ok {
			t.Fatal("expected claims in request context")
		}
		if claims.Username != testAdminUsername {
			t.Fatalf("expected username %q, got %q", testAdminUsername, claims.Username)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	if !called {
		t.Fatal("expected next handler to be called")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected status %d, got %d", http.StatusNoContent, rec.Code)
	}
}

func TestAPIPreflightCompletesWithoutInvokingHandler(t *testing.T) {
	svc, _, db := setupAuthTestService(t)
	defer db.Close()
	req := httptest.NewRequest(http.MethodOptions, "/api/health", nil)
	rec := executeMiddlewareRequest(t, svc, req, func(http.ResponseWriter, *http.Request) {
		t.Fatal("application handler received preflight")
	})
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("preflight status %d, body %q", rec.Code, rec.Body.String())
	}
	// WebDAV handles its own capability negotiation.
	dav := executeMiddlewareRequest(t, svc, httptest.NewRequest(http.MethodOptions, "/dav/", nil), func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("DAV", "1, 2")
	})
	if dav.Header().Get("DAV") == "" {
		t.Fatal("WebDAV negotiation was intercepted")
	}
}

func TestReaderCanUseArchiveControls(t *testing.T) {
	svc, accounts, db := setupAuthTestService(t)
	defer db.Close()
	_, user := seedAuthUsers(t, accounts)
	result, err := db.Exec("INSERT INTO space(space_name, space_path) VALUES (?, ?)", "archive", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	err = accounts.ReplaceUserPermissions(t.Context(), user.ID, []*account.UserSpacePermission{{UserID: user.ID, SpaceID: id, Permission: account.PermissionRead}})
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: auth.AccessCookieName, Value: issueAccessTokenForTestUser(t, svc, user.Username)}
	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		req := httptest.NewRequest(method, fmt.Sprintf("/api/spaces/%d/files/archive-downloads", id), nil)
		req.AddCookie(cookie)
		rec := executeMiddlewareRequest(t, svc, req, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		if rec.Code != http.StatusNoContent {
			t.Errorf("%s returned %d", method, rec.Code)
		}
	}
}

func TestFilePreviewRequiresCurrentReadPermissions(t *testing.T) {
	svc, accounts, db := setupAuthTestService(t)
	defer db.Close()
	_, user := seedAuthUsers(t, accounts)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
	if err := os.WriteFile(filepath.Join(root, "audio.mp3"), frame, 0600); err != nil {
		t.Fatal(err)
	}
	result, err := db.Exec("INSERT INTO space(space_name, space_path) VALUES (?, ?)", "preview", root)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	spacehandler.NewHandler(space.NewService(spacestore.NewStore(db)), nil, accounts).RegisterRoutes(mux)
	handler := svc.Middleware(mux)
	cookie := &http.Cookie{Name: auth.AccessCookieName, Value: issueAccessTokenForTestUser(t, svc, user.Username)}
	check := func(cookie *http.Cookie, want int) {
		t.Helper()
		for _, request := range []struct {
			method, path, byteRange, body, kind string
			status                              int
		}{
			{http.MethodGet, "hello.txt", "", "hello", "text", http.StatusOK},
			{http.MethodHead, "audio.mp3", "", "", "audio", http.StatusOK},
			{http.MethodGet, "audio.mp3", "bytes=0-3", string(frame[:4]), "audio", http.StatusPartialContent},
		} {
			req := httptest.NewRequest(request.method, fmt.Sprintf("/api/spaces/%d/preview?path=%s", id, request.path), nil)
			if request.byteRange != "" {
				req.Header.Set("Range", request.byteRange)
			}
			if cookie != nil {
				req.AddCookie(cookie)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if want != http.StatusOK {
				if rec.Code != want || rec.Header().Get("X-Cohesion-Preview-Kind") != "" {
					t.Fatalf("%s %s: status %d, want %d, headers %v", request.method, request.path, rec.Code, want, rec.Header())
				}
				continue
			}
			if rec.Code != request.status || rec.Body.String() != request.body || rec.Header().Get("X-Cohesion-Preview-Kind") != request.kind {
				t.Fatalf("%s %s: status %d, body %q, headers %v", request.method, request.path, rec.Code, rec.Body, rec.Header())
			}
		}
	}

	check(nil, http.StatusUnauthorized)
	check(cookie, http.StatusForbidden)
	membership := []*account.UserSpacePermission{{UserID: user.ID, SpaceID: id, Permission: account.PermissionRead}}
	if err := accounts.ReplaceUserPermissions(t.Context(), user.ID, membership); err != nil {
		t.Fatal(err)
	}
	check(cookie, http.StatusOK)
	if err := accounts.ReplaceRolePermissions(t.Context(), string(user.Role), []string{auth.PermissionSpaceRead}); err != nil {
		t.Fatal(err)
	}
	check(cookie, http.StatusForbidden)
	if err := accounts.ReplaceRolePermissions(t.Context(), string(user.Role), []string{auth.PermissionFileRead}); err != nil {
		t.Fatal(err)
	}
	check(cookie, http.StatusOK)
	if err := accounts.ReplaceUserPermissions(t.Context(), user.ID, nil); err != nil {
		t.Fatal(err)
	}
	check(cookie, http.StatusForbidden)
}

func TestStorageRoleRequirements(t *testing.T) {
	svc, accounts, db := setupAuthTestService(t)
	defer db.Close()
	_, user := seedAuthUsers(t, accounts)
	handler := svc.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		path  string
		perms []string
		want  int
	}{
		{"/api/library/storage", []string{auth.PermissionFileRead}, 403},
		{"/api/library/storage", []string{auth.PermissionFileRead, auth.PermissionSpaceRead}, 204},
		{"/api/library/storage/trash", []string{auth.PermissionFileRead, auth.PermissionSpaceRead}, 403},
		{"/api/library/storage/trash", []string{auth.PermissionFileRead, auth.PermissionSpaceRead, auth.PermissionFileWrite}, 204},
	} {
		if err := accounts.ReplaceRolePermissions(t.Context(), string(user.Role), tc.perms); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, tc.path, nil)
		req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: issueAccessTokenForTestUser(t, svc, user.Username)})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("%s %v: got %d, want %d", tc.path, tc.perms, rec.Code, tc.want)
		}
	}
}
