package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/tiff"
)

func TestComicReader(t *testing.T) {
	root := t.TempDir()
	_, mux := previewTestRoute(t, root)
	var raster, legacy bytes.Buffer
	if err := png.Encode(&raster, image.NewRGBA(image.Rect(0, 0, 4, 9))); err != nil {
		t.Fatal(err)
	}
	if err := tiff.Encode(&legacy, image.NewRGBA(image.Rect(0, 0, 7, 12)), nil); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range []struct {
		name string
		data []byte
	}{
		{"pages/10.tiff", legacy.Bytes()}, {"pages/2.png", raster.Bytes()}, {"pages/11.jpg", []byte("not a jpeg")}, {".covers/a.png", nil}, {"dir/__MACOSX/page.jpg", nil}, {"../private.png", nil}, {"duplicate.jpg", nil}, {"duplicate.jpg", nil}, {"page.svg", nil}} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "test.CBZ"), buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	request := func(method, query string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/spaces/1/preview?format=comic&"+query, nil)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	const book = "path=test.CBZ"
	manifest := request(http.MethodGet, book)
	var meta struct {
		PageCount int
		Revision  string
	}
	if err := json.Unmarshal(manifest.Body.Bytes(), &meta); err != nil || manifest.Code != 200 || meta.PageCount != 3 || meta.Revision == "" {
		t.Fatalf("manifest %d %s", manifest.Code, manifest.Body.String())
	}
	if head := request(http.MethodHead, book); head.Code != 200 || head.Body.Len() != 0 {
		t.Fatal("unexpected HEAD response")
	}
	page := request(http.MethodGet, book+"&page=1&revision="+meta.Revision)
	if page.Code != 200 || page.Header().Get("Content-Type") != "image/png" || !bytes.Equal(page.Body.Bytes(), raster.Bytes()) {
		t.Fatalf("first page %d", page.Code)
	}
	if page.Header().Get("X-Content-Type-Options") != "nosniff" || page.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("missing content protections")
	}
	second := request(http.MethodGet, book+"&page=2")
	cfg, err := jpeg.DecodeConfig(second.Body)
	if err != nil || cfg.Width != 7 || cfg.Height != 12 {
		t.Fatalf("TIFF page %d %v %v", second.Code, cfg, err)
	}
	for query, want := range map[string]int{book + "&page=3": 415, book + "&page=4": 404, book + "&page=-1": 400, book + "&page=1&revision=old": 409, "path=../test.CBZ": 403} {
		if got := request(http.MethodGet, query).Code; got != want {
			t.Errorf("%s returned %d want %d", query, got, want)
		}
	}
}
