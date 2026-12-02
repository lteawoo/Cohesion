package spa

import (
	"errors"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"

	"taeu.kr/cohesion/internal/platform/web"
)

// Vite appends an eight-character content hash to generated asset names.
var hashedAsset = regexp.MustCompile(`-[A-Za-z0-9_-]{8}\.[^/]+$`)

func NewSPAHandler(assets fs.FS, embedDir string) (http.HandlerFunc, error) {
	distFS, err := fs.Sub(assets, embedDir)
	if err != nil {
		return nil, err
	}

	fileServer := http.FileServerFS(distFS)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			web.Handler(NotFound).ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		isAsset := name == "assets" || strings.HasPrefix(name, "assets/")
		if name != "" && name != "index.html" {
			info, err := fs.Stat(distFS, name)
			switch {
			case err == nil && !info.IsDir():
				if isAsset && hashedAsset.MatchString(path.Base(name)) {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			case err != nil && !errors.Is(err, fs.ErrNotExist):
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
		}
		if isAsset {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Cache-Control", "no-cache")
		indexRequest := *r
		indexURL := *r.URL
		indexURL.Path = "/"
		indexRequest.URL = &indexURL
		http.ServeFileFS(w, &indexRequest, distFS, "index.html")
	}, nil
}

func NotFound(_ http.ResponseWriter, _ *http.Request) *web.Error {
	return &web.Error{Code: http.StatusNotFound, Message: "Not found"}
}
