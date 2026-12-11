package ftp

import (
	"context"
	"errors"
	"os"
	"path"
	"time"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

type spaceDriver struct {
	spaces   protocolfs.Spaces
	username string
	ctx      context.Context
}

type uploadFile struct{ *protocolfs.WriteFile }

func ftpWriteError(err error) error {
	var quota *space.QuotaExceededError
	if errors.As(err, &quota) {
		return ftpserver.ErrStorageExceeded
	}
	return err
}

func (f *uploadFile) Write(data []byte) (int, error) {
	n, err := f.WriteFile.Write(data)
	return n, ftpWriteError(err)
}

func (f *uploadFile) Close() error { return ftpWriteError(f.WriteFile.Close()) }

func (d *spaceDriver) entry(name string, permission account.Permission) (*protocolfs.Entry, error) {
	return d.spaces.Entry(context.Background(), d.username, protocolfs.NormalizePath(name), permission)
}

func (d *spaceDriver) Stat(name string) (os.FileInfo, error) {
	if protocolfs.NormalizePath(name) == "/" {
		return &staticDirInfo{name: "/", modTime: time.Now()}, nil
	}
	e, err := d.entry(name, account.PermissionRead)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	info, err := e.Stat()
	if err != nil {
		return nil, err
	}
	if e.Name == "." {
		return &staticDirInfo{name: e.Space.SpaceName, modTime: info.ModTime()}, nil
	}
	return info, nil
}

func (d *spaceDriver) ReadDir(name string) ([]os.FileInfo, error) {
	if protocolfs.NormalizePath(name) == "/" {
		ctx := context.Background()
		spaces, err := d.spaces.Service.GetLocalSpaces(ctx)
		if err != nil {
			return nil, err
		}
		var list []os.FileInfo
		for _, sp := range spaces {
			visible, err := protocolfs.Allowed(ctx, d.spaces.Accounts, d.username, sp.ID, account.PermissionRead)
			if err != nil {
				return nil, err
			}
			if visible {
				list = append(list, &staticDirInfo{name: sp.SpaceName, modTime: sp.CreatedAt})
			}
		}
		return list, nil
	}
	e, err := d.entry(name, account.PermissionRead)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	return e.List()
}
func (d *spaceDriver) OpenFile(name string, flags int, perm os.FileMode) (afero.File, error) {
	required := account.PermissionRead
	if flags&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
		required = account.PermissionWrite
	}
	e, err := d.entry(name, required)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	if required == account.PermissionWrite {
		file, err := e.OpenWrite(d.ctx, flags, perm&0644)
		if err != nil {
			return nil, ftpWriteError(err)
		}
		return &uploadFile{file}, nil
	}
	file, err := e.Open(flags, perm&0644)
	if err != nil {
		return nil, err
	}
	return &protocolfs.File{File: file}, nil
}
func (d *spaceDriver) Open(name string) (afero.File, error) { return d.OpenFile(name, os.O_RDONLY, 0) }
func (d *spaceDriver) Create(name string) (afero.File, error) {
	return d.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
}

func (d *spaceDriver) Rename(from, to string) error {
	return d.spaces.Rename(context.Background(), d.username, from, to, protocolfs.KeepDestination)
}
func (d *spaceDriver) Mkdir(name string, perm os.FileMode) error {
	e, err := d.entry(name, account.PermissionWrite)
	if err != nil {
		return err
	}
	defer e.Close()
	return e.Mkdir(perm & 0755)
}
func (d *spaceDriver) MkdirAll(name string, perm os.FileMode) error {
	if info, err := d.Stat(name); err == nil {
		if !info.IsDir() {
			return os.ErrExist
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := d.MkdirAll(path.Dir(protocolfs.NormalizePath(name)), perm); err != nil {
		return err
	}
	return d.Mkdir(name, perm)
}
func (d *spaceDriver) remove(name string, mode space.TrashMode) error {
	e, err := d.entry(name, account.PermissionWrite)
	if err != nil {
		return err
	}
	defer e.Close()
	return e.MoveToTrash(context.Background(), mode)
}
func (d *spaceDriver) Remove(name string) error                   { return d.remove(name, space.TrashFile) }
func (d *spaceDriver) RemoveDir(name string) error                { return d.remove(name, space.TrashEmptyDirectory) }
func (d *spaceDriver) Name() string                               { return "Cohesion" }
func (d *spaceDriver) RemoveAll(string) error                     { return errors.ErrUnsupported }
func (d *spaceDriver) Chmod(string, os.FileMode) error            { return errors.ErrUnsupported }
func (d *spaceDriver) Chown(string, int, int) error               { return errors.ErrUnsupported }
func (d *spaceDriver) Chtimes(string, time.Time, time.Time) error { return errors.ErrUnsupported }

type staticDirInfo struct {
	name    string
	modTime time.Time
}

func (i *staticDirInfo) Name() string       { return i.name }
func (i *staticDirInfo) Size() int64        { return 0 }
func (i *staticDirInfo) Mode() os.FileMode  { return os.ModeDir | 0755 }
func (i *staticDirInfo) ModTime() time.Time { return i.modTime }
func (i *staticDirInfo) IsDir() bool        { return true }
func (i *staticDirInfo) Sys() interface{}   { return nil }
