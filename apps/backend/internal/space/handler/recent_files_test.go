package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/space"
	spacestore "taeu.kr/cohesion/internal/space/store"
)

func TestRecentFilesRoutes(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "library.db")+"?_foreign_keys=on")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	dir, hidden := t.TempDir(), t.TempDir()
	if _, err := db.Exec("INSERT INTO space(space_name,space_path) VALUES('shared',?),('protected',?)", dir, hidden); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO users(username,password_hash,nickname) VALUES ('reader','x','Reader'),('other','x','Other')"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "test.txt"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	service := space.NewService(spacestore.NewStore(db))
	service.SetInternalStorageRoots(hidden)
	access := &fakeSearchSpaceAccessService{allowedBySpace: map[int64]bool{1: true, 2: true}}
	h := NewHandler(service, nil, access)
	index, err := libraryindex.New(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.SetLibraryIndex(index)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); index.Run(ctx) }()
	defer func() { stop(); <-done }()
	found, err := index.Search(ctx, []int64{1}, "test", 1)
	if err != nil || len(found) != 1 {
		t.Fatalf("baseline: %v %v", found, err)
	}

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	request := func(user int64, method, endpoint, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/library/recent"+endpoint, strings.NewReader(body))
		if user != 0 {
			name := "reader"
			if user == 2 {
				name = "other"
			}
			req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: user, Username: name}))
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s user %d: got %d %v: %s", method, endpoint, user, w.Code, w.Header(), w.Body.String())
		}
		return w.Body.String()
	}
	recent := func(user int64, kind string) []map[string]any {
		t.Helper()
		var result struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal([]byte(request(user, "GET", "?kind="+kind, "", 200)), &result); err != nil || result.Items == nil {
			t.Fatalf("invalid items: %v %v", result, err)
		}
		return result.Items
	}
	const opened = `{"spaceId":1,"path":"test.txt"}`
	request(0, "GET", "?kind=opened", "", 401)
	request(0, "POST", "/opened", opened, 401)
	request(1, "GET", "?kind=bad", "", 400)
	request(1, "POST", "/opened", `{"spaceId":1,"path":"test.txt","userId":2}`, 400)
	request(1, "POST", "/opened", `{"spaceId":2,"path":"test.txt"}`, 403)
	request(1, "POST", "/opened", `{"spaceId":1,"path":"../private.txt"}`, 403)
	request(1, "POST", "/opened", `{"spaceId":1,"path":"missing.txt"}`, 404)
	request(1, "POST", "/opened", opened, 204)
	request(1, "POST", "/opened", opened, 204)
	items := recent(1, "opened")
	if len(items) != 1 || items[0]["spaceId"] != float64(1) || items[0]["spaceName"] != "shared" || items[0]["path"] != "test.txt" || items[0]["isDir"] != false {
		t.Fatalf("opened files: %v", items)
	}
	for _, field := range []string{"modTime", "eventTime"} {
		raw, _ := items[0][field].(string)
		if _, err := time.Parse(time.RFC3339Nano, raw); err != nil {
			t.Fatal(field, raw, err)
		}
	}
	if len(recent(2, "opened")) != 0 || len(recent(1, "added")) != 0 {
		t.Fatal("unexpected personal history or baseline arrivals")
	}
	access.allowedBySpace[1] = false
	if len(recent(1, "opened")) != 0 {
		t.Fatal("revoked space in history")
	}
	request(1, "POST", "/opened", opened, 403)
}
