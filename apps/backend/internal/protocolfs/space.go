package protocolfs

import (
	"context"
	"errors"
	"os"
	"path"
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
}

type Entry struct {
	*Path
	Space *space.Space
	index Index
}

func (e *Entry) Changed() { Changed(e.index, e.Space.ID) }
func (e *Entry) Close()   { e.Dir.Close() }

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
	return &Entry{p, sp, s.Index}, nil
}

func (e *Entry) Mkdir(perm os.FileMode) error {
	if e.Name == "." {
		return os.ErrPermission
	}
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
	info, err := e.Stat()
	if err != nil {
		return err
	}
	if !recursive && info.IsDir() != directory {
		return errors.New("unexpected file type")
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
	srcInfo, err := src.Stat()
	if err != nil {
		return err
	}
	if policy == ReplaceCollection {
		fromName, toName := strings.ToLower(NormalizePath(from)), strings.ToLower(NormalizePath(to))
		if fromName == toName || strings.HasPrefix(fromName, toName+"/") || strings.HasPrefix(toName, fromName+"/") {
			return os.ErrInvalid
		}
	}
	err = src.Path.rename(dst.Path, policy != KeepDestination)
	if err != nil && policy == ReplaceCollection {
		if destInfo, statErr := dst.Stat(); statErr == nil && (srcInfo.IsDir() || destInfo.IsDir()) && !os.SameFile(srcInfo, destInfo) {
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
