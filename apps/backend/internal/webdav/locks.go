package webdav

import (
	"path"
	"strings"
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

// NewMemLS starts its token counter at Unix seconds. Two instances created
// in the same second can otherwise accept each other's tokens.
type tokenLocks struct {
	webdav.LockSystem
	prefix string
}

func (l *tokenLocks) Create(now time.Time, details webdav.LockDetails) (string, error) {
	token, err := l.LockSystem.Create(now, details)
	if err != nil {
		return "", err
	}
	return l.prefix + token, nil
}

func (l *tokenLocks) Confirm(now time.Time, src, dst string, conditions ...webdav.Condition) (func(), error) {
	local := make([]webdav.Condition, 0, len(conditions))
	for _, condition := range conditions {
		if token, ok := strings.CutPrefix(condition.Token, l.prefix); ok {
			condition.Token = token
			local = append(local, condition)
		}
	}
	return l.LockSystem.Confirm(now, src, dst, local...)
}

func (l *tokenLocks) Refresh(now time.Time, token string, duration time.Duration) (webdav.LockDetails, error) {
	local, ok := strings.CutPrefix(token, l.prefix)
	if !ok {
		return webdav.LockDetails{}, webdav.ErrNoSuchLock
	}
	return l.LockSystem.Refresh(now, local, duration)
}

func (l *tokenLocks) Unlock(now time.Time, token string) error {
	local, ok := strings.CutPrefix(token, l.prefix)
	if !ok {
		return webdav.ErrNoSuchLock
	}
	return l.LockSystem.Unlock(now, local)
}
