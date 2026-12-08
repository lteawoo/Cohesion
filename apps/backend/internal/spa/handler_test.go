package spa

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPAFallbackAndCaching(t *testing.T) {
	const index = "<html>cohesion</html>"
	const immutable = "public, max-age=31536000, immutable"
	handler, err := NewSPAHandler(fstest.MapFS{
		"dist/web/index.html":             {Data: []byte(index)},
		"dist/web/assets/app-C_XVy27N.js": {Data: []byte("asset")},
		"dist/web/assets/plain.js":        {Data: []byte("plain")},
		"dist/web/pdfjs/wasm/test.wasm":   {Data: []byte("wasm")},
		"dist/web/api/hidden.txt":         {Data: []byte("must not serve")},
	}, "dist/web")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		method, path, wantBody, wantCache string
		wantStatus                        int
	}{
		{"GET", "/", index, "no-cache", 200},
		{"GET", "/index.html", index, "no-cache", 200},
		{"GET", "/settings/profile", index, "no-cache", 200},
		{"HEAD", "/settings/profile", "", "no-cache", 200},
		{"GET", "/settings/", index, "no-cache", 200},
		{"HEAD", "/assets/app-C_XVy27N.js", "", immutable, 200},
		{"GET", "/assets/app-C_XVy27N.js", "asset", immutable, 200},
		{"GET", "/assets/plain.js", "plain", "", 200},
		{"GET", "/pdfjs/wasm/test.wasm", "wasm", "", 200},
		{"GET", "/assets/missing-C_XVy27N.js", "404 page not found", "", 404},
		{"GET", "/assets/", "404 page not found", "", 404},
		{"GET", "/api/missing", `{"error":"Not found"}`, "", 404},
		{"POST", "/api/hidden.txt", `{"error":"Not found"}`, "", 404},
		{"POST", "/settings", "Method not allowed", "", 405},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus || strings.TrimSpace(rec.Body.String()) != tc.wantBody {
				t.Fatalf("got %d %q, want %d %q", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if cache := rec.Header().Get("Cache-Control"); cache != tc.wantCache {
				t.Fatalf("Cache-Control = %q, want %q", cache, tc.wantCache)
			}
			if tc.wantStatus == http.StatusMethodNotAllowed && rec.Header().Get("Allow") != "GET, HEAD" {
				t.Fatalf("missing Allow header: %v", rec.Header())
			}
		})
	}
}

func TestPrecompressedAsset(t *testing.T) {
	const asset = "/assets/app-C_XVy27N.js"
	handler, err := NewSPAHandler(fstest.MapFS{
		"dist/web" + asset:         {Data: []byte("original")},
		"dist/web" + asset + ".gz": {Data: []byte("packed")},
	}, "dist/web")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		accept, method, encoding, body, length string
		status                                 int
	}{
		{"gzip", "GET", "gzip", "packed", "6", 200},
		{"br, GZIP", "HEAD", "gzip", "", "6", 200},
		{"", "GET", "", "original", "8", 200},
		{"br, *;q=0.5", "GET", "gzip", "packed", "6", 200},
		{"gzip;q=0, *;q=1", "GET", "", "original", "8", 200},
		{"gzip;q=0.3, identity;q=1", "GET", "", "original", "8", 200},
		{"*;q=0", "GET", "", "", "", 406},
	} {
		t.Run(tc.method+" "+tc.accept, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, asset, nil)
			req.Header.Set("Accept-Encoding", tc.accept)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			h := rec.Header()
			if rec.Code != tc.status || h.Get("Vary") != "Accept-Encoding" || h.Get("Content-Encoding") != tc.encoding {
				t.Fatalf("status %d, headers %v", rec.Code, h)
			}
			if tc.status == 200 && (rec.Body.String() != tc.body || h.Get("Content-Length") != tc.length || !strings.Contains(h.Get("Content-Type"), "javascript") || !strings.Contains(h.Get("Cache-Control"), "immutable")) {
				t.Fatalf("body %q, headers %v", rec.Body.String(), h)
			}
		})
	}
}
