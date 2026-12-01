package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/auth"
	store "taeu.kr/cohesion/internal/space/store"
)

func (f *sessionFixture) manager(method, query, body string, owner int64, want int) []byte {
	f.t.Helper()
	req := httptest.NewRequest(method, "/api/spaces/1/files/file-requests?folder=inbox"+query, strings.NewReader(body))
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: owner}))
	rec := httptest.NewRecorder()
	e := f.h.handleFileRequests(rec, req, 1)
	code := rec.Code
	if e != nil {
		code = e.Code
	}
	if code != want {
		f.t.Fatalf("manager %s returned %d, want %d: %v", method, code, want, e)
	}
	return rec.Body.Bytes()
}

func (f *sessionFixture) drop(method, token, key, body string, offset, want int) []byte {
	f.t.Helper()
	r := httptest.NewRequest(method, "/api/file-drop", strings.NewReader(body))
	r.Header.Set("X-File-Request", token)
	r.Header.Set("X-Submission-Key", key)
	if offset >= 0 {
		r.Header.Set("Upload-Offset", strconv.Itoa(offset))
	}
	rec := httptest.NewRecorder()
	e := f.h.handleFileDrop(rec, r)
	code := rec.Code
	if e != nil {
		code = e.Code
	}
	if code != want {
		f.t.Fatalf("drop %s returned %d, want %d: %v", method, code, want, e)
	}
	return rec.Body.Bytes()
}

func (f *sessionFixture) allowDrops() {
	f.h.SetFileRequestAccess(func(_ context.Context, owner, spaceID int64) (bool, error) { return owner == 1 && spaceID == 1, nil })
}

func newRequestFixture(t *testing.T) (*sessionFixture, store.FileRequest) {
	t.Helper()
	f := newSessionFixture(t)
	if _, err := f.db.Exec("INSERT INTO users(id,username,password_hash,nickname) VALUES(1,'tester','unused','tester')"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("INSERT INTO space(id,space_name,space_path) VALUES(1,'test',?)", f.files); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(f.files, "inbox"), 0700); err != nil {
		t.Fatal(err)
	}
	f.allowDrops()
	var link store.FileRequest
	if err := json.Unmarshal(f.manager("POST", "", `{"days":1,"byteLimit":6}`, 1, 201), &link); err != nil {
		t.Fatal(err)
	}
	return f, link
}

func TestFileRequestIsolationRestartAndLimits(t *testing.T) {
	f, link := newRequestFixture(t)
	first, second := strings.Repeat("A", 32), strings.Repeat("B", 32)
	f.manager("GET", "", "", 0, 401)
	if string(f.manager("GET", "", "", 2, 200)) != "[]\n" {
		t.Fatal("another owner saw request")
	}
	info := map[string]any{}
	if err := json.Unmarshal(f.drop("GET", link.Token, "", "", -1, 200), &info); err != nil || len(info) != 2 || info["title"] != "inbox" {
		t.Fatal("public metadata", info, err)
	}
	f.drop("GET", "", "", "", -1, 404)
	body := `{"filename":"photo.jpg","size":3}`
	for _, key := range []string{first, second} {
		f.drop("POST", link.Token, key, body, -1, 200)
	}
	f.drop("POST", link.Token, strings.Repeat("C", 32), body, -1, 409)
	f.drop("PATCH", link.Token, first, "a", 0, 200)
	f.reopen()
	f.allowDrops()
	if !strings.Contains(string(f.drop("GET", link.Token, first, "", -1, 200)), `"offset":1`) {
		t.Fatal("offset lost")
	}
	if !strings.Contains(string(f.drop("GET", link.Token, second, "", -1, 200)), `"offset":0`) {
		t.Fatal("submissions mixed")
	}
	f.drop("PATCH", link.Token, first, "bc", 1, 200)
	f.drop("PATCH", link.Token, second, "xyz", 0, 200)
	for _, key := range []string{first, second} {
		for range 2 {
			res := string(f.drop("PUT", link.Token, key, "", -1, 200))
			if strings.Contains(res, "photo") || !strings.Contains(res, "uploaded") {
				t.Fatal(res)
			}
		}
	}
	for name, want := range map[string]string{"photo.jpg": "abc", "photo (1).jpg": "xyz"} {
		data, err := os.ReadFile(filepath.Join(f.files, "inbox", name))
		if err != nil || string(data) != want {
			t.Fatal(name, err, string(data))
		}
	}
	f.drop("POST", link.Token, strings.Repeat("C", 32), body, -1, 409)
	var list []store.FileRequest
	if err := json.Unmarshal(f.manager("GET", "", "", 1, 200), &list); err != nil || len(list) != 1 || list[0].Received != 6 {
		t.Fatal(list, err)
	}
	f.assertClean()
}

func TestFileRequestClosureAndExpiry(t *testing.T) {
	for _, end := range []string{"close", "expire", "revoke"} {
		t.Run(end, func(t *testing.T) {
			f, link := newRequestFixture(t)
			key := strings.Repeat("Z", 32)
			f.drop("POST", link.Token, key, `{"filename":"report","size":1}`, -1, 200)
			f.drop("PATCH", link.Token, key, "x", 0, 200)
			switch end {
			case "expire":
				if _, err := f.db.Exec("UPDATE file_requests SET expires=0"); err != nil {
					t.Fatal(err)
				}
			case "close":
				query := "&id=" + strconv.FormatInt(link.ID, 10)
				f.manager("DELETE", query, "", 2, 404)
				f.manager("DELETE", query, "", 1, 204)
			case "revoke":
				f.h.SetFileRequestAccess(func(context.Context, int64, int64) (bool, error) { return false, nil })
			}
			f.drop("PUT", link.Token, key, "", -1, 404)
			if _, err := os.Stat(filepath.Join(f.files, "inbox", "report")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if end != "revoke" {
				if err := f.h.transferRuntime.expireUploadSessions(t.Context()); err != nil {
					t.Fatal(err)
				}
				f.assertClean()
				var remaining int
				if err := f.db.QueryRow("SELECT COUNT(*) FROM file_requests WHERE id=?", link.ID).Scan(&remaining); err != nil || remaining != 0 {
					t.Fatalf("inactive request remains after its uploads were settled: %d, %v", remaining, err)
				}
			}
		})
	}
}

func TestConcurrentFileRequestSubmissions(t *testing.T) {
	f, link := newRequestFixture(t)
	keys := []string{strings.Repeat("D", 32), strings.Repeat("E", 32)}
	for i, key := range keys {
		f.drop("POST", link.Token, key, `{"filename":"entry","size":2}`, -1, 200)
		f.drop("POST", link.Token, key, `{"filename":"changed","size":2}`, -1, 409)
		f.drop("PATCH", link.Token, key, []string{"aa", "bb"}[i], 0, 200)
	}
	gate := make(chan struct{})
	results := make(chan int, 2)
	for _, key := range keys {
		go func() {
			<-gate
			req := httptest.NewRequest("PUT", "/api/file-drop", nil)
			req.Header.Set("X-File-Request", link.Token)
			req.Header.Set("X-Submission-Key", key)
			w := httptest.NewRecorder()
			if e := f.h.handleFileDrop(w, req); e != nil {
				results <- e.Code
			} else {
				results <- w.Code
			}
		}()
	}
	close(gate)
	for range keys {
		if code := <-results; code != 200 {
			t.Errorf("publish returned %d", code)
		}
	}
	seen := map[string]bool{}
	for _, name := range []string{"entry", "entry (1)"} {
		b, err := os.ReadFile(filepath.Join(f.files, "inbox", name))
		if err != nil {
			t.Fatal(err)
		}
		seen[string(b)] = true
	}
	if !seen["aa"] || !seen["bb"] {
		t.Fatal("concurrent submission lost", seen)
	}
	f.assertClean()
}

func TestFileRequestFolderMoveAndReplacement(t *testing.T) {
	for _, replacement := range []bool{false, true} {
		t.Run("replacement="+strconv.FormatBool(replacement), func(t *testing.T) {
			f, link := newRequestFixture(t)
			key := strings.Repeat("R", 32)
			f.drop("POST", link.Token, key, `{"filename":"report","size":1}`, -1, 200)
			f.drop("PATCH", link.Token, key, "x", 0, 200)
			dest := filepath.Join(f.files, "inbox")
			if err := os.Rename(dest, filepath.Join(f.files, "moved")); err != nil {
				t.Fatal(err)
			}
			if replacement {
				if err := os.Mkdir(dest, 0700); err != nil {
					t.Fatal(err)
				}
			}
			f.reopen()
			f.allowDrops()
			rootList := f.manager("GET", "&scope=space", "", 1, 200)
			if !strings.Contains(string(rootList), link.Token) || !strings.Contains(string(rootList), `"folder":"inbox"`) {
				t.Fatal("owner cannot find the request at the space root")
			}
			if string(f.manager("GET", "&scope=space", "", 2, 200)) != "[]\n" {
				t.Fatal("list mixed owners")
			}
			f.drop("GET", link.Token, "", "", -1, 404)
			f.drop("PUT", link.Token, key, "", -1, 404)
			f.manager("DELETE", "&id="+strconv.FormatInt(link.ID, 10), "", 1, 204)
			if err := f.h.transferRuntime.expireUploadSessions(t.Context()); err != nil {
				t.Fatal(err)
			}
			f.assertClean()
			for _, dir := range []string{"inbox", "moved"} {
				if _, err := os.Stat(filepath.Join(f.files, dir, "report")); !os.IsNotExist(err) {
					t.Fatalf("unexpected submission in %s: %v", dir, err)
				}
			}
		})
	}
}

func TestLegacyFileRequestRetainsFolderAfterUpgrade(t *testing.T) {
	f, link := newRequestFixture(t)
	if _, err := f.db.Exec("ALTER TABLE file_requests DROP COLUMN folder_id"); err != nil {
		t.Fatal(err)
	}
	f.reopen()
	f.allowDrops()
	key := strings.Repeat("X", 32)
	f.drop("GET", link.Token, "", "", -1, 200)
	f.drop("POST", link.Token, key, `{"filename":"before-upgrade","size":1}`, -1, 200)
	f.drop("PATCH", link.Token, key, "v", 0, 200)
	f.drop("PUT", link.Token, key, "", -1, 200)
	got, err := os.ReadFile(filepath.Join(f.files, "inbox", "before-upgrade"))
	if err != nil || string(got) != "v" {
		t.Fatal("legacy submission", string(got), err)
	}
}

func TestFileRequestRetirementWaitsForPendingUpload(t *testing.T) {
	f, link := newRequestFixture(t)
	key := strings.Repeat("S", 32)
	f.drop("POST", link.Token, key, `{"filename":"pending","size":1}`, -1, 200)
	f.manager("DELETE", "&id="+strconv.FormatInt(link.ID, 10), "", 1, 204)
	if err := f.h.transferRuntime.store.DeleteInactiveFileRequests(t.Context(), time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	var pending int
	if err := f.db.QueryRow("SELECT count(*) FROM file_requests WHERE id=?", link.ID).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("removed request with unsettled reservation: %d %v", pending, err)
	}
	if err := f.h.transferRuntime.expireUploadSessions(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.assertClean()
}

func TestLegacyRequestRecoversAfterSpaceReconnects(t *testing.T) {
	f, link := newRequestFixture(t)
	if _, err := f.db.Exec("ALTER TABLE file_requests DROP COLUMN folder_id"); err != nil {
		t.Fatal(err)
	}
	offline := filepath.Join(t.TempDir(), "disconnected")
	if err := os.Rename(f.files, offline); err != nil {
		t.Fatal(err)
	}
	f.reopen()
	f.allowDrops()
	f.drop("GET", link.Token, "", "", -1, 404)
	if list := string(f.manager("GET", "&scope=space", "", 1, 200)); !strings.Contains(list, `"unverifiedFolder":true`) {
		t.Fatal("owner has no indication that the disconnected legacy request needs attention")
	}
	if err := os.Rename(offline, f.files); err != nil {
		t.Fatal(err)
	}
	f.drop("GET", link.Token, "", "", -1, 200)
	if list := string(f.manager("GET", "&scope=space", "", 1, 200)); strings.Contains(list, "unverifiedFolder") {
		t.Fatal("reconnected folder was not bound")
	}
}

func TestRequestThroughMovedParent(t *testing.T) {
	f, _ := newRequestFixture(t)
	parent := filepath.Join(f.files, "team")
	nested := filepath.Join(parent, "files")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	ref := filepath.Join(f.files, "alias")
	if err := os.Symlink("team", ref); err != nil {
		t.Skipf("directory symlink unavailable: %v", err)
	}
	r := httptest.NewRequest("POST", "/api/spaces/1/files/file-requests?folder=alias/files", strings.NewReader(`{"days":1,"byteLimit":10}`))
	r = r.WithContext(auth.WithClaims(r.Context(), &auth.Claims{UserID: 1}))
	w := httptest.NewRecorder()
	if e := f.h.handleFileRequests(w, r, 1); e != nil {
		t.Fatal(e)
	}
	var link store.FileRequest
	if err := json.Unmarshal(w.Body.Bytes(), &link); err != nil {
		t.Fatal(err)
	}
	f.drop("GET", link.Token, "", "", -1, 200)
	if err := os.Rename(parent, filepath.Join(f.files, "moved-team")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	f.drop("GET", link.Token, "", "", -1, 404)
}

func TestRequestResumesWhenOriginalVolumeReturns(t *testing.T) {
	f, link := newRequestFixture(t)
	key := strings.Repeat("V", 32)
	f.drop("POST", link.Token, key, `{"filename":"receipt","size":2}`, -1, 200)
	f.drop("PATCH", link.Token, key, "a", 0, 200)

	offline := filepath.Join(t.TempDir(), "original-volume")
	if err := os.Rename(f.files, offline); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.files, 0700); err != nil {
		t.Fatal(err)
	}
	f.drop("GET", link.Token, "", "", -1, 404)

	// A folder with the same name on another volume must not receive the file.
	replacement := filepath.Join(f.files, "inbox")
	if err := os.Mkdir(replacement, 0700); err != nil {
		t.Fatal(err)
	}
	f.drop("PATCH", link.Token, key, "b", 1, 404)
	if err := f.h.transferRuntime.expireUploadSessions(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(replacement); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f.files); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(offline, f.files); err != nil {
		t.Fatal(err)
	}
	f.reopen()
	f.allowDrops()
	f.drop("GET", link.Token, "", "", -1, 200)
	f.drop("PATCH", link.Token, key, "b", 1, 200)
	f.drop("PUT", link.Token, key, "", -1, 200)
	got, err := os.ReadFile(filepath.Join(f.files, "inbox", "receipt"))
	if err != nil || string(got) != "ab" {
		t.Fatal("reconnected submission", string(got), err)
	}
	f.assertClean()
}
