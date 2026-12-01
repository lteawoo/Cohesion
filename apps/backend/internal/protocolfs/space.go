package protocolfs

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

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
}

type Entry struct {
	*Path
	Space    *space.Space
	index    Index
	service  *space.Service
	writes   *Writes
	relative string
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
	p, err := Resolve(sp.SpacePath, rel)
	if err != nil {
		return nil, err
	}
	return &Entry{Path: p, Space: sp, index: s.Index, service: s.Service, writes: s.Writes, relative: rel}, nil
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
func (e *Entry) Delete(directory, recursive bool) error {
	if e.Name == "." {
		return os.ErrPermission
	}
	unlock := e.service.LockWrites(e.Space.ID, e.Space.ID)
	defer unlock()
	info, err := e.Stat()
	if err != nil {
		return err
	}
	if !recursive && info.IsDir() != directory {
		return errors.New("unexpected file type")
	}
	if info.IsDir() && e.HasActiveWrite() {
		return os.ErrExist
	}
	if recursive {
		err = e.Dir.RemoveAll(e.Name)
	} else {
		err = e.Dir.Remove(e.Name)
	}
	if err == nil {
		e.Changed()
	}
	return err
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
