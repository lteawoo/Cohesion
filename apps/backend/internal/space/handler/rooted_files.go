package handler

import (
	"errors"
	"fmt"
	"github.com/rs/zerolog/log"

	"context"
	"os"
	"path/filepath"
	"syscall"
	"taeu.kr/cohesion/internal/platform/fsops"
)

// spaceTree anchors operations at the administrator-selected root. Each child
// directory is opened relative to its parent and checked against its entry.
type spaceTree string

func (tree spaceTree) openDir(path string, create bool) (*os.Root, error) {
	return fsops.OpenDir(string(tree), path, create)
}

func (tree spaceTree) parent(path string) (*os.Root, string, error) {
	if filepath.Clean(path) == filepath.Clean(string(tree)) {
		return nil, "", os.ErrPermission
	}
	dir, err := tree.openDir(filepath.Dir(path), false)
	return dir, filepath.Base(path), err
}

func (tree spaceTree) stat(path string) (os.FileInfo, error) {
	if filepath.Clean(path) == filepath.Clean(string(tree)) {
		return os.Stat(string(tree))
	}
	dir, name, err := tree.parent(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	if err == nil && !info.IsDir() && !info.Mode().IsRegular() {
		return nil, os.ErrPermission
	}
	return info, err
}

func (tree spaceTree) openFile(path string) (*os.File, error) {
	dir, name, err := tree.parent(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrPermission
	}
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		f.Close()
		return nil, os.ErrPermission
	}
	return f, nil
}

func (tree spaceTree) mkdir(path string) error {
	dir, name, err := tree.parent(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Mkdir(name, 0755)
}

func (tree spaceTree) removeAll(path string) error {
	dir, name, err := tree.parent(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.RemoveAll(name)
}

func renameChild(from *os.Root, src string, to *os.Root, dst string) error {
	a, err := from.Open(".")
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := to.Open(".")
	if err != nil {
		return err
	}
	defer b.Close()
	return fsops.RenameNoReplace(a, src, b, dst)
}

func renameBetween(from spaceTree, src string, to spaceTree, dst string, overwrite bool) error {
	a, srcName, err := from.parent(src)
	if err != nil {
		return err
	}
	defer a.Close()
	b, dstName, err := to.parent(dst)
	if err != nil {
		return err
	}
	defer b.Close()
	return publishEntry(a, srcName, b, dstName, overwrite)
}

func privateTempName() (string, error) {
	id, err := generateDownloadTicketToken()
	return uploadStagePrefix + id, err
}

func publishEntry(a *os.Root, src string, b *os.Root, dst string, overwrite bool) error {
	if !overwrite {
		return renameChild(a, src, b, dst)
	}
	backup, err := privateTempName()
	if err != nil {
		return err
	}
	err = renameChild(b, dst, b, backup)
	if errors.Is(err, os.ErrNotExist) {
		return renameChild(a, src, b, dst)
	}
	if err != nil {
		return err
	}
	if err = renameChild(a, src, b, dst); err != nil {
		if restoreErr := renameChild(b, backup, b, dst); restoreErr != nil {
			return fmt.Errorf("restore retained destination backup: %w (publication: %v)", restoreErr, err)
		}
		return err
	}
	if err := b.RemoveAll(backup); err != nil {
		log.Warn().Err(err).Msg("failed to remove replaced file backup")
	}
	return nil
}

func copyEntry(ctx context.Context, tree spaceTree, src string, dest *os.Root, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := tree.stat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		if err = dest.Mkdir(name, 0700); err != nil {
			return err
		}
		target, err := dest.OpenRoot(name)
		if err != nil {
			return err
		}
		defer target.Close()
		dir, err := tree.openDir(src, false)
		if err != nil {
			return err
		}
		defer dir.Close()
		f, err := dir.Open(".")
		if err != nil {
			return err
		}
		defer f.Close()
		children, err := f.ReadDir(-1)
		if err != nil {
			return err
		}
		for _, child := range children {
			if isPrivateFileName(child.Name()) {
				continue
			}
			if err = copyEntry(ctx, tree, filepath.Join(src, child.Name()), target, child.Name()); err != nil {
				return err
			}
		}
		return target.Chmod(".", info.Mode().Perm())
	}
	file, err := tree.openFile(src)
	if err != nil {
		return err
	}
	defer file.Close()
	out, err := dest.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = copyWithContext(ctx, out, file)
	if err == nil {
		err = out.Chmod(info.Mode().Perm())
	}
	return errors.Join(err, out.Close())
}

func copyBetween(ctx context.Context, from spaceTree, src string, to spaceTree, dst string, overwrite bool) error {
	dir, name, err := to.parent(dst)
	if err != nil {
		return err
	}
	defer dir.Close()
	temp, err := privateTempName()
	if err != nil {
		return err
	}
	// The private staging directory gives cleanup exclusive ownership of its contents.
	if err = dir.Mkdir(temp, 0700); err != nil {
		return err
	}
	defer dir.RemoveAll(temp)
	stage, err := dir.OpenRoot(temp)
	if err != nil {
		return err
	}
	defer stage.Close()
	if err = copyEntry(ctx, from, src, stage, "entry"); err != nil {
		return err
	}
	return publishEntry(stage, "entry", dir, name, overwrite)
}

func (tree spaceTree) pathSize(ctx context.Context, path string) (int64, error) {
	var size int64
	err := walkArchive(archiveDownloadSource{Tree: tree, AbsPath: path}, func(entry archiveZipEntry) error {
		if !entry.IsDir {
			size += entry.Size
		}
		return ctx.Err()
	})
	return size, err
}

// The configured spaces can overlap or use different names for the same
// directory. Compare identities along the actual destination ancestry.
func containsDirectory(ancestor os.FileInfo, path string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return true
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return true
	}
	for {
		info, err := os.Stat(resolved)
		if err != nil || os.SameFile(ancestor, info) {
			return true
		}
		parent := filepath.Dir(resolved)
		if parent == resolved {
			return false
		}
		resolved = parent
	}
}
