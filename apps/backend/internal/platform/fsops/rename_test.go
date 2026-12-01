package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRenameThroughDirectories(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	a, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := os.Open(to)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	for _, directory := range []bool{false, true} {
		name := "자료 #1.txt"
		if directory {
			name = "디렉터리 #2"
		}
		oldName := filepath.Join(from, name)
		newName := filepath.Join(to, name)
		if directory {
			if err := os.Mkdir(oldName, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(newName, 0755); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.WriteFile(oldName, []byte("source"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(newName, []byte("destination"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := RenameNoReplace(a, name, b, name); !errors.Is(err, os.ErrExist) {
			t.Fatalf("collision (%s): %v", name, err)
		}
		if !directory {
			if data, err := os.ReadFile(newName); err != nil || string(data) != "destination" {
				t.Fatalf("existing content = %q %v", data, err)
			}
		}
		if err := os.Remove(newName); err != nil {
			t.Fatal(err)
		}
		if err := RenameNoReplace(a, name, b, name); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(oldName); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("source still exists: %v", err)
		}
		if _, err := os.Stat(newName); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(from, "source.txt"), []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(to, "destination.txt"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RenameReplace(a, "source.txt", b, "destination.txt"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(to, "destination.txt")); err != nil || string(data) != "new" {
		t.Fatalf("replaced content = %q, %v", data, err)
	}
}
