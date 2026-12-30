package space

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/rs/zerolog/log"
	"taeu.kr/cohesion/internal/platform/fsops"
)

const TrashDirectoryName = ".cohesion_trash"

type TrashMode int

const (
	TrashRecursive TrashMode = iota
	TrashFile
	TrashEmptyDirectory
)

// MoveToTrash takes a validated space-relative path and its already opened parent.
func (s *TrashService) MoveToTrash(ctx context.Context, sp *Space, parent *os.Root, relative, username string, mode TrashMode) (*TrashItem, error) {
	return s.moveToTrash(ctx, sp, parent, relative, username, mode, nil)
}

// MoveReviewedFile binds cleanup to the regular file that was reviewed.
func (s *TrashService) MoveReviewedFile(ctx context.Context, sp *Space, parent *os.Root, relative, username string, expected os.FileInfo) (*TrashItem, error) {
	if expected == nil || !expected.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	return s.moveToTrash(ctx, sp, parent, relative, username, TrashFile, expected)
}

func (s *TrashService) moveToTrash(ctx context.Context, sp *Space, parent *os.Root, relative, username string, mode TrashMode, expected os.FileInfo) (*TrashItem, error) {
	local, err := filepath.Localize(relative)
	if err != nil || local == "." {
		return nil, os.ErrPermission
	}
	name := filepath.Base(local)
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if expected != nil && (!os.SameFile(expected, info) || info.Size() != expected.Size() || !info.ModTime().Equal(expected.ModTime())) {
		return nil, os.ErrInvalid
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, os.ErrPermission
	}
	if (mode == TrashFile && info.IsDir()) || (mode == TrashEmptyDirectory && !info.IsDir()) {
		return nil, errors.New("unexpected file type")
	}
	if mode == TrashEmptyDirectory {
		if err := checkEmptyDirectory(parent, name, info); err != nil {
			return nil, err
		}
	}

	trash, err := fsops.OpenDir(sp.SpacePath, filepath.Join(sp.SpacePath, TrashDirectoryName), true)
	if err != nil {
		return nil, err
	}
	defer trash.Close()
	storageName := rand.Text()
	size := info.Size()
	if info.IsDir() {
		size = 0
	}
	// Write the record before changing the source. The list/get lock prevents
	// purge from seeing it until the move is complete. After a restart, an
	// interrupted move's record has no payload and is ignored by the web list.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	item, err := s.createTrashItem(ctx, &CreateTrashItemRequest{
		SpaceID:      sp.ID,
		OriginalPath: relative,
		StoragePath:  TrashDirectoryName + "/" + storageName,
		ItemName:     name,
		IsDir:        info.IsDir(),
		ItemSize:     size,
		DeletedBy:    username,
	})
	if err != nil {
		return nil, fmt.Errorf("record trash item: %w", err)
	}
	moveErr := fsops.RenameRootNoReplace(parent, name, trash, storageName)
	if moveErr == nil {
		// Check again after moving an empty directory in case a child appeared
		// between the original check and the rename.
		moveErr = checkMovedItem(trash, storageName, info, mode)
		if moveErr == nil {
			return item, nil
		}
		if rollback := fsops.RenameRootNoReplace(trash, storageName, parent, name); rollback != nil {
			// Keep the record so the original bytes remain recoverable even if
			// another writer has already recreated the source name.
			log.Error().Err(rollback).Int64("trash_id", item.ID).Msg("could not restore source after failed trash move")
			return item, errors.Join(moveErr, fmt.Errorf("restore source after failed trash move: %w", rollback))
		}
	}
	if cleanup := s.DeleteTrashItem(ctx, item.ID); cleanup != nil {
		moveErr = errors.Join(moveErr, fmt.Errorf("remove unused trash record: %w", cleanup))
	}
	return nil, moveErr
}

func checkMovedItem(parent *os.Root, name string, original os.FileInfo, mode TrashMode) error {
	if mode == TrashEmptyDirectory {
		return checkEmptyDirectory(parent, name, original)
	}
	current, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return os.ErrPermission
	}
	return nil
}

func checkEmptyDirectory(parent *os.Root, name string, original os.FileInfo) error {
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	defer dir.Close()
	f, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return os.ErrPermission
	}
	if _, err = f.Readdirnames(1); err == io.EOF {
		return nil
	}
	if err == nil {
		return syscall.ENOTEMPTY
	}
	return err
}
