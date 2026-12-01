package handler

import (
	"bytes"
	"image"
	"image/png"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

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
	atTextLimit := bytes.Repeat([]byte("a"), previewTextLimit)
	if err := os.WriteFile(filepath.Join(root, "limit.txt"), atTextLimit, 0600); err != nil {
		t.Fatal(err)
	}
	if rec := requestPreview(mux, http.MethodGet, "limit.txt"); rec.Code != http.StatusOK || rec.Body.Len() != previewTextLimit {
		t.Fatalf("text at limit: status %d, size %d", rec.Code, rec.Body.Len())
	}

	for _, tc := range []struct {
		name   string
		prefix string
		limit  int64
	}{
		{"large.txt", "text", previewTextLimit},
		{"large.pdf", "%PDF-1.4\n", previewImagePDFLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(root, tc.name)
			if err := os.WriteFile(path, []byte(tc.prefix+strings.Repeat(" ", 512)), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(path, tc.limit+1); err != nil {
				t.Fatal(err)
			}
			rec := requestPreview(mux, http.MethodGet, tc.name)
			if rec.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("preview exceeding limit: status %d, body %q", rec.Code, rec.Body)
			}
			req := httptest.NewRequest(http.MethodGet, "/api/spaces/1/files/download?path="+tc.name, nil)
			req.Header.Set("Range", "bytes=0-3")
			download := httptest.NewRecorder()
			mux.ServeHTTP(download, req)
			if download.Code != http.StatusPartialContent || download.Body.String() != tc.prefix[:4] {
				t.Fatalf("download: status %d, body %q", download.Code, download.Body)
			}
		})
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
