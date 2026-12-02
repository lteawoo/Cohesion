package space

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOverlapsDownloadStorageResolvesBothSidesOfSymlinks(t *testing.T) {
	base := t.TempDir()
	private := filepath.Join(base, "private")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(private, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink unavailable: %v", err)
		}
		t.Fatal(err)
	}
	s := NewService(nil)
	for _, tc := range []struct{ protected, candidate string }{
		{private, alias},
		{alias, private},
		{alias, filepath.Join(private, "missing", "nested")},
		{filepath.Join(private, "missing"), filepath.Join(alias, "missing")},
	} {
		s.SetInternalStorageRoots(tc.protected)
		if overlap, err := s.OverlapsDownloadStorage(tc.candidate); err != nil || !overlap {
			t.Errorf("%s must overlap %s: %t, %v", tc.candidate, tc.protected, overlap, err)
		}
	}
	s.SetInternalStorageRoots(private)
	if overlap, err := s.OverlapsDownloadStorage(private + "-public"); err != nil || overlap {
		t.Fatalf("sibling whose name shares the prefix must stay available: %t, %v", overlap, err)
	}
}
