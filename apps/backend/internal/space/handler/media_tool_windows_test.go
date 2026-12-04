package handler

import (
	"bytes"
	"errors"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"taeu.kr/cohesion/internal/config"
)

func TestWindowsMediaToolDiscovery(t *testing.T) {
	install, servicePath, working := t.TempDir(), t.TempDir(), t.TempDir()
	t.Chdir(working)
	write := func(dir, file string) string {
		t.Helper()
		path := filepath.Join(dir, file)
		if err := os.WriteFile(path, []byte("placeholder"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write(working, "ffmpeg.exe")
	write(servicePath, "ffmpeg.cmd")
	search := strings.Join([]string{".", working, servicePath}, ";")
	resolve := func() (string, error) { return findWindowsMediaTool("ffmpeg", install, search, working) }
	if _, err := resolve(); !errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), "service PATH") {
		t.Fatalf("missing executable: %v", err)
	}
	want := write(servicePath, "ffmpeg.exe")
	if got, err := resolve(); err != nil || got != want {
		t.Fatalf("service PATH: got %q %v", got, err)
	}
	want = write(install, "ffmpeg.exe")
	if got, err := resolve(); err != nil || got != want {
		t.Fatalf("protected configuration directory: got %q %v", got, err)
	}
	junction := filepath.Join(t.TempDir(), "linked")
	if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", junction, install).CombinedOutput(); err != nil {
		t.Fatalf("create test junction: %v: %s", err, out)
	}
	if got, err := findWindowsMediaTool("ffmpeg", junction, junction, working); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("untrusted junction resolved: %q %v", got, err)
	}
}

// Windows CI installs the published distribution in the protected configuration
// directory. The smoke test clears the service PATH to isolate discovery.
func TestWindowsConfiguredFFmpegWithRegularInput(t *testing.T) {
	if os.Getenv("COHESION_TEST_CONFIGURED_MEDIA") != "1" {
		t.Skip("requires the Windows portable FFmpeg test installation")
	}
	t.Setenv("PATH", t.TempDir())
	config.SetConfig("production")
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		got, err := resolveMediaTool(name)
		if err != nil || !strings.EqualFold(got, filepath.Join(config.ConfigDir(), "media-tools", name+".exe")) {
			t.Fatalf("%s in configured directory: %q %v", name, got, err)
		}
	}
	if archivePath := os.Getenv("COHESION_TEST_TOOL_ARCHIVE"); archivePath != "" {
		archive, err := os.Open(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		defer archive.Close()
		root := filepath.Join(config.ConfigDir(), "media-tools")
		temp, err := os.CreateTemp(t.TempDir(), "package")
		if err != nil {
			t.Fatal(err)
		}
		defer temp.Close()
		if err := publishBundle(t.Context(), root, temp, archive, bundleDigest, versionAt); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(filepath.Join(root, "active"))
		for _, name := range []string{"ffmpeg", "ffprobe"} {
			path, err := resolveMediaTool(name)
			if err != nil || filepath.Dir(path) != activeBundle(root) {
				t.Fatalf("managed %s: %q %v", name, path, err)
			}
		}
	}
	if ThumbnailToolSignature() == "" {
		t.Fatal("missing installed tool signature")
	}
	ffmpeg, err := resolveMediaTool("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	// Leave moov at the end so both probe and decoding exercise seekable input.
	path := filepath.Join(t.TempDir(), "동영상.mp4")
	out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=10", "-t", "3", "-c:v", "libx264", "-pix_fmt", "yuv420p", path).CombinedOutput()
	if err != nil {
		t.Fatalf("generate H.264 MP4: %v: %s", err, out)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	child := exec.Command(bin, "-test.run=^TestWindowsInheritedMediaInput$")
	child.Env = append(os.Environ(), "COHESION_TEST_INHERITED_MEDIA=1")
	child.Stdin = f
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("child stdin: %v: %s", err, out)
	}
	if _, err = f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	probeArgs := []string{"-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name", "-of", "csv=p=0"}
	codec, err := mediaCommand(t.Context(), "ffprobe", f, 1024, append(probeArgs, inputArgs()...)...)
	if err != nil || strings.TrimSpace(string(codec)) != "h264" {
		t.Fatalf("ffprobe regular fd: %s %v", codec, err)
	}
	data, err := RenderVideoThumbnail(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 256 || cfg.Height != 144 {
		t.Fatalf("poster %dx%d: %v", cfg.Width, cfg.Height, err)
	}
}

func TestWindowsInheritedMediaInput(t *testing.T) {
	if os.Getenv("COHESION_TEST_INHERITED_MEDIA") != "1" {
		t.Skip("helper process")
	}
	kind, err := windows.GetFileType(windows.Handle(os.Stdin.Fd()))
	if err != nil || kind != windows.FILE_TYPE_DISK {
		t.Fatalf("file type %d: %v", kind, err)
	}
	if _, err := os.Stdin.Seek(-8, 2); err != nil {
		t.Fatalf("seek in inherited file: %v", err)
	}
}
