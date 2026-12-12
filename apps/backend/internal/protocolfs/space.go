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
	ScopeID  int64
	Audit    Audit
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
	audit    Audit
}

func (e *Entry) changed(paths ...string) {
	if e.writes != nil && e.writes.quota != nil {
		e.writes.quota.Invalidate(e.Space.ID)
	}
	changed(e.index, e.Space.ID, paths...)
}
func (e *Entry) Close() { e.Dir.Close() }

func (e *Entry) HasActiveWrite() bool {
	return e.writes != nil && e.writes.quota.HasUploadStageWithin(filepath.Join(e.Dir.Name(), e.Name))
}

func (s Spaces) Entry(ctx context.Context, user, virtual string, perm account.Permission) (_ *Entry, result error) {
	name, rel, err := SplitPath(virtual)
	var spaceID int64
	defer func() {
		if errors.Is(result, os.ErrPermission) {
			s.Audit.File(user, "file.access", spaceID, rel, result)
		}
	}()
	if err != nil {
		return nil, err
	}
	sp, err := s.Service.GetSpaceByName(ctx, name)
	if err != nil {
		return nil, os.ErrNotExist
	}
	if sp.SourceKind != "" || (s.ScopeID != 0 && sp.ID != s.ScopeID) {
		return nil, os.ErrNotExist
	}
	spaceID = sp.ID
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
	return &Entry{Path: p, Space: sp, index: s.Index, service: s.Service, writes: s.Writes, trash: s.Trash, relative: rel, username: user, audit: s.Audit}, nil
}

func (e *Entry) Stat() (os.FileInfo, error) {
	info, err := e.Path.Stat()
	e.recordDenial(err)
	return info, err
}

func (e *Entry) Open(flags int, perm os.FileMode) (*os.File, error) {
	f, err := e.Path.Open(flags, perm)
	e.recordDenial(err)
	return f, err
}

func (e *Entry) List() ([]os.FileInfo, error) {
	entries, err := e.Path.List()
	e.recordDenial(err)
	return entries, err
}

func (e *Entry) Mkdir(perm os.FileMode) (result error) {
	defer func() { e.record("file.mkdir", result) }()
	if e.Name == "." {
		return os.ErrPermission
	}
	unlock := e.service.LockWrites(e.Space.ID, e.Space.ID)
	defer unlock()
	if err := e.Dir.Mkdir(e.Name, perm); err != nil {
		return err
	}
	e.changed(e.relative)
	return nil
}
func (e *Entry) MoveToTrash(ctx context.Context, mode space.TrashMode) (result error) {
	defer func() { e.record("file.trash", result) }()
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
	original := FavoritePath(e.Space.SpacePath, e.relative)
	item, err := e.trash.MoveToTrash(ctx, e.Space, e.Dir, e.relative, e.username, mode)
	if item != nil {
		LibraryPathsRemoved(ctx, e.index, e.Space.ID, original)
		e.changed(e.relative)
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

func (e *Entry) RemoveAll() (result error) {
	defer func() { e.record("file.delete", result) }()
	if e.Name == "." {
		return os.ErrPermission
	}
	unlock := e.service.LockWrites(e.Space.ID, e.Space.ID)
	defer unlock()
	if e.HasActiveWrite() {
		return os.ErrExist
	}
	if _, err := e.Path.Stat(); err != nil {
		return err
	}
	original := FavoritePath(e.Space.SpacePath, e.relative)
	if err := e.Dir.RemoveAll(e.Name); err != nil {
		return err
	}
	LibraryPathsRemoved(context.Background(), e.index, e.Space.ID, original)
	e.changed(e.relative)
	return nil
}

type RenamePolicy int

const (
	KeepDestination RenamePolicy = iota
	ReplaceDestination
	ReplaceCollection
)

func (s Spaces) Rename(ctx context.Context, user, from, to string, policy RenamePolicy) (result error) {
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
	action := "file.rename"
	if path.Dir(src.relative) != path.Dir(dst.relative) || s.Audit.Protocol == "webdav" {
		action = "file.move"
	}
	defer func() { s.Audit.file(user, action, src.Space.ID, src.relative, dst.relative, result) }()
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
	srcInfo, err := src.Path.Stat()
	if err != nil {
		return err
	}
	if src.HasActiveWrite() || dst.HasActiveWrite() {
		return os.ErrExist
	}
	finishMove := PrepareLibraryMove(ctx, s.Index, src.Space, src.relative, dst.Space, dst.relative)
	err = src.Path.rename(dst.Path, policy != KeepDestination)
	if err != nil && policy == ReplaceCollection {
		if destInfo, statErr := dst.Path.Stat(); statErr == nil && (srcInfo.IsDir() || destInfo.IsDir()) && !os.SameFile(srcInfo, destInfo) {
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
		finishMove(true)
		src.changed(src.relative, dst.relative)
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
