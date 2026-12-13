package handler

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"taeu.kr/cohesion/internal/audit"
	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/web"
)

const (
	previewOriginalImageLimit = 20 << 20
	previewTextPageSize       = 1 << 20
	previewTextMIME           = "text/plain; charset=utf-8"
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
		// Pending poster polls transfer no file data. Record the completed read.
		if webErr == nil && w.Header().Get("Retry-After") != "" {
			return
		}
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
	if view := r.URL.Query().Get("image"); view == "poster" || view == "thumb" {
		return h.serveThumbnail(w, r, spaceID, paths[0], info)
	}
	if r.URL.Query().Get("format") == "subtitle" {
		switch strings.ToLower(filepath.Ext(info.Name())) {
		case ".vtt", ".srt", ".smi", ".sami":
		default:
			return &web.Error{Code: 415, Message: "Unsupported subtitle"}
		}
		const limit = 4 << 20
		if !info.Mode().IsRegular() || info.Size() > limit {
			return &web.Error{Code: 413, Message: "Subtitle too large"}
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		http.ServeContent(w, r, info.Name(), time.Time{}, io.NewSectionReader(file, 0, info.Size()))
		return nil
	}
	if stream := r.URL.Query().Get("stream"); stream != "" {
		return h.playback.serve(w, r, file, info, stream)
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if r.URL.Query().Has("offset") && (err != nil || offset < 0 || offset >= info.Size()) {
		return &web.Error{Code: 400, Message: "Invalid text offset"}
	}
	revision := strconv.FormatInt(info.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(info.Size(), 36)
	if expected := r.URL.Query().Get("revision"); expected != "" && expected != revision {
		return &web.Error{Code: 409, Message: "File changed"}
	}
	if r.URL.Query().Get("format") == "comic" {
		return serveComic(w, r, file, info, revision)
	}
	kind, mediaType, content, webErr := readPreview(file, info, offset)
	if webErr != nil {
		return webErr
	}

	if r.URL.Query().Get("format") == "pdf" && kind != "pdf" || r.URL.Query().Has("offset") && kind != "text" {
		return &web.Error{Code: 415, Message: "File type changed"}
	}
	view := r.URL.Query().Get("image")
	if view != "" {
		if kind != "image" || view != "screen" {
			return &web.Error{Code: 415, Message: "Unsupported image"}
		}
		mediaType, content, webErr = renderPreviewImage(r.Context(), file, info, mediaType)
		if webErr != nil {
			return webErr
		}
	} else if kind == "image" && info.Size() > previewOriginalImageLimit && r.Method != http.MethodHead {
		return &web.Error{Code: 413, Message: "Request a screen-sized image"}
	}
	if kind == "pdf" {
		w.Header().Set("X-Cohesion-Revision", revision)
	}
	if kind == "video" && r.Method == http.MethodHead {
		if source, err := libraryindex.OpenFileProgressSource(file, info); err == nil {
			w.Header().Set("X-Cohesion-Revision", source.Revision())
		}
	}
	if kind == "text" {
		length, err := content.Seek(0, io.SeekEnd)
		if err != nil {
			return storageAccessWebError(err, "File not found", "Failed to inspect text")
		}
		content.Seek(0, io.SeekStart)
		if offset+length < info.Size() {
			w.Header().Set("X-Cohesion-Next-Offset", strconv.FormatInt(offset+length, 10))
			w.Header().Set("X-Cohesion-Revision", revision)
		}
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

func readPreview(file *os.File, info os.FileInfo, offset int64) (string, string, io.ReadSeeker, *web.Error) {
	tooLarge := &web.Error{Code: http.StatusRequestEntityTooLarge, Message: "File is too large to preview"}
	unsupported := &web.Error{Code: http.StatusUnsupportedMediaType, Message: "File type is not supported for preview"}
	size := info.Size()
	switch strings.ToLower(filepath.Ext(info.Name())) {
	case ".svg", ".svgz", ".html", ".htm", ".xhtml":
		if size > previewOriginalImageLimit {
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

	mediaType := sniffPreviewType(header)
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return "image", mediaType, io.NewSectionReader(file, 0, size), nil
	case "application/pdf":
		return "pdf", mediaType, io.NewSectionReader(file, 0, size), nil
	case previewTextMIME:
		length := min(size-offset, int64(previewTextPageSize))
		data, err := io.ReadAll(io.NewSectionReader(file, offset, length))
		if offset+length < size {
			// A UTF-8 sequence split by the page boundary belongs to the next page.
			start := len(data) - 1
			for start > 0 && !utf8.RuneStart(data[start]) && len(data)-start < utf8.UTFMax {
				start--
			}
			if start >= 0 && !utf8.FullRune(data[start:]) {
				data = data[:start]
			}
		}
		if err != nil {
			return "", "", nil, storageAccessWebError(err, "File not found", "Failed to read file")
		}
		if !validTextBytes(data) || (offset == 0 && !isPreviewText(data)) {
			return "", "", nil, unsupported
		}
		return "text", mediaType, bytes.NewReader(data), nil
	default:
		return "", "", nil, unsupported
	}
}

func validTextBytes(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexFunc(data, func(r rune) bool {
		return unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' && r != '\f'
	}) < 0
}

func isPreviewText(data []byte) bool {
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
