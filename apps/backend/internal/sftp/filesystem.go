package sftp

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"sync"
	"time"

	pkgsftp "github.com/pkg/sftp"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

type spaceHandlers struct {
	protocolfs.Spaces
	username string
	mu       sync.Mutex
	handles  map[string]map[io.Closer]*protocolfs.WriteFile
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
	return &readableFile{File: f, onClose: h.trackHandle(req.Filepath, f, nil)}, nil
}

type readableFile struct {
	*os.File
	onClose func()
}

func (f *readableFile) Close() error {
	defer f.onClose()
	return f.File.Close()
}

type writableFile struct {
	*protocolfs.WriteFile
	onClose func()
}

func (f *writableFile) Close() error {
	defer f.onClose()
	return f.WriteFile.Close()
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
	file, err := e.OpenWrite(req.Context(), flags, 0644)
	if err != nil {
		return nil, err
	}
	return &writableFile{WriteFile: file, onClose: h.trackHandle(req.Filepath, file, file)}, nil
}

func (h *spaceHandlers) trackHandle(path string, key io.Closer, writer *protocolfs.WriteFile) func() {
	path = protocolfs.NormalizePath(path)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.handles == nil {
		h.handles = make(map[string]map[io.Closer]*protocolfs.WriteFile)
	}
	if h.handles[path] == nil {
		h.handles[path] = make(map[io.Closer]*protocolfs.WriteFile)
	}
	h.handles[path][key] = writer
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.handles[path], key)
		if len(h.handles[path]) == 0 {
			delete(h.handles, path)
		}
	}
}

func (h *spaceHandlers) writerForHandle(req *pkgsftp.Request) (*protocolfs.WriteFile, error) {
	// The library synthesizes handle-based metadata requests without a
	// request context. Ordinary STAT and SETSTAT carry a cancellable context.
	if req.Context().Done() != nil {
		return nil, nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	handles := h.handles[protocolfs.NormalizePath(req.Filepath)]
	for _, writer := range handles {
		if writer != nil {
			// The synthetic request does not identify which handle sent
			// it. Path operations and direct handle I/O remain available.
			if len(handles) > 1 {
				return nil, pkgsftp.ErrSSHFxOpUnsupported
			}
			return writer, nil
		}
	}
	return nil, nil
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
		writer, err := h.writerForHandle(req)
		if err != nil {
			return err
		}
		return setAttributes(e, req, writer)
	case "Link", "Symlink":
		return os.ErrPermission
	default:
		return pkgsftp.ErrSSHFxOpUnsupported
	}
}

func setAttributes(e *protocolfs.Entry, req *pkgsftp.Request, writer *protocolfs.WriteFile) error {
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
	if writer != nil {
		return writer.Truncate(int64(attrs.Size))
	}
	file, err := e.OpenWrite(req.Context(), os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	err = file.Truncate(int64(attrs.Size))
	return errors.Join(err, file.Close())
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
		var info os.FileInfo
		writer, err := h.writerForHandle(req)
		if err != nil {
			return nil, err
		}
		if writer != nil {
			info, err = writer.Stat()
		} else {
			info, err = e.Stat()
		}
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
