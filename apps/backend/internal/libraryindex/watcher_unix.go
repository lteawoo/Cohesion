//go:build !windows

package libraryindex

import "path/filepath"

type subtreeWatches struct{}

func (w *catalogWatcher) watchDirectory(root, rel string) {
	_ = w.Add(filepath.Join(root, filepath.FromSlash(rel)))
}

func (w *catalogWatcher) pruneSubtreeWatches(_ map[int64]string) {}
