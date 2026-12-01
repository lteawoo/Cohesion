package fsops

import (
	"os"
	"runtime"
)

// MakePrivateStagingDir creates a new directory restricted to the service user.
func MakePrivateStagingDir(parent *os.File, name string) error {
	if !validEntryName(name) {
		return os.ErrInvalid
	}
	err := makePrivateStagingDir(parent.Fd(), name)
	runtime.KeepAlive(parent)
	return err
}

// RestoreCollectionInheritance gives a completed staged directory the access
// rules of an empty template created in the final directory.
func RestoreCollectionInheritance(parent *os.File, templateName string, stagedDir *os.File, stagedName string) error {
	if !validEntryName(templateName) || !validEntryName(stagedName) {
		return os.ErrInvalid
	}
	err := restoreCollectionInheritance(parent.Fd(), templateName, stagedDir.Fd(), stagedName)
	runtime.KeepAlive(parent)
	runtime.KeepAlive(stagedDir)
	return err
}
