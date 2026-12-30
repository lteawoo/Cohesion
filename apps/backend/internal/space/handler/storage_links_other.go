//go:build !unix

package handler

import "os"

// Other platforms compare opened identities with os.SameFile during grouping.
func multipleLinks(os.FileInfo) bool { return false }

func distinctCopies(copies []*storageFile) []*storageFile {
	unique := copies[:0]
next:
	for _, f := range copies {
		for _, other := range unique {
			if os.SameFile(f.info, other.info) {
				f.Keep = true
				continue next
			}
		}
		unique = append(unique, f)
	}
	return unique
}
