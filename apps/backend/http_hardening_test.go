package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/account"
	accountstore "taeu.kr/cohesion/internal/account/store"
	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/space"
	spacehandler "taeu.kr/cohesion/internal/space/handler"
	spacestore "taeu.kr/cohesion/internal/space/store"
	"taeu.kr/cohesion/internal/system"
)

func TestServerHardeningAndAudit(t *testing.T) {
	setGoEnvForTest(t, "development")
	state, files := t.TempDir(), t.TempDir()
	const secret = "test-jwt-secret-for-http-hardening"
	t.Setenv("COHESION_JWT_SECRET", secret)
	t.Setenv("COHESION_JWT_SECRET_FILE", "")
	t.Setenv("COHESION_SFTP_HOST_KEY_FILE", filepath.Join(state, "host-key"))
	t.Setenv("COHESION_ADMIN_USER", "")
	t.Setenv("COHESION_ADMIN_PASSWORD", "")
	t.Setenv(system.RuntimeRootDirEnv, state)
	if err := os.WriteFile(filepath.Join(files, "preview.pdf"), []byte("%PDF-1.7\nfixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(files, "inbox"), 0700); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	db, err := sql.Open("sqlite3", filepath.Join(state, "cohesion.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	spaceStore := spacestore.NewStore(db)
	spaces := space.NewService(spaceStore)
	testSpace, err := spaceStore.Create(ctx, &space.CreateSpaceRequest{SpaceName: "Audit files", SpacePath: files})
	if err != nil {
		t.Fatal(err)
	}
	transfers, err := spacehandler.NewTransferRuntime(ctx, db, spaces, filepath.Join(state, "transfers"))
	if err != nil {
		t.Fatal(err)
	}
	library := testLibraryIndex(t, db, spaces)
	server, _, _, audits, err := createServer(db, nil, nil, nil, spaces, transfers, library)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Shutdown(ctx)
	defer audits.Close(ctx)
	if server.ReadHeaderTimeout != 10*time.Second || server.IdleTimeout != 120*time.Second ||
		server.ReadTimeout != 0 || server.WriteTimeout != 0 {
		t.Fatalf("unexpected HTTP timeouts: read headers %s, idle %s, read %s, write %s",
			server.ReadHeaderTimeout, server.IdleTimeout, server.ReadTimeout, server.WriteTimeout)
	}

	var access string
	send := func(id, method, route, body string, want int, token string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, route, strings.NewReader(body))
		req.Header.Set("X-Request-Id", id)
		req.Header.Set("X-Cohesion-Actor", "untrusted")
		if token != "" {
			req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: token})
		}
		rec := httptest.NewRecorder()
		server.Handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, route, rec.Code, want, rec.Body)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatalf("%s %s: missing security headers: %v", method, route, rec.Header())
		}
		referrer := "same-origin"
		if route == "/api/shared-file" {
			referrer = "no-referrer"
		}
		if got := rec.Header().Get("Referrer-Policy"); got != referrer {
			t.Fatalf("%s %s: Referrer-Policy = %q, want %q", method, route, got, referrer)
		}
		return rec
	}
	send("health", "GET", "/api/health", "", 200, "")
	send("unauthorized", "GET", "/api/auth/me", "", 401, "")
	send("shared-file", "GET", "/api/shared-file", "", 404, "")
	missing := send("missing", "GET", "/api/does-not-exist", "", 404, "")
	if missing.Header().Get("Content-Type") != "application/json" || strings.TrimSpace(missing.Body.String()) != `{"error":"Not found"}` {
		t.Fatalf("unexpected API 404: %v %s", missing.Header(), missing.Body)
	}

	const (
		password  = "setup-password-audit-secret"
		wrong     = "invalid-password-audit-secret"
		setup     = `{"username":"admin","nickname":"Admin","password":"` + password + `"}`
		badLogin  = `{"username":"admin","password":"` + wrong + `"}`
		goodLogin = `{"username":"admin","password":"` + password + `"}`
	)
	send("setup", "POST", "/api/setup/admin", setup, 201, "")
	send("setup-conflict", "POST", "/api/setup/admin", setup, 409, "")
	send("login-failure", "POST", "/api/auth/login", badLogin, 401, "")
	login := send("login-success", "POST", "/api/auth/login", goodLogin, 200, "")
	for _, cookie := range login.Result().Cookies() {
		if cookie.Name == auth.AccessCookieName {
			access = cookie.Value
		}
	}
	send("profile", "PATCH", "/api/auth/me", `{"nickname":"Updated Admin"}`, 200, access)
	base := fmt.Sprintf("/api/spaces/%d", testSpace.ID)
	preview := send("preview", "GET", base+"/preview?path=preview.pdf", "", 200, access)
	if preview.Header().Get("Content-Type") != "application/pdf" || preview.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("unexpected PDF preview headers: %v", preview.Header())
	}
	send("preview-invalid", "GET", base+"/preview?path=missing.txt", "", 404, access)

	accounts := account.NewService(accountstore.NewStore(db))
	member, err := accounts.CreateUser(ctx, &account.CreateUserRequest{
		Username: "reader", Nickname: "Reader", Role: account.RoleUser, Password: "reader-password",
	})
	if err != nil {
		t.Fatal(err)
	}
	authService := auth.NewService(accounts, auth.Config{Secret: secret, AccessTokenTTL: time.Minute})
	memberPair, err := authService.IssueTokenPair(member)
	if err != nil {
		t.Fatal(err)
	}
	downloadRoute := base + "/files/download-links"
	requestRoute := base + "/files/file-requests"
	send("preview-denied", "GET", base+"/preview?path=preview.pdf", "", 403, memberPair.AccessToken)
	send("download-create-denied", "POST", downloadRoute, "", 403, memberPair.AccessToken)
	send("download-revoke-denied", "DELETE", downloadRoute, "", 403, memberPair.AccessToken)
	send("request-create-denied", "POST", requestRoute, "", 403, memberPair.AccessToken)
	send("request-close-denied", "DELETE", requestRoute, "", 403, memberPair.AccessToken)
	send("members", "PUT", base+"/members", fmt.Sprintf(`{"members":[{"userId":%d,"permission":"read"}]}`, member.ID), 204, access)

	type share struct {
		ID    int64  `json:"id"`
		Token string `json:"token"`
	}
	createShare := func(id, path, body string) share {
		t.Helper()
		rec := send(id, "POST", path, body, 201, access)
		var link share
		if err := json.NewDecoder(rec.Body).Decode(&link); err != nil || link.ID <= 0 || link.Token == "" {
			t.Fatalf("invalid share response: %+v, %v", link, err)
		}
		return link
	}
	const downloadBody = `{"path":"preview.pdf","days":1}`
	const requestBody = `{"days":1,"byteLimit":100}`
	download := createShare("download-create", downloadRoute, downloadBody)
	directDownload := createShare("download-create-direct", downloadRoute, downloadBody)
	send("download-revoke", "DELETE", fmt.Sprintf("%s?id=%d", downloadRoute, directDownload.ID), "", 204, access)
	request := createShare("request-create", requestRoute+"?folder=inbox", requestBody)
	directRequest := createShare("request-create-direct", requestRoute+"?folder=inbox", requestBody)
	send("request-close", "DELETE", fmt.Sprintf("%s?id=%d", requestRoute, directRequest.ID), "", 204, access)
	downloadShare := fmt.Sprintf("/api/me/shares/download/%d", download.ID)
	requestShare := fmt.Sprintf("/api/me/shares/request/%d", request.ID)
	expires := time.Now().Add(48 * time.Hour).Unix()
	expiry := fmt.Sprintf(`{"expires":%d}`, expires)
	send("download-update-denied", "PATCH", downloadShare, expiry, 401, "invalid-token")
	send("request-update-denied", "PATCH", requestShare, expiry, 401, "invalid-token")
	send("download-update", "PATCH", downloadShare, expiry, 204, access)
	send("request-update", "PATCH", requestShare, expiry, 204, access)
	send("download-close", "DELETE", downloadShare, "", 204, access)
	send("request-share-close", "DELETE", requestShare, "", 204, access)
	send("logout", "POST", "/api/auth/logout", "", 204, access)

	recordRestartAudit(audits, system.RestartRequest{Port: "8080", RequestID: "restart-ok"}, "system.restart.completed", audit.ResultSuccess, nil)
	recordRestartAudit(audits, system.RestartRequest{Port: "8081", RequestID: "restart-failed"}, "system.restart.failed", audit.ResultFailure, map[string]any{"error": "bind failed"})
	if err := audits.Close(ctx); err != nil {
		t.Fatal(err)
	}
	records, err := audits.List(ctx, audit.ListFilter{PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	byRequest := make(map[string]map[string]*audit.Log)
	for _, record := range records.Items {
		if byRequest[record.RequestID] == nil {
			byRequest[record.RequestID] = make(map[string]*audit.Log)
		}
		if byRequest[record.RequestID][record.Action] != nil {
			t.Fatalf("duplicate audit for %s %s", record.RequestID, record.Action)
		}
		byRequest[record.RequestID][record.Action] = record
		value := fmt.Sprint(record)
		for _, sensitive := range []string{password, wrong, download.Token, directDownload.Token, request.Token, directRequest.Token, access} {
			if strings.Contains(value, sensitive) {
				t.Fatalf("audit log %s contains a credential", record.Action)
			}
		}
		if record.Actor == "untrusted" {
			t.Fatalf("audit log used untrusted actor for %s", record.Action)
		}
	}

	check := func(id, action string, result audit.Result, metadata map[string]any) {
		t.Helper()
		record := byRequest[id][action]
		if record == nil || record.Result != result {
			t.Fatalf("%s: expected %s %s, got %+v", id, action, result, record)
		}
		for key, want := range metadata {
			if got := record.Metadata[key]; !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s metadata %s = %#v, want %#v", id, action, key, got, want)
			}
		}
	}
	check("setup", "setup.admin", audit.ResultSuccess, map[string]any{"username": "admin", "userId": float64(1)})
	check("setup-conflict", "setup.admin", audit.ResultFailure, map[string]any{"status": float64(409)})
	check("login-success", "auth.login", audit.ResultSuccess, map[string]any{"username": "admin", "userId": float64(1)})
	check("login-failure", "auth.login", audit.ResultFailure, map[string]any{"status": float64(401), "username": "admin"})
	check("logout", "auth.logout", audit.ResultSuccess, map[string]any{"username": "admin"})
	check("profile", "profile.update", audit.ResultSuccess, map[string]any{"username": "admin", "userId": float64(1), "changedFields": []any{"nickname"}})
	check("members", "space.members.replace", audit.ResultSuccess, map[string]any{"count": float64(1), "userIds": []any{float64(member.ID)}, "permissions": []any{"read"}})
	check("restart-ok", "system.restart.completed", audit.ResultSuccess, map[string]any{"port": "8080"})
	check("restart-failed", "system.restart.failed", audit.ResultFailure, map[string]any{"port": "8081", "error": "bind failed"})
	check("preview", "file.preview", audit.ResultSuccess, map[string]any{"path": "preview.pdf", "kind": "pdf"})
	check("preview-invalid", "file.preview", audit.ResultFailure, map[string]any{"status": float64(404)})
	check("download-create", "download_link.create", audit.ResultSuccess, map[string]any{"linkId": float64(download.ID), "itemCount": float64(1)})
	check("download-revoke", "download_link.revoke", audit.ResultSuccess, map[string]any{"linkId": float64(directDownload.ID)})
	check("request-create", "file_request.create", audit.ResultSuccess, map[string]any{"requestId": float64(request.ID), "folder": "inbox", "byteLimit": float64(100)})
	check("request-close", "file_request.close", audit.ResultSuccess, map[string]any{"requestId": float64(directRequest.ID)})
	check("download-update", "download_link.update", audit.ResultSuccess, map[string]any{"linkId": float64(download.ID), "expires": float64(expires)})
	check("request-update", "file_request.update", audit.ResultSuccess, map[string]any{"requestId": float64(request.ID), "expires": float64(expires)})
	check("download-update", "my_shares.update", audit.ResultSuccess, map[string]any{"shareId": float64(download.ID), "kind": "download", "expires": float64(expires)})
	check("request-update", "my_shares.update", audit.ResultSuccess, map[string]any{"shareId": float64(request.ID), "kind": "request", "expires": float64(expires)})
	check("download-close", "my_shares.close", audit.ResultSuccess, map[string]any{"shareId": float64(download.ID), "kind": "download"})
	check("request-share-close", "my_shares.close", audit.ResultSuccess, map[string]any{"shareId": float64(request.ID), "kind": "request"})
	check("download-close", "download_link.revoke", audit.ResultSuccess, map[string]any{"linkId": float64(download.ID)})
	check("request-share-close", "file_request.close", audit.ResultSuccess, map[string]any{"requestId": float64(request.ID)})

	for id, action := range map[string]string{
		"preview-denied": "file.preview", "download-create-denied": "download_link.create",
		"download-revoke-denied": "download_link.revoke", "request-create-denied": "file_request.create",
		"request-close-denied": "file_request.close",
	} {
		check(id, action, audit.ResultDenied, map[string]any{"status": float64(403), "reason": "space_permission_denied"})
	}
	check("download-update-denied", "download_link.update", audit.ResultDenied, map[string]any{"status": float64(401)})
	check("request-update-denied", "file_request.update", audit.ResultDenied, map[string]any{"status": float64(401)})
}
