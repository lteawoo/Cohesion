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
	"runtime"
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

func TestRepresentativeVideoPosters(t *testing.T) {
	tool, err := thumbnailFFmpeg(t.Context())
	if err != nil || !tool.fd {
		t.Skip("requires FFmpeg with seekable fd support")
	}
	if _, err := resolveMediaTool("ffprobe"); err != nil {
		t.Skip("requires ffprobe")
	}
	const scene = "drawbox=x=0:y=0:w=iw:h=ih:color=red:t=fill:enable="
	for _, tc := range []struct {
		name, seconds, rate, filter string
		redCenter                   bool
	}{
		{"black-intro", "12", "5", scene + "'gte(t,3)'", true},
		{"dark-concert", "12", "5", "drawbox=x=4:y=4:w=12:h=10:color=white:t=fill," + scene + "'gte(t,3)'", false},
		{"short", "0.32", "25", scene + "'lt(t,0.12)'", true},
		{"long-mkv", "3600", "1", scene + "'between(t,358,362)'", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), tc.name+".mkv")
			cmd := exec.Command(tool.path, "-v", "error", "-f", "lavfi", "-i", "color=black:s=96x64:r="+tc.rate, "-t", tc.seconds, "-vf", tc.filter, "-c:v", "mpeg4", "-threads", "1", "-g", "12", p)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
			f, err := os.Open(p)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			start := time.Now()
			data, err := RenderVideoThumbnail(t.Context(), f)
			elapsed := time.Since(start)
			if err != nil || elapsed > 12*time.Second {
				t.Fatal(elapsed, err)
			}
			img, err := jpeg.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			b := img.Bounds()
			r, g, _, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA()
			if (r > 45000 && g < 10000) != tc.redCenter {
				t.Fatalf("unexpected selected scene: R=%d G=%d", r, g)
			}
			if !tc.redCenter {
				r, _, _, _ := img.At(b.Dx()/10, b.Dy()/8).RGBA()
				if r < 45000 {
					t.Fatal("lost illuminated subject in dark scene")
				}
			}
			// Exercise the timeout path with real FFmpeg on Windows too, where
			// executable discovery deliberately ignores shell wrappers.
			t.Run("duration-timeout", func(t *testing.T) {
				poster, err := renderVideoThumbnail(t.Context(), f, func(context.Context, *os.File) (float64, error) {
					return 0, context.DeadlineExceeded
				})
				if err != nil {
					t.Fatal(err)
				}
				img, err := jpeg.Decode(bytes.NewReader(poster))
				if err != nil {
					t.Fatal(err)
				}
				b := img.Bounds()
				r, _, _, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA()
				if tc.name == "black-intro" && r <= 45000 {
					t.Fatal("timeout selected black intro")
				}
				if tc.name == "dark-concert" && r > 45000 {
					t.Fatal("timeout skipped illuminated subject")
				}
			})
			if tc.name == "black-intro" && runtime.GOOS != "windows" {
				// Present the same FFmpeg through PATH without exposing ffprobe.
				dir := t.TempDir()
				if err := os.Symlink(tool.path, filepath.Join(dir, "ffmpeg")); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", dir)
				poster, err := RenderVideoThumbnail(t.Context(), f)
				if err != nil {
					t.Fatal(err)
				}
				black, err := almostBlack(poster)
				if err != nil || !black {
					t.Fatal("missing ffprobe should select the one-second intro", err)
				}
				t.Run("slow-probe", func(t *testing.T) {
					// Exceed only the duration probe budget, not the poster deadline.
					if err := os.WriteFile(filepath.Join(dir, "ffprobe"), []byte("#!/bin/sh\nexec /bin/sleep 2.3\n"), 0755); err != nil {
						t.Fatal(err)
					}
					start := time.Now()
					poster, err := RenderVideoThumbnail(t.Context(), f)
					if err != nil {
						t.Fatal(err)
					}
					if elapsed := time.Since(start); elapsed > 12*time.Second {
						t.Fatalf("poster took %v", elapsed)
					}
					img, err := jpeg.Decode(bytes.NewReader(poster))
					if err != nil {
						t.Fatal(err)
					}
					r, _, _, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
					if r <= 45000 {
						t.Fatalf("slow probe selected black intro: red=%d", r)
					}
				})
			}
			t.Logf("rendered %v in %v", b, elapsed)
		})
	}
}
