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
	"testing"
	"time"

	"taeu.kr/cohesion/internal/libraryindex"
	"taeu.kr/cohesion/internal/protocolfs"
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
	bin, err := resolveMediaTool("ffmpeg")
	if err != nil {
		t.Skip("requires FFmpeg")
	}
	for _, tc := range []struct {
		name, duration string
		fastStart      bool
	}{
		{"tail.mp4", "2", false}, {"front.mp4", "2", true}, {"short.mkv", "0.2", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name)
			args := []string{"-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=360x640:rate=10",
				"-t", tc.duration, "-an", "-c:v", "mpeg4", "-threads", "1"}
			if tc.fastStart {
				args = append(args, "-movflags", "+faststart")
			}
			out, err := exec.Command(bin, append(args, path)...).CombinedOutput()
			if err != nil {
				t.Fatalf("fixture: %v, %s", err, out)
			}
			src, err := protocolfs.Resolve(filepath.Dir(path), tc.name)
			if err != nil {
				t.Fatal(err)
			}
			defer src.Dir.Close()
			f, err := src.Open(os.O_RDONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if filepath.Base(f.Name()) != tc.name {
				t.Fatalf("opened file lost its extension: %q", f.Name())
			}
			data, err := RenderThumbnail(context.Background(), f)
			if err != nil {
				t.Fatal(err)
			}
			check := func(data []byte) {
				t.Helper()
				cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
				if err != nil || cfg.Width != 144 || cfg.Height != 256 {
					t.Fatalf("poster %dx%d: %v", cfg.Width, cfg.Height, err)
				}
			}
			check(data)
			// Cover older tool protocols even when the test host has newer FFmpeg.
			tool, err := thumbnailFFmpeg(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			info, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "tail.mp4" && tool.cache && tool.pipe {
				data, err := tool.frame(t.Context(), f, info.Size(), "cache:pipe:0", "1")
				if err != nil {
					t.Fatal(err)
				}
				check(data)
			}
			if tc.fastStart && tool.pipe {
				data, err := tool.frame(t.Context(), f, info.Size(), "pipe:0", "1")
				if err != nil {
					t.Fatal(err)
				}
				check(data)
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

func TestThumbnailLegacyCacheBound(t *testing.T) {
	legacy := posterTool{cache: true, pipe: true}
	if legacy.input(thumbnailCacheLimit) != "cache:pipe:0" || legacy.input(thumbnailCacheLimit+1) != "pipe:0" {
		t.Fatal("legacy seekable input exceeds the cache budget")
	}
}

func TestPosterDiagnostics(t *testing.T) {
	for text, want := range map[string]libraryindex.ThumbnailFailure{
		"Picture size 9600x9600 exceeds specified max pixel count": libraryindex.FailureTooLarge,
		"Option not found":                      libraryindex.FailureToolIncompatible,
		"Unknown encoder 'mjpeg'":               libraryindex.FailureToolIncompatible,
		"Stream map '0:V:0' matches no streams": libraryindex.FailureUnsupported,
		"Decoder not found":                     libraryindex.FailureUnsupported,
		"moov atom not found":                   libraryindex.FailureDecodeFailed,
	} {
		if got := classifyPosterError(text); got != want {
			t.Errorf("error %q: got %v, want %v", text, got, want)
		}
	}
}
