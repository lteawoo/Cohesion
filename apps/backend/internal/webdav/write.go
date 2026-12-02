package webdav

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/webdav"
	"taeu.kr/cohesion/internal/account"
	"taeu.kr/cohesion/internal/protocolfs"
	"taeu.kr/cohesion/internal/space"
)

// The WebDAV library validates the request and takes its DAV locks. PUT and
// COPY operate on a private destination until the handler reports success.
func serveStagedWrite(w http.ResponseWriter, r *http.Request, base *webdav.Handler, fs *SpaceFS) {
	ops := &stagedFS{SpaceFS: fs, method: r.Method}
	action, target := "file.upload", strings.TrimPrefix(r.URL.Path, base.Prefix)
	if r.Method == "COPY" {
		action = "file.copy"
		destination, err := url.Parse(r.Header.Get("Destination"))
		if err == nil && strings.HasPrefix(destination.Path, base.Prefix+"/") && (destination.Host == "" || destination.Host == r.Host) {
			src := protocolfs.NormalizePath(strings.TrimPrefix(r.URL.Path, base.Prefix))
			ops.destination = protocolfs.NormalizePath(strings.TrimPrefix(destination.Path, base.Prefix))
			target = ops.destination
			if containsPath(src, ops.destination) || containsPath(ops.destination, src) {
				fs.record(r.Context(), action, target, os.ErrPermission)
				http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}
		}
	}
	locks := &publishLocks{LockSystem: base.LockSystem}
	defer locks.release()
	handler := *base
	handler.FileSystem = ops
	handler.LockSystem = locks
	var davErr error
	handler.Logger = func(_ *http.Request, err error) { davErr = err }
	response := &writeResponse{ResponseWriter: w}
	handler.ServeHTTP(response, r)

	var publishErr error
	if ops.stage != nil {
		if davErr == nil && response.status >= 200 && response.status < 300 {
			publishErr = ops.finish()
		} else {
			ops.stage.Abort()
		}
	}
	var quota *space.QuotaExceededError
	switch {
	case errors.As(davErr, &quota) || errors.As(publishErr, &quota):
		response.fail(http.StatusInsufficientStorage)
	case errors.Is(davErr, errors.ErrUnsupported), errors.Is(publishErr, errors.ErrUnsupported):
		response.fail(http.StatusForbidden)
	case errors.Is(publishErr, os.ErrExist), errors.Is(publishErr, os.ErrNotExist):
		response.fail(http.StatusConflict)
	case errors.Is(publishErr, os.ErrPermission):
		response.fail(http.StatusForbidden)
	case publishErr != nil:
		response.fail(http.StatusInternalServerError)
	}
	result := errors.Join(davErr, publishErr)
	base.Logger(r, result)
	switch {
	case response.status == http.StatusForbidden || response.status == http.StatusUnauthorized:
		result = os.ErrPermission
	case response.status >= 400 && result == nil:
		result = errors.New(http.StatusText(response.status))
	}
	fs.record(r.Context(), action, target, result)
	w.WriteHeader(response.status)
	if response.body.Len() != 0 {
		_, _ = w.Write(response.body.Bytes())
	}
}

func containsPath(parent, candidate string) bool {
	return parent == candidate || strings.HasPrefix(candidate, strings.TrimSuffix(parent, "/")+"/")
}

type writeResponse struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (r *writeResponse) WriteHeader(status int) { r.status = status }
func (r *writeResponse) Write(data []byte) (int, error) {
	return r.body.Write(data)
}
func (r *writeResponse) fail(status int) {
	r.Header().Del("ETag")
	r.status = status
	r.body.Reset()
	r.body.WriteString(webdav.StatusText(status))
}

// x/net releases these locks before writing its response. Hold them until the
// filesystem transaction has published or rolled back.
type publishLocks struct {
	webdav.LockSystem
	releases []func()
}

func (l *publishLocks) Confirm(now time.Time, name0, name1 string, conditions ...webdav.Condition) (func(), error) {
	release, err := l.LockSystem.Confirm(now, name0, name1, conditions...)
	if err != nil {
		return nil, err
	}
	l.releases = append(l.releases, release)
	return func() {}, nil
}
func (l *publishLocks) Unlock(now time.Time, token string) error {
	l.releases = append(l.releases, func() { _ = l.LockSystem.Unlock(now, token) })
	return nil
}
func (l *publishLocks) release() {
	for _, release := range l.releases {
		release()
	}
}

type copyDirectory struct {
	relative string
	mode     os.FileMode
}

type stagedFS struct {
	*SpaceFS
	method      string
	destination string
	stage       *protocolfs.StagedWrite
	dirs        []copyDirectory
}

func (s *stagedFS) prepare(ctx context.Context, name string) error {
	e, err := s.entry(ctx, name, account.PermissionWrite)
	if err != nil {
		return err
	}
	defer e.Close()
	s.stage, err = e.Stage(ctx)
	return err
}

func (s *stagedFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		return s.SpaceFS.OpenFile(ctx, name, flag, perm)
	}
	if s.method == http.MethodPut {
		if err := s.prepare(ctx, name); err != nil {
			return nil, err
		}
		return s.stage.Open(flag, perm)
	}
	relative, err := s.relative(name)
	if err != nil {
		return nil, err
	}
	return s.stage.Create(relative, perm)
}

func (s *stagedFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	if s.method != "COPY" {
		return s.SpaceFS.Stat(ctx, name)
	}
	if protocolfs.NormalizePath(name) != s.destination {
		// COPY builds each descendant of the private tree from scratch.
		return nil, os.ErrNotExist
	}
	if err := s.prepare(ctx, name); err != nil {
		return nil, err
	}
	if original := s.stage.Original(); original != nil {
		return original, nil
	}
	return nil, os.ErrNotExist
}

func (s *stagedFS) RemoveAll(_ context.Context, name string) error {
	// COPY's pre-delete only affects the private replacement. The original
	// remains visible until publication, and its size offsets the new tree.
	_, err := s.relative(name)
	return err
}

func (s *stagedFS) Mkdir(_ context.Context, name string, perm os.FileMode) error {
	relative, err := s.relative(name)
	if err != nil {
		return err
	}
	if err := s.stage.Mkdir(relative, perm); err != nil {
		return err
	}
	s.dirs = append(s.dirs, copyDirectory{relative, perm})
	return nil
}

func (s *stagedFS) relative(name string) (string, error) {
	name = protocolfs.NormalizePath(name)
	if s.stage == nil || !containsPath(s.destination, name) {
		return "", fs.ErrPermission
	}
	if name == s.destination {
		return ".", nil
	}
	return filepath.Localize(strings.TrimPrefix(name, s.destination+"/"))
}

func (s *stagedFS) finish() error {
	for i := len(s.dirs) - 1; i >= 0; i-- {
		dir := s.dirs[i]
		if err := s.stage.Chmod(dir.relative, dir.mode); err != nil {
			s.stage.Abort()
			return err
		}
	}
	return s.stage.Finish()
}
