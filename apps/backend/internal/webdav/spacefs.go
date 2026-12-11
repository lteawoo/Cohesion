package webdav

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"golang.org/x/net/webdav"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

// SpaceFS는 WebDAV FileSystem 인터페이스를 구현하여
// 루트에서 모든 Space를 가상 디렉토리로 노출한다.
type SpaceFS struct {
	protocolfs.Spaces
	scope   string
	scopeID int64
}

func NewSpaceFS(spaceService *space.Service, accountService *account.Service) webdav.FileSystem {
	return &SpaceFS{Spaces: protocolfs.Spaces{
		Service: spaceService, Accounts: accountService,
		Writes: protocolfs.NewWrites(space.NewQuotaService(spaceService), nil),
	}}
}

func (sfs *SpaceFS) entry(ctx context.Context, name string, permission account.Permission) (*protocolfs.Entry, error) {
	sp, _, _ := protocolfs.SplitPath(name)
	if sp == "" || (sfs.scope != "" && sp != sfs.scope) {
		return nil, sfs.deny(ctx, name)
	}
	username, ok := UsernameFromContext(ctx)
	if !ok {
		return nil, os.ErrPermission
	}
	return sfs.Spaces.Entry(ctx, username, name, permission)
}

func (sfs *SpaceFS) record(ctx context.Context, action, name string, err error) {
	actor, _ := UsernameFromContext(ctx)
	_, relative, _ := protocolfs.SplitPath(name)
	sfs.Audit.File(actor, action, sfs.scopeID, relative, err)
}

func (sfs *SpaceFS) deny(ctx context.Context, name string) error {
	sfs.record(ctx, "file.access", name, os.ErrPermission)
	return os.ErrPermission
}

func (sfs *SpaceFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	e, err := sfs.entry(ctx, name, account.PermissionWrite)
	if err != nil {
		return err
	}
	defer e.Close()
	return e.Mkdir(perm)
}
func (sfs *SpaceFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	write := flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0
	sp, _, _ := protocolfs.SplitPath(name)
	if sp == "" {
		if write || sfs.scope != "" {
			return nil, sfs.deny(ctx, name)
		}
		return &spaceRootDir{spaceService: sfs.Spaces.Service, accountService: sfs.Accounts, ctx: ctx}, nil
	}
	required := account.PermissionRead
	if write {
		required = account.PermissionWrite
	}
	e, err := sfs.entry(ctx, name, required)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	if write {
		return e.OpenWrite(ctx, flag, perm)
	}
	file, err := e.Open(flag, perm)
	if err != nil {
		return nil, err
	}
	wrapped := &protocolfs.File{File: file}
	if e.Name == "." {
		return &spaceNamedFile{File: wrapped, name: sp}, nil
	}
	return wrapped, nil
}

const overwriteMoveKey contextKey = "webdav-overwrite-move"
const trashDeleteKey contextKey = "webdav-trash-delete"

func (sfs *SpaceFS) RemoveAll(ctx context.Context, name string) error {
	e, err := sfs.entry(ctx, name, account.PermissionWrite)
	if err != nil {
		return err
	}
	defer e.Close()
	if overwrite, _ := ctx.Value(overwriteMoveKey).(bool); overwrite {
		// x/net/webdav asks for a destination DELETE before MOVE. The following
		// Rename must atomically replace it so a failed or repeated MOVE preserves it.
		if e.Name == "." {
			return sfs.deny(ctx, name)
		}
		return nil
	}
	if explicit, _ := ctx.Value(trashDeleteKey).(bool); explicit {
		return e.MoveToTrash(ctx, space.TrashRecursive)
	}
	return e.RemoveAll()
}
func (sfs *SpaceFS) Rename(ctx context.Context, from, to string) error {
	src, _, _ := protocolfs.SplitPath(from)
	dst, _, _ := protocolfs.SplitPath(to)
	if src == "" || src != dst || (sfs.scope != "" && src != sfs.scope) {
		return sfs.deny(ctx, from)
	}
	user, ok := UsernameFromContext(ctx)
	if !ok {
		return os.ErrPermission
	}
	overwrite, _ := ctx.Value(overwriteMoveKey).(bool)
	policy := protocolfs.KeepDestination
	if overwrite {
		policy = protocolfs.ReplaceCollection
	}
	return sfs.Spaces.Rename(ctx, user, from, to, policy)
}
func (sfs *SpaceFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	sp, _, _ := protocolfs.SplitPath(name)
	if sp == "" {
		if sfs.scope != "" {
			return nil, sfs.deny(ctx, name)
		}
		return &virtualDirInfo{name: "/", modTime: time.Now()}, nil
	}
	e, err := sfs.entry(ctx, name, account.PermissionRead)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	fi, err := e.Stat()
	if err != nil {
		return nil, err
	}
	if e.Name == "." {
		return &virtualDirInfo{name: sp, modTime: fi.ModTime()}, nil
	}
	return fi, nil
}

// --- 가상 루트 디렉토리 (Space 목록을 반환하는 File) ---

type spaceRootDir struct {
	spaceService   *space.Service
	accountService *account.Service
	ctx            context.Context
	entries        []os.FileInfo
	pos            int
}

func (d *spaceRootDir) Read([]byte) (int, error) {
	return 0, fmt.Errorf("cannot read directory")
}

func (d *spaceRootDir) Write([]byte) (int, error) {
	return 0, os.ErrPermission
}

func (d *spaceRootDir) Seek(int64, int) (int64, error) {
	return 0, nil
}

func (d *spaceRootDir) Close() error {
	return nil
}

func (d *spaceRootDir) Stat() (fs.FileInfo, error) {
	return &virtualDirInfo{name: "/", modTime: time.Now()}, nil
}

func (d *spaceRootDir) Readdir(count int) ([]fs.FileInfo, error) {
	if d.entries == nil {
		username, ok := UsernameFromContext(d.ctx)
		if !ok {
			return nil, os.ErrPermission
		}

		spaces, err := d.spaceService.GetLocalSpaces(d.ctx)
		if err != nil {
			return nil, err
		}

		d.entries = make([]os.FileInfo, 0, len(spaces))
		for _, sp := range spaces {
			allowed, err := protocolfs.Allowed(d.ctx, d.accountService, username, sp.ID, account.PermissionRead)
			if err != nil {
				return nil, err
			}
			if !allowed {
				continue
			}

			d.entries = append(d.entries, &virtualDirInfo{
				name:    sp.SpaceName,
				modTime: sp.CreatedAt,
			})
		}
	}

	if count <= 0 {
		entries := d.entries[d.pos:]
		d.pos = len(d.entries)
		return entries, nil
	}

	end := d.pos + count
	if end > len(d.entries) {
		end = len(d.entries)
	}
	entries := d.entries[d.pos:end]
	d.pos = end

	if d.pos >= len(d.entries) {
		if len(entries) == 0 {
			return entries, io.EOF
		}
	}
	return entries, nil
}

// --- Space 이름으로 표시되는 파일 래퍼 ---

type spaceNamedFile struct {
	*protocolfs.File
	name string
}

func (f *spaceNamedFile) Write([]byte) (int, error) {
	return 0, os.ErrPermission
}

func (f *spaceNamedFile) Stat() (fs.FileInfo, error) {
	fi, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return &virtualDirInfo{name: f.name, modTime: fi.ModTime()}, nil
}

// --- 가상 디렉토리 FileInfo ---

type virtualDirInfo struct {
	name    string
	modTime time.Time
}

func (i *virtualDirInfo) Name() string       { return i.name }
func (i *virtualDirInfo) Size() int64        { return 0 }
func (i *virtualDirInfo) Mode() fs.FileMode  { return os.ModeDir | 0555 }
func (i *virtualDirInfo) ModTime() time.Time { return i.modTime }
func (i *virtualDirInfo) IsDir() bool        { return true }
func (i *virtualDirInfo) Sys() interface{}   { return nil }
