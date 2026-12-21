package browse

import (
	"context"
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
)

type listingEntries struct {
	batches [][]os.DirEntry
	count   int
}

// Each ReadDir batch is owned by this listing. Keep visible entries in place
// and release filtered references without copying the whole directory.
func (l *listingEntries) add(batch []os.DirEntry, directoriesOnly bool) {
	batch = slices.DeleteFunc(batch, func(e os.DirEntry) bool {
		return strings.HasPrefix(e.Name(), ".") || directoriesOnly && !e.IsDir()
	})
	if len(batch) > 0 {
		l.batches = append(l.batches, batch)
		l.count += len(batch)
	}
}

// Bound extra filesystem work across concurrent listings. When busy, the
// caller processes its own batches without waiting for a worker.
var metadataSlots = make(chan struct{}, min(3, runtime.GOMAXPROCS(0)-1))

func (l *listingEntries) files(ctx context.Context, stat func(os.DirEntry) (os.FileInfo, error), entryPath func(string) string) ([]FileInfo, error) {
	rows := make([]FileInfo, l.count)
	fill := func(entries []os.DirEntry, out []FileInfo) {
		for i, entry := range entries {
			if ctx.Err() != nil {
				return
			}
			row := FileInfo{Name: entry.Name(), Path: entryPath(entry.Name()), IsDir: entry.IsDir()}
			if info, err := stat(entry); err == nil {
				row.Size = info.Size()
				row.ModTime = info.ModTime()
			}
			out[i] = row
		}
	}
	var workers sync.WaitGroup
	offset := 0
	for i, batch := range l.batches {
		if ctx.Err() != nil {
			break
		}
		out := rows[offset : offset+len(batch)]
		offset += len(batch)
		if l.count >= 4096 && len(batch) >= 256 && i < len(l.batches)-1 {
			select {
			case metadataSlots <- struct{}{}:
				workers.Go(func() {
					defer func() { <-metadataSlots }()
					fill(batch, out)
				})
				continue
			default:
			}
		}
		fill(batch, out)
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sort.Sort(byDirectoryAndName(rows))
	return rows, nil
}
