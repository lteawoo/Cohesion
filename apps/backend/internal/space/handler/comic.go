package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/web"
)

// Cover and reader use the same unambiguous, naturally ordered page names.
func comicPages(z *zip.Reader) []string {
	counts := make(map[string]int, len(z.File))
	for _, part := range z.File {
		counts[part.Name]++
	}
	var names []string
	for _, part := range z.File {
		name := part.Name
		if counts[name] != 1 || !part.Mode().IsRegular() || part.Flags&1 != 0 {
			continue
		}
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || strings.Contains("/"+name, "/.") || strings.Contains("/"+name+"/", "/__MACOSX/") {
			continue
		}
		if libraryindex.ThumbnailKindFor(name) == libraryindex.PhotoThumbnail {
			names = append(names, name)
		}
	}
	order := collate.New(language.Und, collate.Numeric)
	slices.SortStableFunc(names, order.CompareString)
	return names
}

// Bound whole-page decompression across concurrent readers.
var comicPageSlots = make(chan struct{}, 2)

func serveComic(w http.ResponseWriter, r *http.Request, file *os.File, info os.FileInfo, revision string) *web.Error {
	if !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(info.Name()), ".cbz") {
		return &web.Error{Code: 415, Message: "Unsupported comic archive"}
	}
	z, err := coverArchive(file)
	if err != nil {
		return comicReadError(err)
	}
	pages := comicPages(z)
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
	if !r.URL.Query().Has("page") {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodHead {
			return nil
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"revision": revision, "pageCount": len(pages)}); err != nil {
			return &web.Error{Code: 500, Message: "Cannot write comic metadata", Err: err}
		}
		return nil
	}
	n, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || n < 1 {
		return &web.Error{Code: 400, Message: "Invalid comic page"}
	}
	if n > len(pages) {
		return &web.Error{Code: 404, Message: "Comic page not found"}
	}
	select {
	case comicPageSlots <- struct{}{}:
		defer func() { <-comicPageSlots }()
	case <-r.Context().Done():
		return &web.Error{Code: 408, Message: "Request canceled"}
	}
	data, err := coverPart(z, pages[n-1], 32<<20)
	if err != nil {
		return comicReadError(err)
	}
	cfg, webErr := imageDimensions(bytes.NewReader(data))
	if webErr != nil {
		return webErr
	}
	kind := http.DetectContentType(data)
	switch kind {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		// Browser support for TIFF and BMP varies. Preserve the full page dimensions.
		img, webErr := scaleImage(r.Context(), bytes.NewReader(data), max(cfg.Width, cfg.Height))
		if webErr != nil {
			return webErr
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 90}); err != nil {
			return &web.Error{Code: 500, Message: "Cannot encode comic page", Err: err}
		}
		data = out.Bytes()
		kind = "image/jpeg"
	}
	w.Header().Set("Content-Type", kind)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	return nil
}

func comicReadError(err error) *web.Error {
	if errors.Is(err, libraryindex.FailureTooLarge) {
		return &web.Error{Code: 413, Message: "Comic archive or page is too large", Err: err}
	}
	return &web.Error{Code: 415, Message: "Cannot read comic archive", Err: err}
}
