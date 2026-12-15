package handler

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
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
	return renderVideoThumbnail(ctx, file, posterDuration)
}

func renderVideoThumbnail(ctx context.Context, file *os.File, probe func(context.Context, *os.File) (float64, error)) ([]byte, error) {
	if err := waitForPlayback(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	tool, err := thumbnailFFmpeg(ctx)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}

	input := tool.input(info.Size())
	// The cache wrapper seeks by consuming a pipe. Only native fd input can
	// jump into a large file without reading everything before the target.
	offsets := []string{"1", "0"}
	if input == "fd:" {
		duration, err := probe(ctx, file)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if duration > 0 || errors.Is(err, context.DeadlineExceeded) {
			first, alternate := duration/10, duration/3
			if duration == 0 {
				// On a slow probe, look beyond a black intro without guessing
				// the duration. A short clip can still fall back to frame zero.
				first, alternate = 1, 4
				offsets = offsets[1:]
			}
			data, err := tool.representativeFrame(ctx, file, info.Size(), first, alternate)
			if len(data) > 0 || err != nil && !errors.Is(err, libraryindex.FailureDecodeFailed) {
				return data, err
			}
		}
	}
	for _, offset := range offsets {
		data, err := tool.frame(ctx, file, info.Size(), input, offset)
		if err != nil {
			if offset == "1" && errors.Is(err, libraryindex.FailureDecodeFailed) {
				continue
			}
			return nil, err
		}
		if len(data) == 0 {
			continue
		}
		if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
			continue
		}
		return data, nil
	}
	return nil, libraryindex.FailureDecodeFailed
}

func (t posterTool) representativeFrame(ctx context.Context, file *os.File, size int64, start, alternate float64) ([]byte, error) {
	frameAt := func(seconds float64) ([]byte, error) {
		return t.frame(ctx, file, size, "fd:", strconv.FormatFloat(seconds, 'f', 6, 64))
	}
	first, err := frameAt(start)
	if err != nil || len(first) == 0 {
		return nil, err
	}
	black, err := almostBlack(first)
	if err != nil {
		return nil, libraryindex.FailureDecodeFailed
	}
	if !black {
		return first, nil
	}
	other, err := frameAt(alternate)
	if ctx.Err() == context.Canceled {
		return nil, ctx.Err()
	}
	if err == nil && len(other) > 0 {
		if dark, err := almostBlack(other); err == nil && !dark {
			return other, nil
		}
	}
	return first, nil
}

func posterDuration(ctx context.Context, file *os.File) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := file.Seek(0, 0); err != nil {
		return 0, err
	}
	args := []string{"-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1"}
	out, err := mediaCommand(ctx, "ffprobe", file, 256, append(args, inputArgs()...)...)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err != nil {
		return 0, err
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds <= 0 {
		return 0, libraryindex.FailureDecodeFailed
	}
	return seconds, nil
}

// Allow a few compression artifacts while retaining small, visibly lit subjects.
func almostBlack(data []byte) (bool, error) {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return false, err
	}
	b := img.Bounds()
	allowed := b.Dx() * b.Dy() / 200
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, blue, _ := img.At(x, y).RGBA()
			if max(r, g, blue) > 16*257 {
				allowed--
				if allowed < 0 {
					return false, nil
				}
			}
		}
	}
	return true, nil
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
