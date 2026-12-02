package system

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildArchiveNameCandidates(t *testing.T) {
	candidates := buildArchiveNameCandidates("v0.4.0", "darwin", "arm64")
	if len(candidates) != 4 {
		t.Fatalf("expected 4 candidates, got %d", len(candidates))
	}
	if candidates[0] != "cohesion_v0.4.0_apple_darwin_arm64.tar.gz" {
		t.Fatalf("unexpected first candidate: %s", candidates[0])
	}
	if candidates[1] != "cohesion_v0.4.0_darwin_arm64.tar.gz" {
		t.Fatalf("unexpected second candidate: %s", candidates[1])
	}
	if candidates[2] != "cohesion_0.4.0_apple_darwin_arm64.tar.gz" {
		t.Fatalf("unexpected third candidate: %s", candidates[2])
	}
	if candidates[3] != "cohesion_0.4.0_darwin_arm64.tar.gz" {
		t.Fatalf("unexpected fourth candidate: %s", candidates[3])
	}
}

func TestPickArchiveAsset(t *testing.T) {
	assets := []githubReleaseAsset{
		{Name: "checksums.txt", BrowserDownloadURL: "https://example/checksums.txt"},
		{Name: "cohesion_0.4.0_apple_darwin_arm64.tar.gz", BrowserDownloadURL: "https://example/archive.tar.gz"},
	}

	name, url, err := pickArchiveAsset(assets, "v0.4.0", "darwin", "arm64")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if name != "cohesion_0.4.0_apple_darwin_arm64.tar.gz" {
		t.Fatalf("unexpected archive name: %s", name)
	}
	if url != "https://example/archive.tar.gz" {
		t.Fatalf("unexpected archive url: %s", url)
	}
}

func TestSelfUpdateRejectsUnsafeReleaseNames(t *testing.T) {
	for _, tag := range []string{"v1/other", `v1\other`, "v1..2"} {
		t.Run(tag, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(githubRelease{TagName: tag})
			}))
			defer server.Close()
			manager := SelfUpdateManager{apiBaseURL: server.URL, releaseClient: server.Client()}
			if _, err := manager.fetchLatestRelease(context.Background()); err == nil || !strings.Contains(err.Error(), "invalid release tag") {
				t.Fatalf("expected invalid release tag error, got %v", err)
			}
			assets := []githubReleaseAsset{{Name: "cohesion_" + tag + "_linux_amd64.tar.gz", BrowserDownloadURL: server.URL}}
			if _, _, err := pickArchiveAsset(assets, tag, "linux", "amd64"); err == nil || !strings.Contains(err.Error(), "invalid archive filename") {
				t.Fatalf("expected invalid archive filename error, got %v", err)
			}
		})
	}
}

func TestSelfUpdateDownloadUsesContextDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "release archive")
	}))
	defer server.Close()
	t.Setenv(lifecycleStatusPathEnv, filepath.Join(t.TempDir(), "system-status.json"))
	manager := NewSelfUpdateManager(SelfUpdateManagerConfig{RequestTimeout: time.Nanosecond}, nil, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	destination := filepath.Join(t.TempDir(), "archive.zip")
	if err := manager.downloadFile(ctx, server.URL, destination); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(destination); err != nil || string(content) != "release archive" {
		t.Fatalf("downloaded content = %q, %v", content, err)
	}

	cancel()
	if err := manager.downloadFile(ctx, server.URL, destination); err == nil {
		t.Fatal("expected canceled download to fail")
	}
}

func TestExtractBinaryFromZipSkipsNonRegularEntries(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "release.zip")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	for _, entry := range []struct {
		name, content string
		mode          os.FileMode
	}{
		{"directory/cohesion.exe/", "", os.ModeDir | 0o755},
		{"symlink/cohesion.exe", "link target", os.ModeSymlink | 0o777},
		{"cohesion.exe", "regular binary", 0o755},
	} {
		header := zip.FileHeader{Name: entry.name}
		header.SetMode(entry.mode)
		destination, err := writer.CreateHeader(&header)
		if err != nil {
			t.Fatal(err)
		}
		if entry.content != "" {
			if _, err := io.WriteString(destination, entry.content); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(root, "cohesion.exe")
	if err := extractBinaryFromZip(archive, "cohesion.exe", output); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(output); err != nil || string(content) != "regular binary" {
		t.Fatalf("extracted binary = %q, %v", content, err)
	}
}

func TestBuildArchiveNameCandidatesKeepsLinuxNaming(t *testing.T) {
	candidates := buildArchiveNameCandidates("v0.4.0", "linux", "amd64")
	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}
	if candidates[0] != "cohesion_v0.4.0_linux_amd64.tar.gz" {
		t.Fatalf("unexpected first linux candidate: %s", candidates[0])
	}
	if candidates[1] != "cohesion_0.4.0_linux_amd64.tar.gz" {
		t.Fatalf("unexpected second linux candidate: %s", candidates[1])
	}
}

func TestFindChecksumForAsset(t *testing.T) {
	tmpDir := t.TempDir()
	checksumFile := filepath.Join(tmpDir, "checksums.txt")
	content := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa  cohesion_v0.4.0_darwin_amd64.tar.gz\n"
	if err := os.WriteFile(checksumFile, []byte(content), 0o600); err != nil {
		t.Fatalf("failed to write checksum file: %v", err)
	}

	checksum, err := findChecksumForAsset(checksumFile, "cohesion_v0.4.0_darwin_amd64.tar.gz")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if checksum != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("unexpected checksum: %s", checksum)
	}
}

func TestBuildLocalHealthURL(t *testing.T) {
	url, err := buildLocalHealthURL("3000")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if url != "http://127.0.0.1:3000/api/health" {
		t.Fatalf("unexpected health url: %s", url)
	}
}

func TestBuildLocalHealthURLRejectsInvalidPort(t *testing.T) {
	if _, err := buildLocalHealthURL("invalid"); err == nil {
		t.Fatal("expected invalid port error")
	}
}

func TestBuildLocalVersionURL(t *testing.T) {
	url, err := buildLocalVersionURL("3000")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if url != "http://127.0.0.1:3000/api/system/version" {
		t.Fatalf("unexpected version url: %s", url)
	}
}

func TestBuildLocalVersionURLRejectsInvalidPort(t *testing.T) {
	if _, err := buildLocalVersionURL("invalid"); err == nil {
		t.Fatal("expected invalid port error")
	}
}

func TestConfigureUpdaterCommandIOInheritsTerminalWhenInteractive(t *testing.T) {
	cmd := exec.Command("echo")

	configureUpdaterCommandIO(cmd, LaunchModeInteractive)

	if cmd.Stdout != os.Stdout {
		t.Fatal("expected updater stdout to inherit current stdout")
	}
	if cmd.Stderr != os.Stderr {
		t.Fatal("expected updater stderr to inherit current stderr")
	}
}

func TestConfigureUpdaterCommandIOKeepsBackgroundDefault(t *testing.T) {
	cmd := exec.Command("echo")

	configureUpdaterCommandIO(cmd, LaunchModeBackground)

	if cmd.Stdout != nil {
		t.Fatal("expected background updater stdout to remain unset")
	}
	if cmd.Stderr != nil {
		t.Fatal("expected background updater stderr to remain unset")
	}
}
