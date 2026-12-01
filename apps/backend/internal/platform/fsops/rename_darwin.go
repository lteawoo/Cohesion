package fsops

import "golang.org/x/sys/unix"

func renameNoReplace(src uintptr, from string, dst uintptr, to string) error {
	return unix.RenameatxNp(int(src), from, int(dst), to, unix.RENAME_EXCL)
}
