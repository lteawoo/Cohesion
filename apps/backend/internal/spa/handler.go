package spa

import (
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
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
				if isAsset && servePrecompressed(w, r, distFS, name) {
					return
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

// servePrecompressed negotiates the representation while keeping the original asset URL.
func servePrecompressed(w http.ResponseWriter, r *http.Request, assets fs.FS, name string) bool {
	switch path.Ext(name) {
	case ".js", ".mjs", ".css":
	default:
		return false
	}
	compressed, err := fs.Stat(assets, name+".gz")
	if err != nil || compressed.IsDir() {
		return false
	}

	w.Header().Add("Vary", "Accept-Encoding")
	switch preferredEncoding(r.Header.Values("Accept-Encoding")) {
	case "identity":
		return false
	case "":
		w.Header().Del("Cache-Control")
		http.Error(w, "No acceptable encoding", http.StatusNotAcceptable)
		return true
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
	w.Header().Set("Content-Length", strconv.FormatInt(compressed.Size(), 10))
	http.ServeFileFS(w, r, assets, name+".gz")
	return true
}

func preferredEncoding(headers []string) string {
	weights := map[string]float64{}
	for _, header := range headers {
		for _, entry := range strings.Split(header, ",") {
			coding, params, _ := strings.Cut(entry, ";")
			quality := 1.0
			if params != "" {
				key, value, _ := strings.Cut(params, "=")
				parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
				if err != nil || !strings.EqualFold(strings.TrimSpace(key), "q") || !(parsed >= 0 && parsed <= 1) {
					continue
				}
				quality = parsed
			}
			weights[strings.ToLower(strings.TrimSpace(coding))] = quality
		}
	}
	gzipQuality, ok := weights["gzip"]
	if !ok {
		gzipQuality = weights["*"]
	}
	identityQuality, explicitIdentity := weights["identity"]
	if gzipQuality > 0 && gzipQuality >= identityQuality {
		return "gzip"
	}
	wildcardQuality, explicitWildcard := weights["*"]
	if identityQuality > 0 || (!explicitIdentity && (!explicitWildcard || wildcardQuality > 0)) {
		return "identity"
	}
	return ""
}

func NotFound(_ http.ResponseWriter, _ *http.Request) *web.Error {
	return &web.Error{Code: http.StatusNotFound, Message: "Not found"}
}
