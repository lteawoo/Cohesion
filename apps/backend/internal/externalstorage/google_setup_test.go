package externalstorage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"
	"sync"
	"testing"

	"taeu.kr/cohesion/internal/platform/database"
)

func TestGoogleSetup(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "setup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	const callback = "https://drive.example/api/external-storage/google/callback"
	const secret = "example-client-secret"
	document := []byte(`{"web":{"client_id":"ui-client","client_secret":"example-client-secret","redirect_uris":["https://drive.example/api/external-storage/google/callback"]}}`)
	start := func(env GoogleOAuthConfig) *Manager {
		t.Helper()
		manager, err := New(db, "test-encryption-key")
		if err != nil {
			t.Fatal(err)
		}
		if err := manager.InitializeGoogle(ctx, env); err != nil {
			t.Fatal(err)
		}
		return manager
	}
	checkConsentClient := func(manager *Manager, clientID, redirect string) {
		t.Helper()
		_, loginURL, err := manager.StartGoogle(ctx, 1, 0, "Test connection")
		if err != nil {
			t.Fatal(err)
		}
		consent, err := url.Parse(loginURL)
		if err != nil {
			t.Fatal(err)
		}
		if consent.Query().Get("client_id") != clientID || consent.Query().Get("redirect_uri") != redirect {
			t.Fatal("consent URL didn't use the configured client and callback")
		}
	}
	manager := start(GoogleOAuthConfig{})
	if manager.GoogleSetup().Status != GoogleSetupRequired || manager.GoogleEnabled() {
		t.Fatal("empty installation is already configured")
	}
	if _, err := manager.SaveGoogleSetup(ctx, []byte(`{"installed":{}}`), callback); !errors.Is(err, ErrGoogleOAuthFile) {
		t.Fatalf("desktop client error = %v", err)
	}
	if _, err := manager.SaveGoogleSetup(ctx, document, "https://other.example"+GoogleCallback); !errors.Is(err, ErrGoogleOAuthCallback) {
		t.Fatalf("unregistered callback error = %v", err)
	}
	if manager.GoogleEnabled() || start(GoogleOAuthConfig{}).GoogleEnabled() {
		t.Fatal("an invalid request changed runtime or durable state")
	}

	var group sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		group.Go(func() {
			_, err := manager.SaveGoogleSetup(ctx, document, callback)
			results <- err
		})
	}
	group.Wait()
	close(results)
	successes, conflicts := 0, 0
	for result := range results {
		switch {
		case result == nil:
			successes++
		case errors.Is(result, ErrGoogleOAuthConfigured):
			conflicts++
		default:
			t.Fatal(result)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent saves: %d successes, %d conflicts", successes, conflicts)
	}
	if got := manager.GoogleSetup(); got != (GoogleSetup{Status: GoogleSetupSaved, CallbackURL: callback}) {
		t.Fatalf("completed status = %+v", got)
	}
	checkConsentClient(manager, "ui-client", callback)
	var stored []byte
	if err := db.QueryRow(`SELECT client_secret FROM external_storage_google_oauth WHERE id = 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte(secret)) {
		t.Fatal("client secret is in plaintext")
	}
	checkConsentClient(start(GoogleOAuthConfig{}), "ui-client", callback)

	const envCallback = "https://managed.example/api/external-storage/google/callback"
	managed := start(GoogleOAuthConfig{ClientID: "env-client", ClientSecret: "env-secret", RedirectURI: envCallback})
	if managed.GoogleSetup().Status != GoogleSetupEnv {
		t.Fatal("environment configuration was not identified")
	}
	checkConsentClient(managed, "env-client", envCallback)
	if _, err := managed.SaveGoogleSetup(ctx, document, callback); !errors.Is(err, ErrGoogleOAuthConfigured) {
		t.Fatalf("server-managed settings error = %v", err)
	}
	checkConsentClient(start(GoogleOAuthConfig{}), "ui-client", callback)
}

func TestGoogleSetupWithoutOptionalRedirectList(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "minimal-client.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	manager, err := New(db, "test-encryption-key")
	if err != nil {
		t.Fatal(err)
	}
	document := []byte(`{"web":{"client_id":"ui-client","client_secret":"example-client-secret"}}`)
	if _, err := manager.SaveGoogleSetup(ctx, document, "http://drive.example"+GoogleCallback); !errors.Is(err, ErrGoogleOAuthCallback) {
		t.Fatalf("insecure callback error = %v", err)
	}
	const callback = "https://drive.example/api/external-storage/google/callback"
	got, err := manager.SaveGoogleSetup(ctx, document, callback)
	if want := (GoogleSetup{Status: GoogleSetupSaved, CallbackURL: callback}); err != nil || got != want {
		t.Fatalf("minimal Web client setup = %+v, %v", got, err)
	}
}
