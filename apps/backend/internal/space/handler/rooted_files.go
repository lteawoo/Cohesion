package handler

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/rs/zerolog/log"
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
	info, err := tree.lstat(path)
	if err == nil && !info.IsDir() && !info.Mode().IsRegular() {
		return nil, os.ErrPermission
	}
	return info, err
}

func (tree spaceTree) lstat(path string) (os.FileInfo, error) {
	if filepath.Clean(path) == filepath.Clean(string(tree)) {
		return os.Stat(string(tree))
	}
	dir, name, err := tree.parent(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.Lstat(name)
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
	return fsops.RenameRootNoReplace(from, src, to, dst)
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

var errMoveSourceRetained = errors.New("destination published, but source removal did not complete")

func (h *Handler) moveBetween(ctx context.Context, from spaceTree, src string, to spaceTree, dst string, overwrite bool) error {
	source, name, err := from.parent(src)
	if err != nil {
		return err
	}
	defer source.Close()
	destination, target, err := to.parent(dst)
	if err != nil {
		return err
	}
	defer destination.Close()

	rename := h.moveRename
	if rename == nil {
		rename = fsops.RenameRootEntry
	}
	err = rename(source, name, destination, target, overwrite)
	if err != nil && overwrite && !fsops.IsCrossDevice(err) {
		// Native replace cannot overwrite a nonempty directory.
		err = publishEntry(source, name, destination, target, true)
	}
	if !fsops.IsCrossDevice(err) {
		return err
	}

	snapshot := make(map[string]os.FileInfo)
	checkSource := func() error {
		for relative, original := range snapshot {
			current, err := source.Lstat(relative)
			if err != nil || !os.SameFile(original, current) || original.Mode() != current.Mode() ||
				original.Size() != current.Size() || !original.ModTime().Equal(current.ModTime()) {
				return errors.New("move source changed while copying")
			}
		}
		return nil
	}
	err = withCopyStage(destination, func(stage *os.Root) error {
		if err := copyRootEntry(ctx, source, name, stage, "entry", snapshot, name); err != nil {
			return err
		}
		if err := checkSource(); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return publishEntry(stage, "entry", destination, target, overwrite)
	})
	if err != nil {
		return err
	}
	if err = checkSource(); err == nil {
		err = source.RemoveAll(name)
	}
	if err != nil {
		return errors.Join(errMoveSourceRetained, err)
	}
	return nil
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

func copyRootEntry(ctx context.Context, source *os.Root, src string, dest *os.Root, name string, snapshot map[string]os.FileInfo, relative string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := source.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return os.ErrPermission
	}
	if snapshot != nil {
		snapshot[relative] = info
	}
	if info.IsDir() {
		dir, err := source.OpenRoot(src)
		if err != nil {
			return err
		}
		defer dir.Close()
		if opened, err := dir.Stat("."); err != nil || !os.SameFile(info, opened) {
			return os.ErrPermission
		}
		if err = dest.Mkdir(name, 0700); err != nil {
			return err
		}
		target, err := dest.OpenRoot(name)
		if err != nil {
			return err
		}
		defer target.Close()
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
			if snapshot == nil && isPrivateFileName(child.Name()) {
				continue
			}
			if err = copyRootEntry(ctx, dir, child.Name(), target, child.Name(), snapshot, filepath.Join(relative, child.Name())); err != nil {
				return err
			}
		}
		return target.Chmod(".", info.Mode().Perm())
	}
	file, err := source.OpenFile(src, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return os.ErrPermission
	}
	out, err := dest.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = copyWithContext(ctx, out, file)
	if err == nil {
		err = out.Chmod(info.Mode().Perm())
	}
	if err == nil && snapshot != nil {
		err = out.Sync()
	}
	return errors.Join(err, out.Close())
}

func copyBetween(ctx context.Context, from spaceTree, src string, to spaceTree, dst string, overwrite bool) error {
	sourceName := filepath.Base(src)
	sourceParent := filepath.Dir(src)
	if filepath.Clean(src) == filepath.Clean(string(from)) {
		sourceName, sourceParent = ".", src
	}
	source, err := from.openDir(sourceParent, false)
	if err != nil {
		return err
	}
	defer source.Close()
	dir, name, err := to.parent(dst)
	if err != nil {
		return err
	}
	defer dir.Close()
	return withCopyStage(dir, func(stage *os.Root) error {
		if err := copyRootEntry(ctx, source, sourceName, stage, "entry", nil, ""); err != nil {
			return err
		}
		return publishEntry(stage, "entry", dir, name, overwrite)
	})
}

func withCopyStage(dir *os.Root, apply func(*os.Root) error) error {
	temp, err := privateTempName()
	if err != nil {
		return err
	}
	// The private staging directory gives cleanup exclusive ownership of its contents.
	if err = dir.Mkdir(temp, 0700); err != nil {
		return err
	}
	defer func() {
		if err := dir.RemoveAll(temp); err != nil {
			log.Warn().Err(err).Msg("failed to clean up copy stage")
		}
	}()
	stage, err := dir.OpenRoot(temp)
	if err != nil {
		return err
	}
	defer stage.Close()
	if err := apply(stage); err != nil {
		// The private copy may contain read-only directories.
		walkErr := fs.WalkDir(stage.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.IsDir() {
				return err
			}
			return stage.Chmod(filepath.FromSlash(path), 0700)
		})
		return errors.Join(err, walkErr)
	}
	return nil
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
