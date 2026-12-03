package handler

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/space"
	spacestore "taeu.kr/cohesion/internal/space/store"
)

func TestProcessingRoutesRequireAdminAndExcludeProtectedStorage(t *testing.T) {
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	visible, hidden := t.TempDir(), t.TempDir()
	if _, err = db.Exec("INSERT INTO space(space_name,space_path) VALUES('visible',?),('private-storage',?)", visible, hidden); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO library_thumbnails(space_id,path,folder,version,state,failure_reason) VALUES
 (1,'a.png','','v','failed','unknown'),(1,'b.png','','v','failed','/sensitive/decoder/stderr'),
 (2,'hidden.mp4','','v','failed','toolMissing')`); err != nil {
		t.Fatal(err)
	}
	sp := space.NewService(spacestore.NewStore(db))
	sp.SetInternalStorageRoots(hidden)
	h := NewHandler(sp, nil, &allowAllSpaceAccessService{})
	index, err := libraryindex.New(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.SetLibraryIndex(index)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	request := func(method, url string, role account.Role) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, nil)
		if role != "" {
			req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Username: "tester", Role: role}))
		}
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		if out.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal(out.Header())
		}
		body := out.Body.String()
		for _, secret := range []string{visible, hidden, "private-storage", "hidden.mp4", "/sensitive/"} {
			if strings.Contains(body, secret) {
				t.Fatalf("leaked internal data %q", body)
			}
		}
		return out
	}
	const summary = "/api/library/processing"
	const details = summary + "/1/failures"
	for _, url := range []string{summary, details} {
		if out := request("GET", url, ""); out.Code != 401 {
			t.Fatal(out.Code)
		}
		if out := request("GET", url, "user"); out.Code != 403 {
			t.Fatal(out.Code)
		}
		if out := request("GET", url, "delegated-admin"); out.Code != 403 {
			t.Fatal(out.Code)
		}
		if out := request("POST", url, account.RoleAdmin); out.Code != 405 || out.Header().Get("Allow") != "GET" {
			t.Fatal(out.Code)
		}
	}
	out := request("GET", summary, account.RoleAdmin)
	var report struct {
		FFmpegAvailable bool `json:"ffmpegAvailable"`
		Spaces          []libraryindex.ProcessingSpace
	}
	if err = json.Unmarshal(out.Body.Bytes(), &report); err != nil || out.Code != 200 || len(report.Spaces) != 1 || report.Spaces[0].Failed != 2 || report.Spaces[0].Retryable != 2 || report.FFmpegAvailable != (ThumbnailToolSignature() != "") {
		t.Fatal(report, err, out.Code)
	}
	out = request("GET", details+"?limit=1", account.RoleAdmin)
	var first libraryindex.FailurePage
	if err = json.Unmarshal(out.Body.Bytes(), &first); err != nil || out.Code != 200 || len(first.Items) != 1 || first.Items[0].Path != "a.png" || first.NextCursor == "" {
		t.Fatal(first, out.Code, err)
	}
	out = request("GET", details+"?limit=1&cursor="+first.NextCursor, account.RoleAdmin)
	var last libraryindex.FailurePage
	if err = json.Unmarshal(out.Body.Bytes(), &last); err != nil || out.Code != 200 || len(last.Items) != 1 || last.Items[0].Reason != "unknown" || last.NextCursor != "" {
		t.Fatal(last, out.Code, err)
	}
	for _, q := range []string{"?cursor=!!", "?limit=0", "?limit=101", "?limit=oops"} {
		if out = request("GET", details+q, account.RoleAdmin); out.Code != 400 {
			t.Fatal(q, out.Code)
		}
	}
	if out = request("GET", summary+"/2/failures", account.RoleAdmin); out.Code != 403 {
		t.Fatal(out.Code)
	}
	if out = request("GET", summary+"/9/failures", account.RoleAdmin); out.Code != 404 {
		t.Fatal(out.Code)
	}
}
