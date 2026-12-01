package fsops

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// RenameNoReplace atomically renames a single entry between open directory handles.
func RenameNoReplace(sourceDir *os.File, sourceName string, destinationDir *os.File, destinationName string) error {
	for _, name := range []string{sourceName, destinationName} {
		if name == "." || !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsRune(name, 0) {
			return os.ErrInvalid
		}
	}
	err := renameNoReplace(sourceDir.Fd(), sourceName, destinationDir.Fd(), destinationName)
	runtime.KeepAlive(sourceDir)
	runtime.KeepAlive(destinationDir)
	return err
}
