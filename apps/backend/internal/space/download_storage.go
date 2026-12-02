package space

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Evaluating the existing prefix also covers temporarily disconnected space roots.
func canonicalStoragePath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, os.ErrNotExist) {
		return resolved, err
	}
	parent := filepath.Dir(path)
	if parent == path {
		return "", err
	}
	resolved, err = canonicalStoragePath(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolved, filepath.Base(path)), nil
}

func (s *Service) SetDownloadStorage(path string) {
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	s.downloadStorage = path
}

// SetInternalStorageRoots registers protected paths alongside transfer storage.
func (s *Service) SetInternalStorageRoots(paths ...string) {
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	s.internalStorage = slices.Clone(paths)
}

// OverlapsDownloadStorage checks the space path against all internal storage.
func (s *Service) OverlapsDownloadStorage(path string) (bool, error) {
	s.storageMu.RLock()
	defer s.storageMu.RUnlock()
	return overlapsStorage(path, append([]string{s.downloadStorage}, s.internalStorage...))
}

// OverlapsTransferStorage checks only the transfer root. Snapshot publication
// uses it to check other spaces that might expose newly written snapshots.
func (s *Service) OverlapsTransferStorage(path string) (bool, error) {
	s.storageMu.RLock()
	defer s.storageMu.RUnlock()
	return overlapsStorage(path, []string{s.downloadStorage})
}

func overlapsStorage(path string, protected []string) (bool, error) {
	if !slices.ContainsFunc(protected, func(root string) bool { return root != "" }) {
		return false, nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	// Check the configured paths even when the filesystem cannot resolve them.
	for i, root := range protected {
		if root == "" {
			continue
		}
		root, err = filepath.Abs(root)
		if err != nil {
			return false, err
		}
		if pathsOverlap(abs, root) {
			return true, nil
		}
		protected[i] = root
	}
	resolved, err := canonicalStoragePath(abs)
	if err != nil {
		return false, err
	}
	for _, root := range protected {
		if root == "" {
			continue
		}
		actual, err := canonicalStoragePath(root)
		if err != nil {
			return false, err
		}
		if pathsOverlap(resolved, actual) || sameStorageAncestor(resolved, actual) || sameStorageAncestor(actual, resolved) {
			return true, nil
		}
	}
	return false, nil
}

func pathsOverlap(a, b string) bool {
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		if rel, err := filepath.Rel(pair[0], pair[1]); err == nil && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

// Case-insensitive volumes can preserve different spellings of the same path.
func sameStorageAncestor(ancestor, path string) bool {
	if !strings.EqualFold(filepath.VolumeName(ancestor), filepath.VolumeName(path)) {
		return false
	}
	info, err := os.Stat(ancestor)
	if err != nil {
		return false
	}
	for dir := path; ; dir = filepath.Dir(dir) {
		if candidate, err := os.Stat(dir); err == nil && os.SameFile(info, candidate) {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}
