//go:build darwin || linux

package fsops

import "golang.org/x/sys/unix"

func makePrivateStagingDir(parent uintptr, name string) error {
	return unix.Mkdirat(int(parent), name, 0700)
}

// POSIX default ACLs are inherited through the staging directory.
func restoreCollectionInheritance(uintptr, string, uintptr, string) error { return nil }
