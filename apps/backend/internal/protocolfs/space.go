package protocolfs

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/rs/zerolog/log"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/space"
)

// Spaces is shared by the protocol adapters. Every operation resolves the current
// membership and role rather than caching permissions for the lifetime of a session.
type Spaces struct {
	Service  *space.Service
	Accounts *account.Service
	Index    Index
	Writes   *Writes
	Trash    *space.TrashService
}

type Entry struct {
	*Path
	Space    *space.Space
	index    Index
	service  *space.Service
	writes   *Writes
	trash    *space.TrashService
	relative string
	username string
}

func (e *Entry) Changed() {
	if e.writes != nil && e.writes.quota != nil {
		e.writes.quota.Invalidate(e.Space.ID)
	}
	Changed(e.index, e.Space.ID)
}
func (e *Entry) Close() { e.Dir.Close() }

func (e *Entry) HasActiveWrite() bool {
	return e.writes != nil && e.writes.quota.HasUploadStageWithin(filepath.Join(e.Dir.Name(), e.Name))
}

func (s Spaces) Entry(ctx context.Context, user, virtual string, perm account.Permission) (*Entry, error) {
	name, rel, err := SplitPath(virtual)
	if err != nil {
		return nil, err
	}
	sp, err := s.Service.GetSpaceByName(ctx, name)
	if err != nil {
		return nil, os.ErrNotExist
	}
	allowed, err := Allowed(ctx, s.Accounts, user, sp.ID, perm)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, os.ErrPermission
	}
	overlap, err := s.Service.OverlapsDownloadStorage(filepath.Join(sp.SpacePath, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	if overlap {
		return nil, os.ErrPermission
	}
	p, err := Resolve(sp.SpacePath, rel)
	if err != nil {
		return nil, err
	}
	return &Entry{Path: p, Space: sp, index: s.Index, service: s.Service, writes: s.Writes, trash: s.Trash, relative: rel, username: user}, nil
}

func (e *Entry) Mkdir(perm os.FileMode) error {
	if e.Name == "." {
		return os.ErrPermission
	}
	unlock := e.service.LockWrites(e.Space.ID, e.Space.ID)
	defer unlock()
	if err := e.Dir.Mkdir(e.Name, perm); err != nil {
		return err
	}
	e.Changed()
	return nil
}
func (e *Entry) MoveToTrash(ctx context.Context, mode space.TrashMode) error {
	if e.Name == "." {
		return os.ErrPermission
	}
	unlock := e.service.LockWrites(e.Space.ID, e.Space.ID)
	defer unlock()
	if err := checkPinnedParent(e); err != nil {
		return err
	}
	if e.HasActiveWrite() {
		return os.ErrExist
	}
	if e.trash == nil {
		return errors.New("trash service is unavailable")
	}
	item, err := e.trash.MoveToTrash(ctx, e.Space, e.Dir, e.relative, e.username, mode)
	if item != nil {
		e.Changed()
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, os.ErrNotExist):
		return os.ErrNotExist
	case errors.Is(err, os.ErrPermission):
		return os.ErrPermission
	case errors.Is(err, syscall.ENOTEMPTY):
		return syscall.ENOTEMPTY
	default:
		log.Warn().Err(err).Int64("space_id", e.Space.ID).Msg("could not move item to trash")
		return errors.New("could not move item to trash")
	}
}

func (e *Entry) RemoveAll() error {
	if e.Name == "." {
		return os.ErrPermission
	}
	unlock := e.service.LockWrites(e.Space.ID, e.Space.ID)
	defer unlock()
	if e.HasActiveWrite() {
		return os.ErrExist
	}
	if _, err := e.Stat(); err != nil {
		return err
	}
	if err := e.Dir.RemoveAll(e.Name); err != nil {
		return err
	}
	e.Changed()
	return nil
}

type RenamePolicy int

const (
	KeepDestination RenamePolicy = iota
	ReplaceDestination
	ReplaceCollection
)

func (s Spaces) Rename(ctx context.Context, user, from, to string, policy RenamePolicy) error {
	src, err := s.Entry(ctx, user, from, account.PermissionWrite)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := s.Entry(ctx, user, to, account.PermissionWrite)
	if err != nil {
		return err
	}
	defer dst.Close()
	if src.Space.ID != dst.Space.ID || src.Name == "." || dst.Name == "." {
		return os.ErrPermission
	}
	unlock := s.Service.LockWrites(src.Space.ID, dst.Space.ID)
	defer unlock()
	if err := checkPinnedParent(src); err != nil {
		return err
	}
	if err := checkPinnedParent(dst); err != nil {
		return err
	}
	srcInfo, err := src.Stat()
	if err != nil {
		return err
	}
	if src.HasActiveWrite() || dst.HasActiveWrite() {
		return os.ErrExist
	}
	err = src.Path.rename(dst.Path, policy != KeepDestination)
	if err != nil && policy == ReplaceCollection {
		if destInfo, statErr := dst.Stat(); statErr == nil && (srcInfo.IsDir() || destInfo.IsDir()) && !os.SameFile(srcInfo, destInfo) {
			if err := rejectEnclosingDirectory(src.Space.SpacePath, from, destInfo); err != nil {
				return err
			}
			if err := rejectEnclosingDirectory(src.Space.SpacePath, to, srcInfo); err != nil {
				return err
			}
			err = replaceCollection(src.Path, dst.Path)
		}
	}
	if err == nil {
		src.Changed()
	}
	return err
}

func NormalizePath(virtual string) string {
	return path.Clean("/" + strings.ReplaceAll(virtual, "\\", "/"))
}

func SplitPath(virtual string) (string, string, error) {
	name, rel, _ := strings.Cut(strings.TrimPrefix(NormalizePath(virtual), "/"), "/")
	if name == "" {
		return "", "", os.ErrPermission
	}
	return name, rel, nil
}
