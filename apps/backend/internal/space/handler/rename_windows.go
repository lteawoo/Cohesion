package handler

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func renameNoReplace(source, destination string) error {
	// On Windows syscall.Rename uses MoveFileW, which requires a free destination.
	from, err := moveFilePath(source)
	if err != nil {
		return err
	}
	to, err := moveFilePath(destination)
	if err != nil {
		return err
	}
	err = syscall.Rename(from, to)
	if err == syscall.ERROR_ACCESS_DENIED {
		// Some filesystems report a directory collision as access denied.
		if _, statErr := os.Lstat(to); statErr == nil {
			return os.ErrExist
		}
	}
	return err
}

// MoveFileW needs extended paths when the Windows long-path policy is disabled.
func moveFilePath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil || len(abs) < 248 || strings.HasPrefix(abs, `\\?\`) || strings.HasPrefix(abs, `\\.\`) {
		return abs, err
	}
	if strings.HasPrefix(abs, `\\`) {
		return `\\?\UNC\` + abs[2:], nil
	}
	return `\\?\` + abs, nil
}
