//go:build unix

package fsops

import (
	"fmt"
	"os"
	"syscall"
)

// DirectoryID returns a filesystem identity for a pinned directory.
func DirectoryID(dir *os.Root) (string, error) {
	return statID(dir.Stat("."))
}

// FileID identifies an opened file on its volume, including across renames.
func FileID(f *os.File) (string, error) {
	return statID(f.Stat())
}

func statID(info os.FileInfo, err error) (string, error) {
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Ino == 0 {
		return "", os.ErrInvalid
	}
	return fmt.Sprintf("%x:%x", stat.Dev, stat.Ino), nil
}
