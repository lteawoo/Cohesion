package fsops

import "golang.org/x/sys/unix"

func renameEntry(src uintptr, from string, dst uintptr, to string, replace bool) error {
	if replace {
		return unix.Renameat(int(src), from, int(dst), to)
	}
	return unix.RenameatxNp(int(src), from, int(dst), to, unix.RENAME_EXCL)
}
