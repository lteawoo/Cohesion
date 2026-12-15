//go:build !windows

package libraryindex

import "path/filepath"

type subtreeWatches struct{}

func (w *catalogWatcher) watchDirectory(root, rel string) {
	if w.Add(filepath.Join(root, filepath.FromSlash(rel))) != nil {
		w.faults.Store(root, true)
	}
}

func (w *catalogWatcher) pruneSubtreeWatches(_ map[int64]string) {}
