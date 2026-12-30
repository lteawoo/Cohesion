//go:build unix

package handler

import (
	"os"
	"syscall"
)

func multipleLinks(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Nlink > 1
}

// Mounted roots can expose the same inode through more than one path.
func distinctCopies(copies []*storageFile) []*storageFile {
	seen := make(map[[2]uint64]bool, len(copies))
	unique := copies[:0]
	for _, f := range copies {
		st, ok := f.info.Sys().(*syscall.Stat_t)
		if !ok {
			f.Keep = true
			continue
		}
		key := [2]uint64{uint64(st.Dev), uint64(st.Ino)}
		if seen[key] {
			f.Keep = true
			continue
		}
		seen[key] = true
		unique = append(unique, f)
	}
	return unique
}
