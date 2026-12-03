package handler

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/jpeg"
	"image/png"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/database"
	"taeu.kr/cohesion/internal/space"
)

func previewTestRoute(t *testing.T, root string) (*space.Service, *http.ServeMux) {
	t.Helper()
	service := space.NewService(&fakeTransferSpaceStore{spacesByID: map[int64]*space.Space{
		1: {ID: 1, SpacePath: root},
	}})
	mux := http.NewServeMux()
	NewHandler(service, nil, &allowAllSpaceAccessService{}).RegisterRoutes(mux)
	return service, mux
}

func requestPreview(mux *http.ServeMux, method string, name string) *httptest.ResponseRecorder {
	return requestPreviewRange(mux, method, name, "")
}

func requestPreviewRange(mux *http.ServeMux, method, name, byteRange string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/spaces/1/preview?path="+url.QueryEscape(name), nil)
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestFilePreviewTypesAndHeaders(t *testing.T) {
	root := t.TempDir()
	_, mux := previewTestRoute(t, root)
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name      string
		data      []byte
		kind      string
		mediaType string
	}{
		{"그림 100%.png", pngData.Bytes(), "image", "image/png"},
		{"scan.data", []byte("%PDF-1.4\n%%EOF\n"), "pdf", "application/pdf"},
		{"notes", []byte("안녕하세요\nContents\t42\n"), "text", previewTextMIME},
		{"blank.txt", nil, "text", previewTextMIME},
		{"fake.png", []byte{0, 0xff, 0}, "", ""},
		{"binary-tail.txt", append(bytes.Repeat([]byte("a"), 512), 0), "", ""},
		{"non-UTF-8.txt", []byte("note \xff"), "", ""},
		{"web.html", []byte("plain bytes"), "", ""},
		{"image.svg", []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>"), "", ""},
		{"image.txt", []byte("\xef\xbb\xbf <svg xmlns=\"http://www.w3.org/2000/svg\"></svg>"), "", ""},
		{"markup.txt", []byte("\xef\xbb\xbf <!doctype html><p>entry</p>"), "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(root, tc.name), tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			resp := requestPreview(mux, http.MethodGet, tc.name)
			if resp.Header().Get("Cache-Control") != "private, no-store" || resp.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("missing preview safety headers: %v", resp.Header())
			}
			if tc.kind == "" {
				if resp.Code != http.StatusUnsupportedMediaType || resp.Header().Get("X-Cohesion-Preview-Kind") != "" {
					t.Fatalf("unsupported preview: status %d, headers %v", resp.Code, resp.Header())
				}
				return
			}
			if resp.Code != http.StatusOK || resp.Header().Get("X-Cohesion-Preview-Kind") != tc.kind ||
				resp.Header().Get("Content-Type") != tc.mediaType || !bytes.Equal(resp.Body.Bytes(), tc.data) {
				t.Fatalf("preview: status %d, headers %v, body length %d", resp.Code, resp.Header(), resp.Body.Len())
			}
			disposition, params, err := mime.ParseMediaType(resp.Header().Get("Content-Disposition"))
			if err != nil || disposition != "attachment" || params["filename"] != tc.name {
				t.Fatalf("unexpected disposition: %s", resp.Header().Get("Content-Disposition"))
			}
			head := requestPreview(mux, http.MethodHead, tc.name)
			if head.Code != resp.Code || head.Body.Len() != 0 || head.Header().Get("X-Cohesion-Preview-Kind") != tc.kind ||
				head.Header().Get("Content-Length") != resp.Header().Get("Content-Length") {
				t.Fatalf("head: status %d, headers %v, body length %d", head.Code, head.Header(), head.Body.Len())
			}
		})
	}
}

func TestFilePreviewLimitsAndDownload(t *testing.T) {
	root := t.TempDir()
	_, mux := previewTestRoute(t, root)
	atTextLimit := bytes.Repeat([]byte("a"), previewTextPageSize)
	if err := os.WriteFile(filepath.Join(root, "limit.txt"), atTextLimit, 0600); err != nil {
		t.Fatal(err)
	}
	if rec := requestPreview(mux, http.MethodGet, "limit.txt"); rec.Code != http.StatusOK || rec.Body.Len() != previewTextPageSize {
		t.Fatalf("text at limit: status %d, size %d", rec.Code, rec.Body.Len())
	}

	data := append(atTextLimit[:previewTextPageSize-1:previewTextPageSize-1], []byte("한글")...)
	if err := os.WriteFile(filepath.Join(root, "large.txt"), data, 0600); err != nil {
		t.Fatal(err)
	}
	first := requestPreview(mux, http.MethodGet, "large.txt")
	if first.Code != 200 || first.Body.Len() != previewTextPageSize-1 {
		t.Fatalf("first page: %d, %d bytes", first.Code, first.Body.Len())
	}
	target := "/api/spaces/1/preview?path=large.txt&offset=" + first.Header().Get("X-Cohesion-Next-Offset") + "&revision=" + first.Header().Get("X-Cohesion-Revision")
	second := httptest.NewRecorder()
	mux.ServeHTTP(second, httptest.NewRequest("GET", target, nil))
	if second.Code != 200 || second.Body.String() != "한글" || second.Header().Get("X-Cohesion-Next-Offset") != "" {
		t.Fatal("invalid last page", second.Code)
	}
	if err := os.WriteFile(filepath.Join(root, "large.txt"), []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	stale := httptest.NewRecorder()
	mux.ServeHTTP(stale, httptest.NewRequest("GET", target, nil))
	if stale.Code == 200 {
		t.Fatal("served stale continuation")
	}
	pdf := filepath.Join(root, "large.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(pdf, previewOriginalImageLimit+1); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"preview?format=pdf&", "files/download?"} {
		req := httptest.NewRequest("GET", "/api/spaces/1/"+endpoint+"path=large.pdf", nil)
		req.Header.Set("Range", "bytes=0-3")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 206 || rec.Body.String() != "%PDF" {
			t.Fatalf("%s: status %d", endpoint, rec.Code)
		}
	}

}

func TestScreenAndThumbnailDimensions(t *testing.T) {
	root := t.TempDir()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "catalog.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err = database.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO space(space_name,space_path) VALUES('test',?)", root); err != nil {
		t.Fatal(err)
	}
	index, err := libraryindex.New(db, RenderThumbnail)
	if err != nil {
		t.Fatal(err)
	}
	service := space.NewService(&fakeTransferSpaceStore{spacesByID: map[int64]*space.Space{1: {ID: 1, SpacePath: root}}})
	handler := NewHandler(service, nil, &allowAllSpaceAccessService{})
	handler.SetLibraryIndex(index)
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	file, err := os.Create(filepath.Join(root, "wide.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewNRGBA(image.Rect(0, 0, 2048, 64))); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	get := func(view string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/spaces/1/preview?path=wide.png&image="+view, nil))
		return rec
	}
	if rec := get("thumb"); rec.Code != 202 {
		t.Fatalf("before discovery: %d", rec.Code)
	}
	var count int
	if err = db.QueryRow("SELECT COUNT(*) FROM library_thumbnails").Scan(&count); err != nil || count != 0 {
		t.Fatalf("GET enqueued work: count=%d, err=%v", count, err)
	}
	rec := get("screen")
	cfg, err := png.DecodeConfig(rec.Body)
	if err != nil || rec.Code != 200 || cfg.Width != 1920 {
		t.Fatalf("screen: %d %+v %v", rec.Code, cfg, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); index.Run(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(8 * time.Second)
	for {
		rec = get("thumb")
		if rec.Code != 202 || time.Now().After(deadline) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	cfg, err = jpeg.DecodeConfig(rec.Body)
	if err != nil || rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" || cfg.Width != 256 || cfg.Height != 8 {
		t.Fatalf("worker poster: %d %+v %v", rec.Code, cfg, err)
	}

}

func TestFilePreviewPathProtection(t *testing.T) {
	root := t.TempDir()
	private := filepath.Join(root, "private-transfer")
	service, mux := previewTestRoute(t, root)
	service.SetDownloadStorage(private)
	for _, path := range []string{spaceTrashDirectoryName + "/file.txt", uploadStagePrefix + "file.txt", "private-transfer/file.txt"} {
		absolute := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(absolute, []byte("private"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "", http.StatusBadRequest},
		{http.MethodGet, "../file.txt", http.StatusForbidden},
		{http.MethodGet, spaceTrashDirectoryName + "/file.txt", http.StatusForbidden},
		{http.MethodGet, uploadStagePrefix + "file.txt", http.StatusForbidden},
		{http.MethodGet, "private-transfer/file.txt", http.StatusForbidden},
		{http.MethodHead, "../file.wav", http.StatusForbidden},
		{http.MethodHead, "private-transfer/file.txt", http.StatusForbidden},
		{http.MethodGet, "missing.txt", http.StatusNotFound},
		{http.MethodPost, "missing.txt", http.StatusMethodNotAllowed},
	} {
		if rec := requestPreview(mux, tc.method, tc.path); rec.Code != tc.status {
			t.Errorf("%s %q: status %d, want %d", tc.method, tc.path, rec.Code, tc.status)
		}
	}

	ordinary := t.TempDir()
	if err := os.WriteFile(filepath.Join(ordinary, "file.txt"), []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"folder": ordinary, "link.txt": filepath.Join(ordinary, "file.txt")} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("symlink unavailable: %v", err)
			}
			t.Fatal(err)
		}
	}
	for _, path := range []string{"folder/file.txt", "link.txt"} {
		if rec := requestPreviewRange(mux, http.MethodGet, path, "bytes=0-1"); rec.Code != http.StatusForbidden {
			t.Errorf("symlink range %q: status %d, want %d", path, rec.Code, http.StatusForbidden)
		}
		if rec := requestPreview(mux, http.MethodHead, path); rec.Code != http.StatusForbidden {
			t.Errorf("symlink head %q: status %d, want %d", path, rec.Code, http.StatusForbidden)
		}
	}
}

func TestSubtitlePreview(t *testing.T) {
	root := t.TempDir()
	_, mux := previewTestRoute(t, root)
	content := []byte{0xbe, 0xc8, 0xb3, 0xe7}
	for _, name := range []string{"video.SMI", "other.bin"} {
		if err := os.WriteFile(filepath.Join(root, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "large.vtt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(root, "large.vtt"), (4<<20)+1); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		code int
	}{{"video.SMI", 200}, {"other.bin", 415}, {"large.vtt", 413}, {"../outside.smi", 403}, {"missing.srt", 404}} {
		req := httptest.NewRequest("GET", "/api/spaces/1/preview?format=subtitle&path="+url.QueryEscape(tc.path), nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.code {
			t.Errorf("%s: got %d, want %d", tc.path, rec.Code, tc.code)
		}
		if tc.code == 200 && (!bytes.Equal(rec.Body.Bytes(), content) || rec.Header().Get("Content-Type") != "application/octet-stream") {
			t.Error("invalid subtitle response")
		}
	}
}
