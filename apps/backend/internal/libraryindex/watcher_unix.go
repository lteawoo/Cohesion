//go:build !windows

package libraryindex

import "path/filepath"

type subtreeWatches struct{}

func (w *catalogWatcher) watchDirectory(root, rel string) {
	if err := w.Add(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
		if watchLimit(err) {
			w.limitErr = err
		}
		w.faults.Store(root, true)
	}
}

func (w *catalogWatcher) pruneSubtreeWatches(_ map[int64]string) {}
