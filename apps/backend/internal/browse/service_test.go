package browse

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSpaceListingPathsAndDirectoryOrder(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "한글 & a")
	for _, name := range []string{"z", "b", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(parent, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a", "c#", ".ignored"} {
		if err := os.WriteFile(filepath.Join(parent, name), []byte("abc"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewServiceAt(root)
	top, err := svc.ListSpaceDirectory(t.Context(), root, root, false)
	if err != nil || len(top) != 1 || top[0].Path != "한글 & a" {
		t.Fatalf("root: %+v, %v", top, err)
	}
	space, err := svc.ListSpaceDirectory(t.Context(), root, parent, false)
	if err != nil || len(space) != 4 {
		t.Fatalf("space: %+v, %v", space, err)
	}
	system, err := svc.ListDirectory(false, parent)
	if err != nil || len(system) != len(space) {
		t.Fatalf("system: %+v, %v", system, err)
	}
	for i, name := range []string{"b", "z", "a", "c#"} {
		file := space[i]
		if file.Path != "한글 & a/"+name || file.IsDir != (i < 2) || system[i].Path != filepath.Join(parent, name) {
			t.Fatalf("row %d: %+v / %+v", i, file, system[i])
		}
		if !file.IsDir && (file.Size != 3 || file.ModTime.IsZero() || !file.ModTime.Equal(system[i].ModTime)) {
			t.Fatalf("metadata: %+v", file)
		}
	}
}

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
	files, err := listEntries(t.Context(), true, entries, func(entry os.DirEntry) (os.FileInfo, error) {
		if !entry.IsDir() {
			t.Fatalf("unexpected stat for %s", entry.Name())
		}
		return entry.Info()
	}, func(name string) string { return name })
	if err != nil || len(files) != 1 || files[0].Name != "target" {
		t.Fatalf("unexpected result: %v", files)
	}
}

func TestCanceledListingStopsMetadataReads(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "entry"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entries := make([]os.DirEntry, 100000)
	for i := range entries {
		entries[i] = dir[0]
	}
	reads := 0
	files, err := listEntries(ctx, false, entries, func(entry os.DirEntry) (os.FileInfo, error) {
		reads++
		cancel()
		return entry.Info()
	}, func(name string) string { return name })
	if err != context.Canceled || files != nil || reads != 1 {
		t.Fatalf("err=%v, partial rows=%d, reads=%d", err, len(files), reads)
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
