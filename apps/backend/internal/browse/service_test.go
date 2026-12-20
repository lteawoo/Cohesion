package browse

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestDirectoriesOnlySkipsFileMetadata(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "target"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	files := listEntries(true, root, entries, func(entry os.DirEntry) (os.FileInfo, error) {
		if !entry.IsDir() {
			t.Fatalf("unexpected stat for %s", entry.Name())
		}
		return entry.Info()
	})
	if len(files) != 1 || files[0].Name != "target" {
		t.Fatalf("unexpected result: %v", files)
	}
}

func TestNormalizeBrowsePathWindowsDriveRoot(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"C:":    `C:\`,
		"c:":    `C:\`,
		"C:\\":  `C:\`,
		"C:/":   `C:\`,
		"C:.":   `C:\`,
		"C:\\.": `C:\`,
	}

	for input, expected := range tests {
		input := input
		expected := expected
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			if actual := normalizeBrowsePathForOS(input, "windows"); actual != expected {
				t.Fatalf("normalizeBrowsePath(%q) = %q, want %q", input, actual, expected)
			}
		})
	}
}

func TestNormalizeBrowsePathWindowsDriveRelative(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		`C:Users`:        `C:\Users`,
		`c:Users\Public`: `C:\Users\Public`,
		`D:temp\..\logs`: `D:\logs`,
		`e:.\downloads`:  `E:\downloads`,
		`F:..\workspace`: `F:\workspace`,
	}

	for input, expected := range tests {
		input := input
		expected := expected
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			if actual := normalizeBrowsePathForOS(input, "windows"); actual != expected {
				t.Fatalf("normalizeBrowsePath(%q) = %q, want %q", input, actual, expected)
			}
		})
	}
}

func TestNormalizeBrowsePathWindowsUNC(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		`\\server\share`:            `\\server\share`,
		`\\server\share\folder`:     `\\server\share\folder`,
		`\\server\share\foo\..\bar`: `\\server\share\bar`,
		`//server/share/a/./b/../c`: `\\server\share\a\c`,
	}

	for input, expected := range tests {
		input := input
		expected := expected
		t.Run(input, func(t *testing.T) {
			t.Parallel()
			if actual := normalizeBrowsePathForOS(input, "windows"); actual != expected {
				t.Fatalf("normalizeBrowsePath(%q) = %q, want %q", input, actual, expected)
			}
		})
	}
}

func TestNormalizeBrowsePathForNonWindows(t *testing.T) {
	t.Parallel()

	input := "/tmp/../var//log"
	expected := "/var/log"
	if actual := normalizeBrowsePathForOS(input, "linux"); actual != expected {
		t.Fatalf("normalizeBrowsePathForOS(%q, linux) = %q, want %q", input, actual, expected)
	}
}

func TestNormalizeBrowsePathForNonWindowsPreservesWhitespace(t *testing.T) {
	t.Parallel()

	input := " /tmp/project "
	expected := filepath.Clean(input)
	if actual := normalizeBrowsePathForOS(input, "linux"); actual != expected {
		t.Fatalf("normalizeBrowsePathForOS(%q, linux) = %q, want %q", input, actual, expected)
	}
}

func TestMountpointDedupKeyByOS(t *testing.T) {
	t.Parallel()

	if actual := mountpointDedupKey(`C:\`, "windows"); actual != `c:\` {
		t.Fatalf("mountpointDedupKey windows = %q, want %q", actual, `c:\`)
	}
	if actual := mountpointDedupKey("/Volumes/Data", "darwin"); actual != "/Volumes/Data" {
		t.Fatalf("mountpointDedupKey darwin = %q, want %q", actual, "/Volumes/Data")
	}
}

func TestIsPermissionErrorRecognizesWrappedOperationNotPermitted(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf(
		"fail to read directory: %w",
		&os.PathError{Op: "open", Path: "/Users/twlee/Downloads", Err: syscall.EPERM},
	)

	if !IsPermissionError(err) {
		t.Fatal("expected wrapped EPERM to be treated as a permission error")
	}
}
