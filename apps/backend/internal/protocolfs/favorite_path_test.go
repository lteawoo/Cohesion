package protocolfs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveSpacePathFavoriteSpelling(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "Folder"), 0700); err != nil {
		t.Fatal(err)
	}
	paths := []string{"Folder/Mixed.txt"}
	if err := os.WriteFile(filepath.Join(root, paths[0]), []byte("mixed"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := "folder/MIXED.TXT"
	if _, err := os.Stat(filepath.Join(root, alias)); err == nil {
		if got := FavoritePath(root, alias); got != paths[0] {
			t.Fatalf("aliased pin path %q, want %q", got, paths[0])
		}
	} else if errors.Is(err, os.ErrNotExist) {
		for _, p := range []string{"Folder/mixed.txt", "Folder/MIXED.TXT"} {
			if err := os.WriteFile(filepath.Join(root, p), []byte(p), 0600); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, p)
		}
	} else {
		t.Fatal(err)
	}
	for _, rel := range paths {
		if got := FavoritePath(root, rel); got != rel {
			t.Fatalf("pin path %q, want %q", got, rel)
		}
	}
}
