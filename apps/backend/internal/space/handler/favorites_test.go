package handler

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/space"
	spacestore "taeu.kr/cohesion/internal/space/store"
)

func personalLibraryFixture(t *testing.T) (*Handler, string, *fakeSearchSpaceAccessService) {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil {
		t.Fatal(err)
	}
	if err = database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	dir, protected := t.TempDir(), t.TempDir()
	if _, err = db.Exec("INSERT INTO space(space_name,space_path) VALUES('Library',?),('Internal',?)", dir, protected); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO users(username,password_hash,nickname) VALUES ('reader','x','Reader'),('other','x','Other')"); err != nil {
		t.Fatal(err)
	}
	spaces := space.NewService(spacestore.NewStore(db))
	spaces.SetInternalStorageRoots(protected)
	access := &fakeSearchSpaceAccessService{allowedBySpace: map[int64]bool{1: true, 2: true}}
	h := NewHandler(spaces, nil, access)
	index, err := libraryindex.New(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.SetLibraryIndex(index)
	return h, dir, access
}

func TestFavoritesRoutes(t *testing.T) {
	h, dir, access := personalLibraryFixture(t)
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "sub", "notes.txt")
	if err := os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	call := func(user int64, method, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/api/library/favorites", strings.NewReader(body))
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
			t.Fatalf("%s %s: expected %d; got %d %s", method, body, status, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	list := func(user int64) []fileSearchResult {
		t.Helper()
		var result struct {
			Items []fileSearchResult `json:"items"`
		}
		if err := json.Unmarshal(call(user, "GET", "", 200), &result); err != nil || result.Items == nil {
			t.Fatalf("invalid list %+v %v", result, err)
		}
		return result.Items
	}
	const root = `{"spaceId":1,"path":""}`
	const folder = `{"spaceId":1,"path":"sub"}`
	const note = `{"spaceId":1,"path":"sub/notes.txt"}`
	call(0, "GET", "", 401)
	call(1, "PUT", `{"spaceId":1}`, 400)
	call(1, "PUT", `{"spaceId":1,"path":"sub","userId":2}`, 400)
	call(1, "PUT", `{"spaceId":2,"path":""}`, 403)
	call(1, "PUT", `{"spaceId":1,"path":"../private"}`, 403)
	call(1, "PUT", `{"spaceId":1,"path":".trash"}`, 403)
	call(1, "PUT", `{"spaceId":1,"path":"missing"}`, 404)
	call(1, "PUT", root, 204)
	call(1, "PUT", folder, 204)
	call(1, "PUT", note, 204)
	call(1, "PUT", folder, 204)
	items := list(1)
	if len(items) != 3 || items[0].Path != "sub/notes.txt" || items[0].ParentPath != "sub" || items[0].Size != 5 || items[0].IsDir || items[1].Path != "sub" || !items[1].IsDir || items[2].Path != "" || items[2].Name != "Library" || !items[2].IsDir {
		t.Fatalf("wrong items: %+v", items)
	}
	if len(list(2)) != 0 {
		t.Fatal("other user saw favorites")
	}
	call(2, "DELETE", note, 204)
	if len(list(1)) != 3 {
		t.Fatal("other user removed pin")
	}
	access.allowedBySpace[1] = false
	if len(list(1)) != 0 {
		t.Fatal("revoked pins were visible")
	}
	call(1, "PUT", note, 403)
	access.allowedBySpace[1] = true

	// An unavailable mount must not erase the underlying volume's pins.
	offline := dir + "-offline"
	if err = os.Rename(dir, offline); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if len(list(1)) != 0 {
		t.Fatal("replacement root exposed pins")
	}
	if err = os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(offline, dir); err != nil {
		t.Fatal(err)
	}
	if len(list(1)) != 3 {
		t.Fatal("reconnecting volume lost pins")
	}

	if err = os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if len(list(1)) != 2 {
		t.Fatal("deleted file visible")
	}
	if err = os.WriteFile(file, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if len(list(1)) != 2 {
		t.Fatal("removed pin reappeared after path reuse")
	}
	call(1, "DELETE", folder, 204)
	call(1, "DELETE", folder, 204)
	if got := list(1); len(got) != 1 || got[0].Path != "" {
		t.Fatalf("unexpected remaining pins: %+v", got)
	}
}
