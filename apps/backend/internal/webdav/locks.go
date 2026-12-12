package webdav

import (
	"path"
	"time"

	"golang.org/x/net/webdav"
	"taeu.kr/cohesion/internal/protocolfs"
)

type scopedLocks struct {
	webdav.LockSystem
	name string
}

func (l scopedLocks) relative(name string) (string, error) {
	if name == "" {
		return "", nil
	}
	sp, rel, err := protocolfs.SplitPath(name)
	if err != nil || sp != l.name {
		return "", webdav.ErrConfirmationFailed
	}
	return "/" + rel, nil
}

func (l scopedLocks) Create(now time.Time, details webdav.LockDetails) (string, error) {
	root, err := l.relative(details.Root)
	if err != nil {
		return "", webdav.ErrLocked
	}
	details.Root = root
	return l.LockSystem.Create(now, details)
}

func (l scopedLocks) Confirm(now time.Time, src, dst string, conditions ...webdav.Condition) (func(), error) {
	a, err := l.relative(src)
	if err != nil {
		return nil, err
	}
	b, err := l.relative(dst)
	if err != nil {
		return nil, err
	}
	return l.LockSystem.Confirm(now, a, b, conditions...)
}

func (l scopedLocks) Refresh(now time.Time, token string, duration time.Duration) (webdav.LockDetails, error) {
	details, err := l.LockSystem.Refresh(now, token, duration)
	if err == nil {
		details.Root = path.Join("/", l.name, details.Root)
	}
	return details, err
}
