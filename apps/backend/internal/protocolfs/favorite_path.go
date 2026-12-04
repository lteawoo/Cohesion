package protocolfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// FavoritePath produces the database key using the actual directory entries' spelling.
// A client can reach the same file using another case or Unicode normalization on some volumes.
func FavoritePath(root, relative string) string {
	if relative == "" || relative == "." || !fs.ValidPath(relative) {
		return relative
	}
	if p, err := Resolve(root, relative); err == nil {
		defer p.Dir.Close()
		if file, err := p.Open(os.O_RDONLY, 0); err == nil {
			defer file.Close()
			if full := favoriteHandlePath(file); full != "" {
				parts := strings.Split(filepath.ToSlash(full), "/")
				depth := 1 + strings.Count(relative, "/")
				if len(parts) >= depth {
					actual := strings.Join(parts[len(parts)-depth:], "/")
					if sameSpelling(actual, relative) {
						return actual
					}
				}
			}
		} else if errors.Is(err, os.ErrNotExist) {
			return relative
		}
	}
	// For a handle without a reported path (e.g. a Linux host without procfs),
	// inspect only the named ancestor directories. Never recurse into the space.
	parts := strings.Split(relative, "/")
	for i, part := range parts {
		p, err := Resolve(root, strings.Join(parts[:i+1], "/"))
		if err != nil {
			break
		}
		parts[i] = favoriteEntryName(p, part)
		p.Dir.Close()
	}
	return strings.Join(parts, "/")
}

func sameSpelling(a, b string) bool {
	return strings.EqualFold(norm.NFC.String(a), norm.NFC.String(b))
}

func favoriteEntryName(p *Path, requested string) string {
	want, err := p.Stat()
	if err != nil {
		return requested
	}
	f, err := p.Dir.Open(".")
	if err != nil {
		return requested
	}
	defer f.Close()
	match := requested
	for {
		names, err := f.Readdirnames(128)
		for _, name := range names {
			if name == requested {
				return requested
			}
			if sameSpelling(name, requested) {
				info, statErr := p.Dir.Lstat(name)
				if statErr == nil && os.SameFile(want, info) {
					match = name
				}
			}
		}
		if err != nil {
			return match
		}
	}
}
