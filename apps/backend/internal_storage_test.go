package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/account"
	accountstore "taeu.kr/cohesion/internal/account/store"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/config"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/space"
	spacehandler "taeu.kr/cohesion/internal/space/handler"
	spacestore "taeu.kr/cohesion/internal/space/store"
	"taeu.kr/cohesion/internal/system"
)

func makeStorageTestDirs(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDevelopmentStorageProtection(t *testing.T) {
	setGoEnvForTest(t, "development")
	root := t.TempDir()
	configDir := filepath.Join(root, "config")
	runtimeRoot := filepath.Join(root, "runtime")
	transferRoot := filepath.Join(root, "transfers")
	userRoot := filepath.Join(root, "personal")
	dataDir := filepath.Join(root, "data")
	makeStorageTestDirs(t, configDir, runtimeRoot, transferRoot, userRoot, dataDir)
	t.Setenv(system.RuntimeRootDirEnv, runtimeRoot)
	t.Setenv("COHESION_JWT_SECRET_FILE", "")
	t.Setenv(config.ProductionStateRootEnv, root)
	secrets := prewarmedSecrets{
		jwtSecretPath:   filepath.Join(root, "jwt_secret"),
		sftpHostKeyPath: filepath.Join(configDir, "secrets", "host_key"),
	}

	for _, tc := range []struct {
		name, dbPath     string
		blocked, allowed []string
	}{
		{"in memory", ":memory:", nil, []string{dataDir}},
		{"memory URI", "file:storage-test?mode=memory", nil, []string{dataDir}},
		{"shared parent", filepath.Join(root, "cohesion.db"), []string{filepath.Join(root, "cohesion.db-wal")}, []string{userRoot, dataDir}},
		{"dedicated data directory", filepath.Join(dataDir, "cohesion.db"), []string{dataDir, filepath.Join(dataDir, "subdir")}, []string{userRoot}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := sql.Open("sqlite3", tc.dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			svc := space.NewService(nil)
			svc.SetDownloadStorage(transferRoot)
			if err := configureInternalStorage(t.Context(), db, svc, configDir, secrets); err != nil {
				t.Fatal(err)
			}
			protected := []string{
				root, configDir, filepath.Join(configDir, "secrets"), runtimeRoot, transferRoot, secrets.jwtSecretPath,
			}
			for _, path := range append(protected, tc.blocked...) {
				if overlap, err := svc.OverlapsDownloadStorage(path); !overlap || err != nil {
					t.Errorf("expected %s to overlap, got %t, %v", path, overlap, err)
				}
			}
			for _, path := range tc.allowed {
				if overlap, err := svc.OverlapsDownloadStorage(path); overlap || err != nil {
					t.Errorf("expected %s to stay available, got %t, %v", path, overlap, err)
				}
			}
		})
	}
}

func TestServerProtectsInternalStorageFromSpaceRoutes(t *testing.T) {
	setGoEnvForTest(t, "production")
	base := t.TempDir()
	state := filepath.Join(base, "state")
	configDir := filepath.Join(state, "config")
	dataDir := filepath.Join(state, "data")
	secretsDir := filepath.Join(state, "secrets")
	runtimeRoot := filepath.Join(base, "runtime")
	customJWTDir := filepath.Join(base, "jwt-files")
	customSFTPDir := filepath.Join(base, "sftp-files")
	databaseDir := filepath.Join(base, "sqlite")
	userRoot := filepath.Join(base, "personal")
	makeStorageTestDirs(t, configDir, dataDir, secretsDir, filepath.Join(state, "runtime"), runtimeRoot, customJWTDir, customSFTPDir, databaseDir, userRoot)
	t.Setenv(config.ProductionStateRootEnv, state)
	t.Setenv(system.RuntimeRootDirEnv, runtimeRoot)
	const tokenSecret = "test-token-secret-for-storage-regressions"
	t.Setenv("COHESION_JWT_SECRET", tokenSecret)
	t.Setenv("COHESION_JWT_SECRET_FILE", filepath.Join(customJWTDir, "jwt_secret"))
	t.Setenv("COHESION_SFTP_HOST_KEY_FILE", filepath.Join(customSFTPDir, "host_key"))
	t.Setenv("COHESION_ADMIN_USER", "")
	t.Setenv("COHESION_ADMIN_PASSWORD", "")

	for _, dir := range []string{secretsDir, userRoot} {
		if err := os.WriteFile(filepath.Join(dir, "fixture.txt"), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite3", filepath.Join(databaseDir, "cohesion.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	accounts := account.NewService(accountstore.NewStore(db))
	if _, err := accounts.CreateRole(ctx, "space-operator", "Space operator"); err != nil {
		t.Fatal(err)
	}
	if err := accounts.ReplaceRolePermissions(ctx, "space-operator", []string{auth.PermissionSpaceWrite, auth.PermissionFileRead, auth.PermissionFileWrite}); err != nil {
		t.Fatal(err)
	}
	user, err := accountstore.NewStore(db).CreateUser(ctx, &account.CreateUserRequest{
		Username: "operator", Nickname: "Operator", Role: "space-operator",
	}, "unused")
	if err != nil {
		t.Fatal(err)
	}
	spaceStore := spacestore.NewStore(db)
	spaces := space.NewService(spaceStore)
	legacy, err := spaceStore.Create(ctx, &space.CreateSpaceRequest{SpaceName: "Legacy", SpacePath: secretsDir})
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.ReplaceUserPermissions(ctx, user.ID, []*account.UserSpacePermission{
		{UserID: user.ID, SpaceID: legacy.ID, Permission: account.PermissionWrite},
	}); err != nil {
		t.Fatal(err)
	}

	transferRoot, err := resolveTransferRootDir()
	if err != nil {
		t.Fatal(err)
	}
	transfers, err := spacehandler.NewTransferRuntime(ctx, db, spaces, transferRoot)
	if err != nil {
		t.Fatal(err)
	}
	library := testLibraryIndex(t, db, spaces)
	server, _, _, audit, err := createServer(db, nil, nil, nil, spaces, transfers, library)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Shutdown(ctx)
	defer audit.Close(ctx)
	authSvc := auth.NewService(accounts, auth.Config{
		Secret: tokenSecret, Issuer: "cohesion", AccessTokenTTL: time.Minute, RefreshTTL: time.Minute,
	})
	pair, err := authSvc.IssueTokenPair(user)
	if err != nil {
		t.Fatal(err)
	}
	request := func(t *testing.T, method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: auth.AccessCookieName, Value: pair.AccessToken})
		rec := httptest.NewRecorder()
		server.Handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec
	}

	protected := []string{base, state, configDir, dataDir, secretsDir, transferRoot, filepath.Join(state, "runtime"),
		runtimeRoot, customJWTDir, customSFTPDir, databaseDir}
	for i, path := range append(protected, userRoot) {
		t.Run(path, func(t *testing.T) {
			body, err := json.Marshal(space.CreateSpaceRequest{SpaceName: fmt.Sprintf("Folder %d", i), SpacePath: path})
			if err != nil {
				t.Fatal(err)
			}
			rec := request(t, http.MethodPost, "/api/spaces/validate-root", string(body), http.StatusOK)
			var result space.SpaceRootValidationResult
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if path == userRoot {
				if !result.Valid {
					t.Fatal(result)
				}
				request(t, http.MethodPost, "/api/spaces", string(body), http.StatusCreated)
			} else {
				if result.Valid || result.Code != space.SpaceRootValidationCodeReservedStorageOverlap {
					t.Fatal(result)
				}
				request(t, http.MethodPost, "/api/spaces", string(body), http.StatusForbidden)
			}
		})
	}

	for _, endpoint := range []struct{ method, path, body string }{
		{"GET", "/browse", ""},
		{"GET", "/preview?path=fixture.txt", ""},
		{"HEAD", "/preview?path=fixture.txt", ""},
		{"GET", "/files/download?path=fixture.txt", ""},
		{"POST", "/files/download-ticket", `{"path":"fixture.txt"}`},
		{"POST", "/files/download-multiple", `{"paths":["fixture.txt"]}`},
		{"POST", "/files/download-multiple-ticket", `{"paths":["fixture.txt","other.txt"]}`},
		{"POST", "/files/archive-downloads", `{"paths":["."]}`},
		{"POST", "/files/copy", `{"sources":["fixture.txt"]}`},
	} {
		t.Run(endpoint.method+" "+endpoint.path, func(t *testing.T) {
			request(t, endpoint.method, fmt.Sprintf("/api/spaces/%d%s", legacy.ID, endpoint.path), endpoint.body, http.StatusForbidden)
		})
	}

	personal, err := spaces.GetSpaceByName(ctx, fmt.Sprintf("Folder %d", len(protected)))
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.ReplaceUserPermissions(ctx, user.ID, []*account.UserSpacePermission{
		{UserID: user.ID, SpaceID: personal.ID, Permission: account.PermissionRead},
	}); err != nil {
		t.Fatal(err)
	}
	download := request(t, http.MethodGet, fmt.Sprintf("/api/spaces/%d/files/download?path=fixture.txt", personal.ID), "", http.StatusOK)
	if download.Body.String() != "fixture" {
		t.Fatalf("ordinary file read: %q", download.Body)
	}

}
