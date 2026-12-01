package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// OpenDir returns a pinned directory beneath root, rejecting child symlinks.
func OpenDir(root, path string, create bool) (*os.Root, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, os.ErrPermission
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	if rel == "." {
		return dir, nil
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		info, err := dir.Lstat(part)
		if create && errors.Is(err, os.ErrNotExist) {
			if err = dir.Mkdir(part, 0755); err != nil && !errors.Is(err, os.ErrExist) {
				dir.Close()
				return nil, err
			}
			info, err = dir.Lstat(part)
		}
		if err != nil {
			dir.Close()
			return nil, err
		}
		if !info.IsDir() {
			dir.Close()
			return nil, os.ErrPermission
		}
		next, err := dir.OpenRoot(part)
		dir.Close()
		if err != nil {
			return nil, err
		}
		opened, err := next.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			next.Close()
			return nil, os.ErrPermission
		}
		dir = next
	}
	return dir, nil
}
