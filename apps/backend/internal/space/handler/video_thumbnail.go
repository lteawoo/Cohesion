package handler

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"time"

	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/platform/web"
)

// Queued and active playback workers take precedence over a new poster decode.
// A playback request never waits on a thumbnail already in progress.
var foregroundMedia atomic.Int32

func waitForPlayback(ctx context.Context) error {
	if foregroundMedia.Load() == 0 {
		return ctx.Err()
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for foregroundMedia.Load() > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return ctx.Err()
}

// RenderVideoThumbnail operates on the opened space file. Like playback, the
// demuxer can only read that descriptor, including when a container references
// an external resource.
func RenderVideoThumbnail(ctx context.Context, file *os.File) ([]byte, error) {
	if err := waitForPlayback(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for _, offset := range []string{"1", "0"} {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		args := []string{"-v", "error", "-nostdin", "-threads", "1", "-filter_threads", "1", "-max_pixels", "40000000", "-ss", offset}
		args = append(args, inputArgs()...)
		args = append(args, "-map", "0:V:0", "-an", "-sn", "-dn", "-frames:v", "1",
			"-vf", "scale=w=256:h=256:force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1",
			"-c:v", "mjpeg", "-threads", "1", "-q:v", "4", "-f", "image2pipe", "pipe:1")
		data, err := mediaCommand(ctx, "ffmpeg", file, 256<<10, args...)
		if err != nil {
			// Matroska may report an error when the seek is beyond its last frame.
			var exit *exec.ExitError
			if offset == "1" && ctx.Err() == nil && errors.As(err, &exit) {
				continue
			}
			return nil, err
		}
		if len(data) == 0 {
			// A clip shorter than the seek point can exit successfully with no frame.
			continue
		}
		if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
			return nil, err
		}
		return data, nil
	}
	return nil, errors.New("video contains no decodable frame")
}

func (h *Handler) serveThumbnail(w http.ResponseWriter, r *http.Request, spaceID int64, path string, info os.FileInfo) *web.Error {
	if !info.Mode().IsRegular() || !libraryindex.CanThumbnail(path) {
		return &web.Error{Code: http.StatusUnsupportedMediaType, Message: "No thumbnail"}
	}
	if h.libraryIndex == nil {
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Thumbnail service unavailable"}
	}
	query := r.URL.Query()
	if query.Has("version") && !libraryindex.MatchesFileVersion(info, query.Get("version")) {
		return &web.Error{Code: http.StatusConflict, Message: "File changed"}
	}
	if query.Has("modified") || query.Has("size") {
		modified, err := time.Parse(time.RFC3339Nano, query.Get("modified"))
		size, sizeErr := strconv.ParseInt(query.Get("size"), 10, 64)
		if err != nil || sizeErr != nil || size < 0 {
			return &web.Error{Code: http.StatusBadRequest, Message: "Invalid file version"}
		}
		if !modified.Equal(info.ModTime()) || size != info.Size() {
			return &web.Error{Code: http.StatusConflict, Message: "File changed"}
		}
	}

	data, state, err := h.libraryIndex.Thumbnail(r.Context(), spaceID, path, info)
	if err != nil {
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Thumbnail service unavailable", Err: err}
	}
	switch state {
	case "ready":
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Disposition", "inline")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		http.ServeContent(w, r, "thumbnail.jpg", time.Time{}, bytes.NewReader(data))
	case "pending", "queued", "running":
		w.Header().Set("Retry-After", "2")
		w.WriteHeader(http.StatusAccepted)
	case "failed", "unsupported":
		return &web.Error{Code: http.StatusUnsupportedMediaType, Message: "No thumbnail"}
	default:
		return &web.Error{Code: http.StatusServiceUnavailable, Message: "Thumbnail service unavailable"}
	}
	return nil
}
