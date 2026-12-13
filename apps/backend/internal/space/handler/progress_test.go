package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"taeu.kr/cohesion/internal/auth"
	"taeu.kr/cohesion/internal/libraryindex"
)

func TestFileProgressRoutes(t *testing.T) {
	h, root, access := personalLibraryFixture(t)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	call := func(user int64, method, url, header string, body any, want int) []byte {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "/api/library/progress"+url, bytes.NewReader(data))
		if user > 0 {
			name := "reader"
			if user == 2 {
				name = "other"
			}
			req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: user, Username: name}))
		}
		if header != "" {
			req.Header.Set("X-Cohesion-Account", header)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s %s: expected %d, got %d: %s", method, url, data, want, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	file := "Video.MKV"
	full := filepath.Join(root, file)
	if err := os.WriteFile(full, []byte("dummy video"), 0600); err != nil {
		t.Fatal(err)
	}
	// Keep the same instant using a non-UTC wire spelling.
	info, err := os.Stat(full)
	if err != nil {
		t.Fatal(err)
	}
	key := libraryindex.ProgressFile{SpaceID: 1, Path: file, Size: info.Size(), ModTime: info.ModTime().In(time.FixedZone("NPT", 5*3600+45*60)).Format(time.RFC3339Nano)}
	viewer := func(key libraryindex.ProgressFile) string {
		t.Helper()
		var data struct {
			Revision string `json:"revision"`
		}
		result := call(1, "POST", "/query", "1", map[string]any{"files": []libraryindex.ProgressFile{key}, "viewer": true}, 200)
		if err := json.Unmarshal(result, &data); err != nil {
			t.Fatal(err)
		}
		return data.Revision
	}
	rec := struct {
		libraryindex.FileProgress
		Revision string `json:"revision"`
	}{
		FileProgress: libraryindex.FileProgress{ProgressFile: key, Kind: "video", Position: 123.5, Total: 500},
		Revision:     viewer(key),
	}
	if rec.Revision == "" {
		t.Fatal("missing viewer revision")
	}
	query := func(user int64, keys ...libraryindex.ProgressFile) []libraryindex.FileProgress {
		t.Helper()
		result := call(user, "POST", "/query", "", map[string]any{"files": keys}, 200)
		var out struct {
			Items []libraryindex.FileProgress `json:"items"`
		}
		if err := json.Unmarshal(result, &out); err != nil || out.Items == nil {
			t.Fatalf("invalid result %s (%v)", result, err)
		}
		return out.Items
	}
	call(0, "PUT", "", "", rec, 401)
	call(1, "GET", "", "", rec, 405)
	call(1, "PUT", "", "2", rec, 403)
	call(1, "PUT", "", "1", rec, 204)
	hidden, missing := key, key
	hidden.SpaceID = 2
	missing.Path = "missing.mkv"
	got := query(1, hidden, key, missing)
	if len(got) != 1 || got[0].ProgressFile != key || got[0].Position != 123.5 || got[0].Kind != "video" || got[0].Total != 500 {
		t.Fatalf("mixed batch: %+v", got)
	}
	if got := query(2, key); len(got) != 0 {
		t.Fatalf("account leak: %+v", got)
	}
	access.allowedBySpace[1] = false
	if len(query(1, key)) != 0 {
		t.Fatal("revoked record visible")
	}
	call(1, "PUT", "", "", rec, 403)
	access.allowedBySpace[1] = true
	alias := key
	alias.Path = "video.mkv"
	if _, err := os.Stat(filepath.Join(root, alias.Path)); err == nil {
		if got := query(1, alias); len(got) != 1 || got[0].Path != alias.Path {
			t.Fatalf("case-insensitive alias: %+v", got)
		}
	}
	clear := rec
	clear.Position = 0
	call(2, "PUT", "", "", clear, 204)
	if len(query(1, key)) != 1 {
		t.Fatal("another account cleared progress")
	}
	ended := rec
	ended.Position = ended.Total
	call(1, "PUT", "", "", ended, 204)
	if len(query(1, key)) != 0 {
		t.Fatal("completed video still resumable")
	}
	call(1, "PUT", "", "", rec, 204)
	invalid := rec
	invalid.Position = 501
	call(1, "PUT", "", "", invalid, 400)
	invalid = rec
	invalid.Path = "../other.mkv"
	call(1, "PUT", "", "", invalid, 403)
	invalid = rec
	invalid.SpaceID = 2
	call(1, "PUT", "", "", invalid, 403)
	invalid = rec
	invalid.Size++
	call(1, "PUT", "", "", invalid, 409)
	if revision := viewer(invalid.ProgressFile); revision != "" {
		t.Fatal("stale metadata got revision")
	}
	call(1, "POST", "/query", "", map[string]any{"files": make([]libraryindex.ProgressFile, 101)}, 400)

	// Rename the old source out of the way so its inode cannot be recycled.
	// A replacement with the same byte count and mtime must start afresh.
	if err = os.Rename(full, full+".old"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(full, []byte("other video"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Chtimes(full, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if len(query(1, key)) != 0 {
		t.Fatal("replacement inherited previous file progress")
	}
	newInfo, err := os.Stat(full)
	if err != nil {
		t.Fatal(err)
	}
	rec.ModTime = newInfo.ModTime().Format(time.RFC3339Nano)
	call(1, "PUT", "", "", rec, 409) // delayed old viewer
	newRevision := viewer(rec.ProgressFile)
	if newRevision == "" || newRevision == rec.Revision {
		t.Fatal("replacement must have new revision")
	}
	rec.Revision = newRevision
	call(1, "PUT", "", "", rec, 204)
	clear = rec
	clear.Position = 0
	call(1, "PUT", "", "", clear, 204)
	if len(query(1, rec.ProgressFile)) != 0 {
		t.Fatal("cleared record still visible")
	}
}

func TestViewerProgressDiagnostics(t *testing.T) {
	h, root, _ := personalLibraryFixture(t)
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	var logs bytes.Buffer
	previous := log.Logger
	log.Logger = zerolog.New(&logs)
	defer func() { log.Logger = previous }()
	file := libraryindex.ProgressFile{SpaceID: 1, Path: "private-video.mp4", Size: 3}
	if err := os.WriteFile(filepath.Join(root, file.Path), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(viewer bool, reason string) {
		t.Helper()
		logs.Reset()
		body, err := json.Marshal(map[string]any{"files": []libraryindex.ProgressFile{file}, "viewer": viewer})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/library/progress/query", bytes.NewReader(body))
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: 1, Username: "reader"}))
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		if out.Code != 200 || !bytes.Equal(bytes.TrimSpace(out.Body.Bytes()), []byte(`{"items":[]}`)) {
			t.Fatalf("unexpected response: %d %s", out.Code, out.Body)
		}
		if reason == "" && logs.Len() == 0 {
			return
		}
		var event struct{ Reason string }
		if json.Unmarshal(logs.Bytes(), &event) != nil || event.Reason != reason || bytes.Contains(logs.Bytes(), []byte(file.Path)) {
			t.Fatalf("expected %q without a path, got %s", reason, logs.String())
		}
	}
	check(false, "")
	check(true, "metadata_mismatch")
	file.Path = "missing.mp4"
	check(true, "source_unavailable")
	file.SpaceID = 2
	check(true, "space_or_path_unavailable")
	file.SpaceID = 1
	if err := os.Rename(root, filepath.Join(t.TempDir(), "offline")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	check(true, "root_unavailable")
}

func TestDocumentProgressAcrossRename(t *testing.T) {
	h, root, _ := personalLibraryFixture(t)
	ctx := t.Context()
	if err := os.Mkdir(filepath.Join(root, "Book"), 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, "Book", "p.pdf")
	if err := os.WriteFile(name, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := libraryindex.InspectProgressSource(root, "Book/p.pdf")
	if err != nil {
		t.Fatal(err)
	}
	p := libraryindex.FileProgress{ProgressFile: libraryindex.ProgressFile{SpaceID: 1, Path: "Book/p.pdf", Size: info.Size(), ModTime: info.ModTime().Format(time.RFC3339Nano)}, Kind: "page", Position: 2, Total: 2}
	if err := h.libraryIndex.SaveProgress(ctx, 1, p, info); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "Book"), filepath.Join(root, "Read")); err != nil {
		t.Fatal(err)
	}
	if err := h.libraryIndex.MoveLibraryPaths(ctx, 1, "Book", 1, "Read", "Read"); err != nil {
		t.Fatal(err)
	}
	moved := p.ProgressFile
	moved.Path = "Read/p.pdf"
	got, err := h.libraryIndex.ProgressFor(ctx, 1, []libraryindex.ProgressFile{p.ProgressFile, moved})
	if err != nil || len(got) != 1 || got[0].Path != moved.Path || got[0].Position != 2 || !got[0].MatchesSource(root, info) {
		t.Fatalf("renamed last page: %+v %v", got, err)
	}
	if err := h.libraryIndex.RemoveLibraryPaths(ctx, 1, "Read"); err != nil {
		t.Fatal(err)
	}
	if got, err := h.libraryIndex.ProgressFor(ctx, 1, []libraryindex.ProgressFile{moved}); err != nil || len(got) != 0 {
		t.Fatalf("deleted subtree still present: %+v %v", got, err)
	}
}
