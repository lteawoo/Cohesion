package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestRenameNoReplaceFallback(t *testing.T) {
	for _, unsupported := range []error{unix.EINVAL, unix.ENOSYS} {
		t.Run(unsupported.Error(), func(t *testing.T) {
			root := t.TempDir()
			dir, err := os.Open(root)
			if err != nil {
				t.Fatal(err)
			}
			defer dir.Close()
			rename := func(from, to string) error {
				return renameNoReplace(int(dir.Fd()), from, int(dir.Fd()), to, func(_ int, _ string, _ int, _ string, flags uint) error {
					if flags != unix.RENAME_NOREPLACE {
						t.Fatalf("unexpected rename flags %v", flags)
					}
					return unsupported
				})
			}
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(os.Mkdir(filepath.Join(root, "from-dir"), 0700))
			check(os.Mkdir(filepath.Join(root, "to-dir"), 0700))
			check(os.WriteFile(filepath.Join(root, "from-dir", "child"), []byte("nested"), 0600))
			check(os.WriteFile(filepath.Join(root, "from-file"), []byte("source"), 0600))
			check(os.WriteFile(filepath.Join(root, "to-file"), []byte("existing"), 0600))
			for _, kind := range []string{"file", "dir"} {
				from, to := "from-"+kind, "to-"+kind
				if err := rename(from, to); !errors.Is(err, os.ErrExist) {
					t.Fatalf("expected %s collision, got %v", kind, err)
				}
				if kind == "file" {
					data, err := os.ReadFile(filepath.Join(root, to))
					check(err)
					if string(data) != "existing" {
						t.Fatalf("overwrote existing file: %q", data)
					}
				}
				check(os.Remove(filepath.Join(root, to)))
				check(rename(from, to))
				if _, err := os.Lstat(filepath.Join(root, from)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("source %s remains: %v", from, err)
				}
				target := filepath.Join(root, to)
				expected := "source"
				if kind == "dir" {
					target, expected = filepath.Join(target, "child"), "nested"
				}
				data, err := os.ReadFile(target)
				check(err)
				if string(data) != expected {
					t.Fatalf("moved content = %q, want %q", data, expected)
				}
			}
		})
	}
}
