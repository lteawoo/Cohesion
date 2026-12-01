package sftp

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"time"

	pkgsftp "github.com/pkg/sftp"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

type spaceHandlers struct {
	protocolfs.Spaces
	username string
}

func (h *spaceHandlers) Fileread(req *pkgsftp.Request) (io.ReaderAt, error) {
	e, err := h.Entry(req.Context(), h.username, req.Filepath, account.PermissionRead)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	if e.Name == "." {
		return nil, os.ErrPermission
	}
	f, err := e.Open(os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && info.IsDir() {
		err = errors.New("not a file")
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

type writableFile struct {
	*protocolfs.File
	appendMode bool
}

func (f *writableFile) WriteAt(data []byte, offset int64) (int, error) {
	if f.appendMode {
		return f.Write(data)
	}
	return f.File.WriteAt(data, offset)
}

func (h *spaceHandlers) Filewrite(req *pkgsftp.Request) (io.WriterAt, error) {
	return h.openWritable(req)
}
func (h *spaceHandlers) OpenFile(req *pkgsftp.Request) (pkgsftp.WriterAtReaderAt, error) {
	return h.openWritable(req)
}
func (h *spaceHandlers) openWritable(req *pkgsftp.Request) (*writableFile, error) {
	e, err := h.Entry(req.Context(), h.username, req.Filepath, account.PermissionWrite)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	if e.Name == "." {
		return nil, os.ErrPermission
	}
	pf := req.Pflags()
	flags := os.O_WRONLY
	if pf.Read {
		allowed, err := protocolfs.Allowed(req.Context(), h.Accounts, h.username, e.Space.ID, account.PermissionRead)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, os.ErrPermission
		}
		flags = os.O_RDWR
	}
	if pf.Creat {
		flags |= os.O_CREATE
	}
	if pf.Trunc {
		flags |= os.O_TRUNC
	}
	if pf.Excl {
		flags |= os.O_EXCL
	}
	if pf.Append {
		flags |= os.O_APPEND
	}
	file, err := e.Open(flags, 0644)
	if err != nil {
		return nil, err
	}
	return &writableFile{&protocolfs.File{File: file, AfterClose: e.Changed}, pf.Append}, nil
}

func (h *spaceHandlers) PosixRename(req *pkgsftp.Request) error {
	return h.Rename(req.Context(), h.username, req.Filepath, req.Target, protocolfs.ReplaceDestination)
}
func (h *spaceHandlers) Filecmd(req *pkgsftp.Request) error {
	if req.Method == "Rename" {
		return h.Rename(req.Context(), h.username, req.Filepath, req.Target, protocolfs.KeepDestination)
	}
	e, err := h.Entry(req.Context(), h.username, req.Filepath, account.PermissionWrite)
	if err != nil {
		return err
	}
	defer e.Close()
	switch req.Method {
	case "Mkdir":
		return e.Mkdir(0755)
	case "Remove":
		return e.MoveToTrash(req.Context(), space.TrashFile)
	case "Rmdir":
		return e.MoveToTrash(req.Context(), space.TrashEmptyDirectory)
	case "Setstat":
		return setAttributes(e, req)
	case "Link", "Symlink":
		return os.ErrPermission
	default:
		return pkgsftp.ErrSSHFxOpUnsupported
	}
}

func setAttributes(e *protocolfs.Entry, req *pkgsftp.Request) error {
	if e.Name == "." {
		return os.ErrPermission
	}
	flags := req.AttrFlags()
	// Ownership and access modes are managed by the host.
	if flags.UidGid || flags.Permissions || flags.Acmodtime || !flags.Size {
		return pkgsftp.ErrSSHFxOpUnsupported
	}
	attrs := req.Attributes()
	if attrs == nil || attrs.Size > math.MaxInt64 {
		return os.ErrInvalid
	}
	file, err := e.Open(os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	err = file.Truncate(int64(attrs.Size))
	closeErr := file.Close()
	if err == nil {
		e.Changed()
	}
	return errors.Join(err, closeErr)
}

func (h *spaceHandlers) Filelist(req *pkgsftp.Request) (pkgsftp.ListerAt, error) {
	clean := protocolfs.NormalizePath(req.Filepath)
	if clean == "/" {
		switch req.Method {
		case "List":
			entries, err := h.listAccessibleSpaces()
			return &fileInfoLister{entries}, err
		case "Stat":
			return &fileInfoLister{[]os.FileInfo{newVirtualDirInfo("/", time.Now())}}, nil
		default:
			return nil, pkgsftp.ErrSSHFxOpUnsupported
		}
	}
	e, err := h.Entry(req.Context(), h.username, clean, account.PermissionRead)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	switch req.Method {
	case "List":
		entries, err := e.List()
		if err != nil {
			return nil, err
		}
		return &fileInfoLister{entries}, nil
	case "Stat":
		info, err := e.Stat()
		if err != nil {
			return nil, err
		}
		if e.Name == "." {
			info = &namedFileInfo{info, e.Space.SpaceName}
		}
		return &fileInfoLister{[]os.FileInfo{info}}, nil
	case "Readlink":
		return nil, os.ErrPermission
	default:
		return nil, pkgsftp.ErrSSHFxOpUnsupported
	}
}

func (h *spaceHandlers) listAccessibleSpaces() ([]os.FileInfo, error) {
	spaces, err := h.Spaces.Service.GetAllSpaces(context.Background())
	if err != nil {
		return nil, err
	}

	entries := make([]os.FileInfo, 0, len(spaces))
	for _, sp := range spaces {
		allowed, err := protocolfs.Allowed(context.Background(), h.Accounts, h.username, sp.ID, account.PermissionRead)
		if err != nil {
			return nil, err
		}
		if !allowed {
			continue
		}

		modTime := time.Now()
		if stat, err := os.Stat(sp.SpacePath); err == nil {
			modTime = stat.ModTime()
		}
		entries = append(entries, newVirtualDirInfo(sp.SpaceName, modTime))
	}

	return entries, nil
}

type fileInfoLister struct {
	entries []os.FileInfo
}

func (l *fileInfoLister) ListAt(target []os.FileInfo, offset int64) (int, error) {
	if offset >= int64(len(l.entries)) {
		return 0, io.EOF
	}

	n := copy(target, l.entries[offset:])
	if int(offset)+n >= len(l.entries) {
		return n, io.EOF
	}

	return n, nil
}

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

type namedFileInfo struct {
	os.FileInfo
	name string
}

func (n *namedFileInfo) Name() string {
	return n.name
}

func newVirtualDirInfo(name string, modTime time.Time) os.FileInfo {
	return &staticDirInfo{name: name, modTime: modTime}
}
