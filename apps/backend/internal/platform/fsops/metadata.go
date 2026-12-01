package fsops

import (
	"errors"
	"fmt"
	"os"
	"runtime"
)

var errStagingACL = fmt.Errorf("directory access rules are incompatible with staging: %w", errors.ErrUnsupported)

// CheckStagingParent rejects access rules that may be lost through the extra
// directory level or prevent cleanup. Call before creating a staging entry.
func CheckStagingParent(parent *os.File) error {
	err := checkStagingParent(parent.Fd())
	runtime.KeepAlive(parent)
	return err
}

// PreserveFileMetadata applies the original file's access and user metadata to
// a private staged replacement. An error leaves the original file untouched.
func PreserveFileMetadata(sourceDir *os.File, sourceName string, stagedDir *os.File, stagedName string) error {
	return copyFileMetadata(sourceDir, sourceName, stagedDir, stagedName, true)
}

// CopyNewFileMetadata applies the metadata a new file would inherit from its
// parent. The source is an empty template created in the final directory.
func CopyNewFileMetadata(sourceDir *os.File, sourceName string, stagedDir *os.File, stagedName string) error {
	return copyFileMetadata(sourceDir, sourceName, stagedDir, stagedName, false)
}

func copyFileMetadata(sourceDir *os.File, sourceName string, stagedDir *os.File, stagedName string, requireWritable bool) error {
	if !validEntryName(sourceName) || !validEntryName(stagedName) {
		return os.ErrInvalid
	}
	err := preserveFileMetadata(sourceDir.Fd(), sourceName, stagedDir.Fd(), stagedName, requireWritable)
	runtime.KeepAlive(sourceDir)
	runtime.KeepAlive(stagedDir)
	return err
}
