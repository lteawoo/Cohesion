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
