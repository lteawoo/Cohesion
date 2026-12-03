package handler

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"taeu.kr/cohesion/internal/libraryindex"
)

func TestThumbnailWaitsForPlaybackAndHonorsShutdown(t *testing.T) {
	foregroundMedia.Add(1)
	defer foregroundMedia.Add(-1)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := waitForPlayback(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("background work should wait for playback, got %v", err)
	}
}

func TestRenderVideoThumbnail(t *testing.T) {
	// FFmpeg is an optional runtime tool. The fd protocol is required both
	// for thumbnails and for server playback.
	protocols, err := exec.Command("ffmpeg", "-protocols").Output()
	if err != nil || !strings.Contains(string(protocols), "\n  fd\n") {
		t.Skip("requires FFmpeg with fd input")
	}
	for _, tc := range []struct{ name, duration string }{{"portrait.mp4", "2"}, {"short.mkv", "0.2"}} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name)
			out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=360x640:rate=10",
				"-t", tc.duration, "-an", "-c:v", "mpeg4", "-threads", "1", path).CombinedOutput()
			if err != nil {
				t.Fatalf("fixture: %v, %s", err, out)
			}
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			data, err := RenderVideoThumbnail(context.Background(), f)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
			if err != nil || cfg.Width != 144 || cfg.Height != 256 {
				t.Fatalf("poster %dx%d: %v", cfg.Width, cfg.Height, err)
			}
		})
	}
}

func TestThumbnailRejectsStaleVersionBeforeQueueing(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "video-*.mkv")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	// A rejected request must not need a database connection.
	handler := &Handler{libraryIndex: &libraryindex.Service{}}
	for _, tc := range []struct {
		path, query string
		status      int
	}{
		{"clip.mkv", "modified=2000-01-01T00:00:00Z&size=0", http.StatusConflict},
		{"clip.mkv", "version=previous", http.StatusConflict},
		{"clip.mkv", "modified=bad&size=0", http.StatusBadRequest},
		{"document.txt", "", http.StatusUnsupportedMediaType},
	} {
		req := httptest.NewRequest(http.MethodGet, "/preview?"+tc.query, nil)
		got := handler.serveThumbnail(httptest.NewRecorder(), req, 1, tc.path, info)
		if got == nil || got.Code != tc.status {
			t.Errorf("%s?%s: got %v, want HTTP %d", tc.path, tc.query, got, tc.status)
		}
	}
}
