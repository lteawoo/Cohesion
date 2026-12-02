package auth_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/space"
	spacehandler "taeu.kr/cohesion/internal/space/handler"
	spacestore "taeu.kr/cohesion/internal/space/store"
)

func TestNativeMediaRenewal(t *testing.T) {
	_, accounts, db := setupAuthTestService(t)
	defer db.Close()
	_, user := seedAuthUsers(t, accounts)
	configuration := auth.Config{Secret: "media-renewal-test", AccessTokenTTL: 15 * time.Minute, RefreshTTL: time.Hour}
	svc := auth.NewService(accounts, configuration)
	configuration.AccessTokenTTL = -time.Minute
	expired, err := auth.NewService(accounts, configuration).IssueTokenPair(user)
	if err != nil {
		t.Fatal(err)
	}
	access := &http.Cookie{Name: auth.AccessCookieName, Value: expired.AccessToken}
	refresh := &http.Cookie{Name: auth.RefreshCookieName, Value: expired.RefreshToken}

	root := t.TempDir()
	const filename = "녹음 & preview.mp3"
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
	if err := os.WriteFile(filepath.Join(root, filename), frame, 0600); err != nil {
		t.Fatal(err)
	}
	result, err := db.Exec("INSERT INTO space(space_name, space_path) VALUES (?, ?)", "preview", root)
	if err != nil {
		t.Fatal(err)
	}
	spaceID, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	member := &account.UserSpacePermission{UserID: user.ID, SpaceID: spaceID, Permission: account.PermissionRead}
	if err := accounts.ReplaceUserPermissions(t.Context(), user.ID, []*account.UserSpacePermission{member}); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	auth.NewHandler(svc).RegisterRoutes(mux)
	spacehandler.NewHandler(space.NewService(spacestore.NewStore(db)), nil, accounts).RegisterRoutes(mux)
	handler := svc.Middleware(mux)
	query := url.Values{"path": {filename}}
	previewPath := fmt.Sprintf("/api/spaces/%d/preview", spaceID)
	preview := previewPath + "?" + query.Encode()

	send := func(method, target, dest, site string, status int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://cohesion.test"+target, nil)
		req.Header.Set("Sec-Fetch-Site", site)
		req.Header.Set("Sec-Fetch-Dest", dest)
		req.Header.Set("Range", "bytes=0-3")
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s = %d, want %d: %s", method, target, rec.Code, status, rec.Body.String())
		}
		if status != http.StatusPartialContent && (rec.Header().Get("Content-Range") != "" || rec.Header().Get("X-Cohesion-Preview-Kind") != "") {
			t.Fatalf("range response headers on %d: %v", status, rec.Header())
		}
		return rec
	}
	sendMedia := func(target string, status int, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		return send(http.MethodGet, target, "audio", "same-origin", status, cookies...)
	}
	redirect := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		location := rec.Header().Get("Location")
		if rec.Header().Get("Cache-Control") != "private, no-store" || location == "" || rec.Body.Len() != 0 {
			t.Fatalf("unexpected redirect headers %v or body %q", rec.Header(), rec.Body.String())
		}
		return location
	}

	first := sendMedia(preview, http.StatusTemporaryRedirect, access)
	renewal := redirect(first)
	if len(first.Result().Cookies()) != 0 || redirect(sendMedia(preview, http.StatusTemporaryRedirect)) != renewal {
		t.Fatal("missing and expired access cookies should use the same renewal redirect")
	}
	send(http.MethodHead, preview, "audio", "same-origin", http.StatusUnauthorized)
	send(http.MethodGet, preview, "empty", "same-origin", http.StatusUnauthorized)
	send(http.MethodGet, preview, "audio", "same-site", http.StatusUnauthorized)
	send(http.MethodGet, preview, "audio", "", http.StatusUnauthorized)
	sendMedia(fmt.Sprintf("/api/spaces/%d/browse", spaceID), http.StatusUnauthorized)
	sendMedia(preview, http.StatusUnauthorized, &http.Cookie{Name: auth.AccessCookieName, Value: "invalid"})
	sendMedia(renewal, http.StatusUnauthorized)
	send(http.MethodGet, renewal, "video", "cross-site", http.StatusUnauthorized, refresh)

	renewed := sendMedia(renewal, http.StatusTemporaryRedirect, refresh)
	retry := redirect(renewed)
	retryURL, err := url.Parse(retry)
	if err != nil || retryURL.IsAbs() || retryURL.Path != previewPath || retryURL.Query().Get("path") != filename {
		t.Fatalf("renewal returned unexpected location %q: %v", retry, err)
	}
	cookies := renewed.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != auth.AccessCookieName || cookies[0].Path != "/" ||
		!cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("renewal must issue only an access cookie with the original protections")
	}
	access = cookies[0]
	sendMedia(retry, http.StatusUnauthorized)
	partial := sendMedia(retry, http.StatusPartialContent, access)
	if partial.Body.String() != string(frame[:4]) || partial.Header().Get("Content-Range") != "bytes 0-3/417" {
		t.Fatalf("unexpected range after renewing: %v %x", partial.Header(), partial.Body.Bytes())
	}

	if err := accounts.ReplaceRolePermissions(t.Context(), string(user.Role), []string{auth.PermissionSpaceRead}); err != nil {
		t.Fatal(err)
	}
	sendMedia(retry, http.StatusForbidden, access)
	if err := accounts.ReplaceRolePermissions(t.Context(), string(user.Role), []string{auth.PermissionFileRead}); err != nil {
		t.Fatal(err)
	}
	if err := accounts.ReplaceUserPermissions(t.Context(), user.ID, nil); err != nil {
		t.Fatal(err)
	}
	sendMedia(retry, http.StatusForbidden, access)
	if err := accounts.ReplaceUserPermissions(t.Context(), user.ID, []*account.UserSpacePermission{member}); err != nil {
		t.Fatal(err)
	}

	send(http.MethodPost, "/api/auth/logout", "", "", http.StatusNoContent, refresh)
	sendMedia(preview, http.StatusUnauthorized, access)
	sendMedia(retry, http.StatusUnauthorized, access)
	denied := sendMedia(renewal, http.StatusUnauthorized, refresh)
	if len(denied.Result().Cookies()) != 0 || denied.Header().Get("Location") != "" {
		t.Fatal("revoked refresh session issued an access cookie or a redirect")
	}
}
