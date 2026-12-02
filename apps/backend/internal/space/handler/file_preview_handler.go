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

	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/platform/web"
)

const (
	previewImagePDFLimit = 20 << 20
	previewTextLimit     = 1 << 20
	previewTextMIME      = "text/plain; charset=utf-8"
)

func (h *Handler) handleFilePreview(w http.ResponseWriter, r *http.Request, spaceID int64) (webErr *web.Error) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		return &web.Error{Code: http.StatusMethodNotAllowed, Message: "Method not allowed"}
	}

	event := audit.Event{
		Action: "file.preview",
		Target: r.URL.Query().Get("path"),
		Result: audit.ResultSuccess,
	}
	defer func() {
		if webErr != nil {
			if webErr.Code == http.StatusUnauthorized || webErr.Code == http.StatusForbidden {
				h.recordDeniedFileActionAudit(r, "preview", spaceID, webErr)
				return
			}
			event.Result = audit.ResultFailure
			event.Metadata = map[string]any{"status": webErr.Code}
		}
		h.recordSpaceAudit(r, event, spaceID)
	}()

	spaceData, webErr := h.lookupSpace(r, spaceID)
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
	absPath, webErr := h.resolveDownloadPath(spaceData.SpacePath, relativePath)
	if webErr != nil {
		return webErr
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
	if stream := r.URL.Query().Get("stream"); stream != "" {
		return h.playback.serve(w, r, file, info, stream)
	}
	kind, mediaType, content, webErr := readPreview(file, info)
	if webErr != nil {
		return webErr
	}

	w.Header().Set("X-Cohesion-Preview-Kind", kind)
	w.Header().Set("Content-Type", mediaType)
	disposition := "attachment"
	if kind == "audio" || kind == "video" {
		disposition = "inline"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": info.Name()}))
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
	event.Metadata = map[string]any{"path": paths[0], "kind": kind, "size": info.Size()}
	response := &previewResponseWriter{ResponseWriter: w}
	http.ServeContent(response, r, info.Name(), time.Time{}, content)
	if response.status >= http.StatusBadRequest {
		event.Result = audit.ResultFailure
		event.Metadata["status"] = response.status
	}
	return nil
}

type previewResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *previewResponseWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func readPreview(file *os.File, info os.FileInfo) (string, string, io.ReadSeeker, *web.Error) {
	tooLarge := &web.Error{Code: http.StatusRequestEntityTooLarge, Message: "File is too large to preview"}
	unsupported := &web.Error{Code: http.StatusUnsupportedMediaType, Message: "File type is not supported for preview"}
	size := info.Size()
	switch strings.ToLower(filepath.Ext(info.Name())) {
	case ".svg", ".svgz", ".html", ".htm", ".xhtml":
		if size > previewImagePDFLimit {
			return "", "", nil, tooLarge
		}
		return "", "", nil, unsupported
	}

	var probe [512]byte
	content := io.NewSectionReader(file, 0, size)
	header := probe[:min(int64(len(probe)), size)]
	if _, err := io.ReadFull(content, header); err != nil {
		return "", "", nil, storageAccessWebError(err, "File not found", "Failed to read file")
	}
	if kind, mediaType := detectPlayback(content, size, header); kind != "" {
		if mediaType == "" {
			return "", "", nil, unsupported
		}
		return kind, mediaType, io.NewSectionReader(file, 0, size), nil
	}
	if size > previewImagePDFLimit {
		return "", "", nil, tooLarge
	}

	mediaType := sniffPreviewType(header)
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return "image", mediaType, io.NewSectionReader(file, 0, size), nil
	case "application/pdf":
		return "pdf", mediaType, io.NewSectionReader(file, 0, size), nil
	case previewTextMIME:
		if size > previewTextLimit {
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
	return sniffPreviewType(probe) == previewTextMIME &&
		!bytes.HasPrefix(bytes.ToLower(probe[:min(len(probe), 4)]), []byte("<svg"))
}

func sniffPreviewType(data []byte) string {
	if bytes.HasPrefix(data, []byte("ID3")) {
		// The MIME sniffer accepts the signature alone. The audio parser
		// handles real tags before this fallback validates printable text.
		return previewTextMIME
	}
	return http.DetectContentType(data)
}
