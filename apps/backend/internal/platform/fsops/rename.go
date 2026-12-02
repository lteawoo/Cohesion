package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// RenameNoReplace atomically renames a single entry between open directory handles.
func RenameNoReplace(sourceDir *os.File, sourceName string, destinationDir *os.File, destinationName string) error {
	return rename(sourceDir, sourceName, destinationDir, destinationName, false)
}

// RenameRootNoReplace moves an entry between pinned roots without overwriting.
func RenameRootNoReplace(sourceDir *os.Root, sourceName string, destinationDir *os.Root, destinationName string) error {
	return RenameRootEntry(sourceDir, sourceName, destinationDir, destinationName, false)
}

func RenameRootEntry(sourceDir *os.Root, sourceName string, destinationDir *os.Root, destinationName string, replace bool) error {
	source, err := sourceDir.Open(".")
	if err != nil {
		return err
	}
	defer source.Close()
	destination, err := destinationDir.Open(".")
	if err != nil {
		return err
	}
	defer destination.Close()
	return rename(source, sourceName, destination, destinationName, replace)
}

func IsCrossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }

func RenameReplace(sourceDir *os.File, sourceName string, destinationDir *os.File, destinationName string) error {
	return rename(sourceDir, sourceName, destinationDir, destinationName, true)
}

func rename(sourceDir *os.File, sourceName string, destinationDir *os.File, destinationName string, replace bool) error {
	if !validEntryName(sourceName) || !validEntryName(destinationName) {
		return os.ErrInvalid
	}
	err := renameEntry(sourceDir.Fd(), sourceName, destinationDir.Fd(), destinationName, replace)
	runtime.KeepAlive(sourceDir)
	runtime.KeepAlive(destinationDir)
	return err
}

func validEntryName(name string) bool {
	return name != "." && filepath.IsLocal(name) && filepath.Base(name) == name && !strings.ContainsRune(name, 0)
}
