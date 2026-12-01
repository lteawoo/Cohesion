package fsops

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// RenameNoReplace atomically renames a single entry between open directory handles.
func RenameNoReplace(sourceDir *os.File, sourceName string, destinationDir *os.File, destinationName string) error {
	return rename(sourceDir, sourceName, destinationDir, destinationName, false)
}

// RenameRootNoReplace moves an entry between pinned roots without overwriting.
func RenameRootNoReplace(sourceDir *os.Root, sourceName string, destinationDir *os.Root, destinationName string) error {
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
	return RenameNoReplace(source, sourceName, destination, destinationName)
}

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
