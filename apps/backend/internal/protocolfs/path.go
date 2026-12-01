// Package protocolfs confines network protocol operations to visible entries of a space.
package protocolfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"taeu.kr/cohesion/internal/platform/fsops"
	"taeu.kr/cohesion/internal/space"
)

type Path struct {
	Dir  *os.Root
	Name string
}

func Visible(name string) bool {
	lower := strings.ToLower(name)
	return lower != space.TrashDirectoryName && !strings.HasPrefix(lower, ".cohesion-upload-")
}

// Resolve pins the parent directory and checks each component before descending.
// A directory handle cannot be redirected by a subsequent rename.
func Resolve(spaceRoot, relative string) (*Path, error) {
	if relative == "" || relative == "." {
		dir, err := os.OpenRoot(spaceRoot)
		if err != nil {
			return nil, err
		}
		return &Path{dir, "."}, nil
	}
	local, err := filepath.Localize(relative)
	if err != nil || !filepath.IsLocal(local) {
		return nil, os.ErrPermission
	}
	for _, part := range strings.Split(relative, "/") {
		if !Visible(part) || strings.ContainsRune(part, 0) {
			return nil, os.ErrPermission
		}
	}
	parent := filepath.Join(spaceRoot, filepath.Dir(local))
	dir, err := fsops.OpenDir(spaceRoot, parent, false)
	if err != nil {
		return nil, err
	}
	return &Path{dir, filepath.Base(local)}, nil
}

func (p *Path) Stat() (os.FileInfo, error) {
	info, err := p.Dir.Lstat(p.Name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, os.ErrPermission
	}
	return info, nil
}

func (p *Path) Open(flag int, perm os.FileMode) (*os.File, error) {
	if flag&os.O_CREATE != 0 {
		f, err := p.Dir.OpenFile(p.Name, flag|os.O_EXCL, perm)
		if err == nil || !errors.Is(err, fs.ErrExist) || flag&os.O_EXCL != 0 {
			return f, err
		}
	}
	info, err := p.Stat()
	if err != nil {
		return nil, err
	}
	f, err := p.Dir.OpenFile(p.Name, (flag&^(os.O_CREATE|os.O_TRUNC|os.O_EXCL))|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err == nil && !os.SameFile(info, opened) {
		err = os.ErrPermission
	}
	if err == nil && flag&os.O_TRUNC != 0 {
		err = f.Truncate(0)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (p *Path) rename(to *Path, replace bool) error {
	a, err := p.Dir.Open(".")
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := to.Dir.Open(".")
	if err != nil {
		return err
	}
	defer b.Close()
	if replace {
		return fsops.RenameReplace(a, p.Name, b, to.Name)
	}
	return fsops.RenameNoReplace(a, p.Name, b, to.Name)
}

// File filters directory listings and marks the search index after writable handles close.
type File struct {
	*os.File
	AfterClose func()
}

func (f *File) Close() error {
	err := f.File.Close()
	if f.AfterClose != nil {
		f.AfterClose()
	}
	return err
}
func (f *File) Readdir(count int) ([]os.FileInfo, error) {
	var result []os.FileInfo
	for {
		want := count
		if count > 0 {
			want -= len(result)
		}
		entries, err := f.File.Readdir(want)
		for _, entry := range entries {
			if Visible(entry.Name()) && (entry.IsDir() || entry.Mode().IsRegular()) {
				result = append(result, entry)
			}
		}
		if err != nil || count <= 0 || len(result) == count {
			return result, err
		}
	}
}
func (p *Path) List() ([]os.FileInfo, error) {
	f, err := p.Open(os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dir := File{File: f}
	return dir.Readdir(-1)
}
