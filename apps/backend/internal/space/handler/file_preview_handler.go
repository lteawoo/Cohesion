package handler

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"taeu.kr/cohesion/internal/platform/web"
)

const (
	previewMediaLimit = 20 << 20
	previewTextLimit  = 1 << 20
	previewTextMIME   = "text/plain; charset=utf-8"
)

func (h *Handler) handleFilePreview(w http.ResponseWriter, r *http.Request, spaceID int64) *web.Error {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}

	spaceData, webErr := h.getSpace(r, spaceID)
	if webErr != nil {
		return webErr
	}
	paths := r.URL.Query()["path"]
	if len(paths) != 1 || paths[0] == "" {
		return &web.Error{Code: http.StatusBadRequest, Message: "File path is required"}
	}
	relativePath, err := filepath.Localize(paths[0])
	if err != nil {
		return &web.Error{Code: http.StatusForbidden, Message: "Access denied: invalid path"}
	}
	if err := ensurePathOutsideTrash(relativePath); err != nil {
		return &web.Error{Code: http.StatusForbidden, Message: "Access denied: invalid path", Err: err}
	}
	absPath, err := resolveAbsPath(spaceData.SpacePath, relativePath)
	if err != nil {
		return &web.Error{Code: http.StatusForbidden, Message: "Access denied: invalid path"}
	}
	overlapsStorage, err := h.spaceService.OverlapsDownloadStorage(absPath)
	if err != nil {
		return storageAccessWebError(err, "File not found", "Failed to access file")
	}
	if overlapsStorage {
		return &web.Error{Code: http.StatusForbidden, Message: "Access denied: invalid path"}
	}

	file, err := spaceTree(spaceData.SpacePath).openFile(absPath)
	if err != nil {
		return storageAccessWebError(err, "File not found", "Failed to open file")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return storageAccessWebError(err, "File not found", "Failed to inspect file")
	}
	kind, mediaType, content, webErr := readPreview(file, info)
	if webErr != nil {
		return webErr
	}

	w.Header().Set("X-Cohesion-Preview-Kind", kind)
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()}))
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
	http.ServeContent(w, r, info.Name(), time.Time{}, content)
	return nil
}

func readPreview(file *os.File, info os.FileInfo) (string, string, io.ReadSeeker, *web.Error) {
	tooLarge := &web.Error{Code: http.StatusRequestEntityTooLarge, Message: "File is too large to preview"}
	unsupported := &web.Error{Code: http.StatusUnsupportedMediaType, Message: "File type is not supported for preview"}
	if info.Size() > previewMediaLimit {
		return "", "", nil, tooLarge
	}
	switch strings.ToLower(filepath.Ext(info.Name())) {
	case ".svg", ".svgz", ".html", ".htm", ".xhtml":
		return "", "", nil, unsupported
	}

	// DetectContentType examines at most 512 bytes. Retain the checked prefix
	// when reading text, and bound media responses to the inspected file size.
	var probe [512]byte
	content := io.NewSectionReader(file, 0, info.Size())
	header := probe[:min(int64(len(probe)), info.Size())]
	if _, err := io.ReadFull(content, header); err != nil {
		return "", "", nil, storageAccessWebError(err, "File not found", "Failed to read file")
	}
	mediaType := http.DetectContentType(header)
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return "image", mediaType, io.NewSectionReader(file, 0, info.Size()), nil
	case "application/pdf":
		return "pdf", mediaType, io.NewSectionReader(file, 0, info.Size()), nil
	case previewTextMIME:
		if info.Size() > previewTextLimit {
			return "", "", nil, tooLarge
		}
		data, err := io.ReadAll(io.MultiReader(bytes.NewReader(header), content))
		if err != nil {
			return "", "", nil, storageAccessWebError(err, "File not found", "Failed to read file")
		}
		if !isPreviewText(data) {
			return "", "", nil, unsupported
		}
		return "text", mediaType, bytes.NewReader(data), nil
	default:
		return "", "", nil, unsupported
	}
}

func isPreviewText(data []byte) bool {
	if !utf8.Valid(data) || bytes.IndexFunc(data, func(r rune) bool {
		return unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' && r != '\f'
	}) >= 0 {
		return false
	}

	// A leading BOM masks markup signatures in DetectContentType. SVG markup
	// has no signature there, so exclude its root tag explicitly.
	probe := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	return http.DetectContentType(probe) == previewTextMIME &&
		!bytes.HasPrefix(bytes.ToLower(probe[:min(len(probe), 4)]), []byte("<svg"))
}
