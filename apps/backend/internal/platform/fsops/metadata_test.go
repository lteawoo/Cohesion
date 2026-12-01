//go:build darwin || linux || windows

package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRenameThroughDirectoriesPreservesFileMetadata(t *testing.T) {
	source, staged := metadataTestDirectories(t)
	writeMetadataTestFile(t, source.Name(), "original", "old")
	writeMetadataTestFile(t, staged.Name(), "payload", "new bytes")
	if err := PreserveFileMetadata(source, "original", staged, "payload"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(source.Name(), "original")); err != nil || string(data) != "old" {
		t.Fatalf("original before replacement = %q, %v", data, err)
	}
	if err := RenameReplace(staged, "payload", source, "original"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(source.Name(), "original")); err != nil || string(data) != "new bytes" {
		t.Fatalf("original after replacement = %q, %v", data, err)
	}
}

func TestRenameThroughDirectoriesRejectsHardLinkedDestination(t *testing.T) {
	source, staged := metadataTestDirectories(t)
	original := writeMetadataTestFile(t, source.Name(), "original", "old")
	writeMetadataTestFile(t, staged.Name(), "payload", "new bytes")
	alias := filepath.Join(source.Name(), "alias")
	if err := os.Link(original, alias); err != nil {
		t.Fatal(err)
	}
	if err := PreserveFileMetadata(source, "original", staged, "payload"); !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("hard linked original returned %v", err)
	}
	got, err := os.ReadFile(alias)
	if err != nil || string(got) != "old" {
		t.Fatalf("hard link after failure = %q, %v", got, err)
	}
}

func metadataTestDirectories(t *testing.T) (source, staged *os.File) {
	t.Helper()
	open := func(path string) *os.File {
		dir, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = dir.Close() })
		return dir
	}
	return open(t.TempDir()), open(t.TempDir())
}

func writeMetadataTestFile(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
