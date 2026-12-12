package externalstorage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/platform/database"
)

func TestCancelGoogleAuthorization(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "external.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	storage, err := New(db, "integration-secret")
	if err != nil {
		t.Fatal(err)
	}
	err = storage.InitializeGoogle(ctx, GoogleOAuthConfig{
		ClientID: "test-client", ClientSecret: "test-secret", RedirectURI: "http://localhost:31818" + GoogleCallback,
	})
	if err != nil {
		t.Fatal(err)
	}
	exchanging := make(chan struct{})
	resumeExchange := make(chan struct{})
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			code := r.FormValue("code")
			if code == "canceled-before-exchange" {
				t.Error("canceled state must never be sent to Google")
			}
			if code == "cancel-during-exchange" {
				close(exchanging)
				select {
				case <-resumeExchange:
				case <-r.Context().Done():
					return
				}
			}
			_ = json.NewEncoder(w).Encode(googleToken{Access: "access", Refresh: code, Scope: googleScope})
		case "/about":
			_ = json.NewEncoder(w).Encode(map[string]googleAccount{"user": {ID: "test-account", Email: "test@example.test"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	defer func() {
		select {
		case <-resumeExchange:
		default:
			close(resumeExchange)
		}
	}()
	google := storage.google.Load()
	google.http = api.Client()
	google.tokenURL = api.URL + "/token"
	google.apiURL = api.URL
	start := func(connectionID int64) string {
		t.Helper()
		state, _, err := storage.StartGoogle(ctx, 1, connectionID, "Drive fixture")
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	cancel := func(actor int64, state string) {
		t.Helper()
		if err := storage.CancelGoogle(actor, state); err != nil {
			t.Fatal(err)
		}
	}

	state := start(0)
	cancel(2, state)
	if ready, err := storage.GoogleStatus(1, state); err != nil || ready {
		t.Fatalf("another user canceled the draft: ready=%v, err=%v", ready, err)
	}
	cancel(1, state)
	cancel(1, state)
	if err := storage.CompleteGoogle(ctx, 1, state, "canceled-before-exchange"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("callback after cancellation: %v", err)
	}

	ready := start(0)
	if err := storage.CompleteGoogle(ctx, 1, ready, "disposable-refresh"); err != nil {
		t.Fatal(err)
	}
	cancel(1, ready)
	if _, err := storage.CreateGoogleConnection(ctx, 1, ready); !errors.Is(err, ErrInvalid) {
		t.Fatalf("canceled draft should not be usable: %v", err)
	}

	retry := start(0)
	if err := storage.CompleteGoogle(ctx, 1, retry, "original-refresh"); err != nil {
		t.Fatal(err)
	}
	connectionID, err := storage.CreateGoogleConnection(ctx, 1, retry)
	if err != nil {
		t.Fatal(err)
	}

	reauth := start(connectionID)
	completed := make(chan error, 1)
	go func() { completed <- storage.CompleteGoogle(ctx, 1, reauth, "cancel-during-exchange") }()
	select {
	case <-exchanging:
	case err := <-completed:
		t.Fatalf("reauthorization stopped before the exchange: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("reauthorization never reached the token exchange")
	}
	cancel(1, reauth)
	close(resumeExchange)
	if err := <-completed; !errors.Is(err, ErrInvalid) {
		t.Fatalf("reauthorization should be canceled: %v", err)
	}
	connection, err := storage.get(ctx, connectionID)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := storage.unseal(connection.secret)
	if err != nil || secret != "original-refresh" {
		t.Fatalf("cancellation changed the connection: %v", err)
	}

	reauth = start(connectionID)
	if err := storage.CompleteGoogle(ctx, 1, reauth, "new-refresh"); err != nil {
		t.Fatal(err)
	}
	if err := storage.CancelGoogle(1, reauth); !errors.Is(err, ErrOAuthCompleted) {
		t.Fatalf("cancellation after completed reauthorization: %v", err)
	}
}

func TestGoogleOAuthAndReadOnlySpace(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "external.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	verifiers := make(chan string, 2)
	folder := googleFile{ID: "folder-id", Name: "테스트 폴더", MIME: driveFolderMIME, Parents: []string{"root-id"}}
	root := googleFile{ID: "root-id", Name: "My Drive", MIME: driveFolderMIME}
	file := googleFile{ID: "file-id", Name: "sample.txt", MIME: "text/plain", Size: "7", Parents: []string{"folder-id"}}
	file.Caps.Download = true
	duplicate := file
	duplicate.ID = "duplicate-id"
	outside := file
	outside.ID = "outside-id"
	outside.Parents = []string{"root-id"}
	native := file
	native.ID = "native-id"
	native.MIME = "application/vnd.google-apps.document"
	files := map[string]googleFile{"root": root, "root-id": root, "folder-id": folder, "file-id": file, "outside-id": outside, "duplicate-id": duplicate}
	respond := func(w http.ResponseWriter, data any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(data); err != nil {
			t.Error(err)
		}
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Get("client_id") != "test-client" || r.Form.Get("client_secret") != "test-secret" {
				t.Error("missing client authentication")
			}
			if r.Form.Get("grant_type") == "authorization_code" {
				if r.Form.Get("code") != "test-code" || r.Form.Get("redirect_uri") != "http://localhost:31818"+GoogleCallback {
					t.Error("invalid authorization code exchange")
				}
				verifiers <- r.Form.Get("code_verifier")
			} else if r.Form.Get("refresh_token") != "test-refresh" {
				http.Error(w, "invalid grant", http.StatusBadRequest)
				return
			}
			respond(w, map[string]string{"access_token": "access", "refresh_token": "test-refresh", "scope": googleScope})
			return
		}
		if r.Header.Get("Authorization") != "Bearer access" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/about":
			respond(w, map[string]googleAccount{"user": {ID: "personal-account", Email: "test@example.test"}})
		case "/files":
			switch q := r.URL.Query().Get("q"); {
			case strings.HasPrefix(q, "'root-id'"):
				respond(w, map[string]any{"files": []googleFile{folder}})
			case strings.HasPrefix(q, "'folder-id'") && r.URL.Query().Get("pageToken") == "":
				respond(w, map[string]any{"files": []googleFile{file, native}, "nextPageToken": "second"})
			case strings.HasPrefix(q, "'folder-id'"):
				respond(w, map[string]any{"files": []googleFile{duplicate}})
			default:
				t.Errorf("unexpected list query %q", q)
			}
		default:
			id := strings.TrimPrefix(r.URL.Path, "/files/")
			file, ok := files[id]
			if !ok {
				http.NotFound(w, r)
				return
			}
			if r.URL.Query().Get("alt") == "media" {
				_, _ = io.WriteString(w, "fixture")
				return
			}
			respond(w, file)
		}
	}))
	defer api.Close()
	storage, err := New(db, "integration-secret")
	if err != nil {
		t.Fatal(err)
	}
	const callback = "http://localhost:31818" + GoogleCallback
	document := []byte(`{"web":{"client_id":"test-client","client_secret":"test-secret","redirect_uris":["http://localhost:31818/api/external-storage/google/callback"]}}`)
	if _, err := storage.SaveGoogleSetup(ctx, document, callback); err != nil {
		t.Fatal(err)
	}
	google := storage.google.Load()
	google.http = api.Client()
	google.tokenURL = api.URL + "/token"
	google.apiURL = api.URL

	state, consentURL, err := storage.StartGoogle(ctx, 1, 0, "Drive fixture")
	if err != nil {
		t.Fatal(err)
	}
	url, err := url.Parse(consentURL)
	if err != nil || url.Query().Get("scope") != googleScope || url.Query().Get("code_challenge_method") != "S256" {
		t.Fatalf("invalid consent URL: %v", err)
	}
	if err := storage.CompleteGoogle(ctx, 2, state, "test-code"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wrong actor: %v", err)
	}
	if err := storage.CompleteGoogle(ctx, 1, state, "test-code"); err != nil {
		t.Fatal(err)
	}
	verifier := <-verifiers
	challenge := sha256.Sum256([]byte(verifier))
	if verifier == "" || url.Query().Get("code_challenge") != base64.RawURLEncoding.EncodeToString(challenge[:]) {
		t.Fatal("PKCE verifier and challenge mismatch")
	}
	if err := storage.CompleteGoogle(ctx, 1, state, "test-code"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("callback replay: %v", err)
	}
	if ready, err := storage.GoogleStatus(1, state); !ready || err != nil {
		t.Fatalf("expected authorized draft: %v %v", ready, err)
	}
	folders, err := storage.BrowseGoogleDraft(ctx, 1, state, "")
	if err != nil || len(folders) != 1 || !folders[0].IsDir {
		t.Fatalf("selectable folders: %+v %v", folders, err)
	}
	id, err := storage.CreateGoogleSpace(ctx, 1, "Google space", folders[0].Path, state, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.CreateGoogleConnection(ctx, 1, state); !errors.Is(err, ErrInvalid) {
		t.Fatalf("draft reused: %v", err)
	}
	items, err := storage.Browse(ctx, id, "")
	if err != nil || len(items) != 2 || items[0].Name != items[1].Name || items[0].Path == items[1].Path {
		t.Fatalf("expected distinct file identifiers across pages: %+v %v", items, err)
	}
	data, err := storage.Open(ctx, id, items[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := io.ReadAll(data)
	data.Close()
	if err != nil || string(bytes) != "fixture" {
		t.Fatalf("download content: %q %v", bytes, err)
	}
	if _, err := storage.Open(ctx, id, googlePart(outside)); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("read outside folder: %v", err)
	}
	connections, err := storage.List(ctx)
	if err != nil || len(connections) != 1 {
		t.Fatalf("list connections: %v %v", connections, err)
	}
	exposed, err := json.Marshal(connections)
	if err != nil || strings.Contains(string(exposed), "test-refresh") || strings.Contains(string(connections[0].secret), "test-refresh") {
		t.Fatal("refresh token leaked")
	}
	if err := storage.SetPaused(ctx, connections[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Open(ctx, id, items[0].Path); !errors.Is(err, ErrPaused) {
		t.Fatalf("read after pause: %v", err)
	}
}
