package fsops

import (
	"errors"
	"sync"

	"golang.org/x/sys/unix"
)

var renameFallbackMu sync.Mutex

func renameEntry(src uintptr, from string, dst uintptr, to string, replace bool) error {
	if replace {
		return unix.Renameat(int(src), from, int(dst), to)
	}
	return renameNoReplace(int(src), from, int(dst), to, unix.Renameat2)
}

func renameNoReplace(src int, from string, dst int, to string, renameat2 func(int, string, int, string, uint) error) error {
	err := renameat2(src, from, dst, to, unix.RENAME_NOREPLACE)
	if !errors.Is(err, unix.EINVAL) && !errors.Is(err, unix.ENOSYS) {
		return err
	}

	renameFallbackMu.Lock()
	defer renameFallbackMu.Unlock()
	var info unix.Stat_t
	if err := unix.Fstatat(src, from, &info, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if info.Mode&unix.S_IFMT == unix.S_IFREG {
		err := unix.Linkat(src, from, dst, to, 0)
		if err == nil {
			if err := unix.Unlinkat(src, from, 0); err != nil {
				return errors.Join(err, unix.Unlinkat(dst, to, 0))
			}
			return nil
		}
		if !errors.Is(err, unix.EOPNOTSUPP) && !errors.Is(err, unix.ENOSYS) && !errors.Is(err, unix.EINVAL) &&
			!errors.Is(err, unix.EPERM) && !errors.Is(err, unix.EMLINK) {
			return err
		}
	}

	// Directories and filesystems without hard links need the legacy rename.
	// Serialize the check and rename against other fallbacks in this process.
	if err := unix.Fstatat(dst, to, &info, unix.AT_SYMLINK_NOFOLLOW); err == nil {
		return unix.EEXIST
	} else if !errors.Is(err, unix.ENOENT) {
		return err
	}
	return unix.Renameat(src, from, dst, to)
}
