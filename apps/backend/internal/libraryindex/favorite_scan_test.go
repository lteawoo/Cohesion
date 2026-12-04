package libraryindex

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func favoriteScanFixture(t *testing.T) fixture {
	t.Helper()
	f := setup(t, nil)
	if _, err := f.db.Exec("INSERT INTO users(username,password_hash,nickname) VALUES('reader','x','Reader')"); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestFavoriteScanRemovesDisappearedItemsBeforePathReuse(t *testing.T) {
	f := favoriteScanFixture(t)
	ctx := t.Context()
	f.write("dir/note.txt", "first")
	f.write("keep.txt", "keep")
	f.scan()
	for p, d := range map[string]bool{"dir": true, "dir/note.txt": false, "keep.txt": false} {
		if err := f.PinFavorite(ctx, 1, 1, p, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(f.dir, "dir")); err != nil {
		t.Fatal(err)
	}
	// A regular file in place of a directory also makes its children disappear.
	f.write("dir", "new file")
	f.NotifyPath(1, "dir")
	f.scan()
	if err := os.Remove(filepath.Join(f.dir, "dir")); err != nil {
		t.Fatal(err)
	}
	f.write("dir/note.txt", "unrelated")
	f.Notify(1)
	f.scan()
	pins, err := f.Favorites(ctx, 1, []int64{1})
	if err != nil || len(pins) != 1 || pins[0].Path != "keep.txt" {
		t.Fatalf("reused path resurrected pins: %v %v", pins, err)
	}

	if err := os.Remove(filepath.Join(f.dir, "keep.txt")); err != nil {
		t.Fatal(err)
	}
	f.Notify(1)
	f.scan()
	f.write("keep.txt", "recreated before next favorites request")
	f.Notify(1)
	f.scan()
	pins, err = f.Favorites(ctx, 1, []int64{1})
	if err != nil || len(pins) != 0 {
		t.Fatalf("full scan failed to clear deleted pin: %v %v", pins, err)
	}
}

func TestFavoriteScanWaitsForConcurrentMove(t *testing.T) {
	f := favoriteScanFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	f.write("source.txt", "move")
	f.scan()
	if err := f.PinFavorite(ctx, 1, 1, "source.txt", false); err != nil {
		t.Fatal(err)
	}
	var writes sync.Mutex
	waiting := make(chan struct{})
	f.SetFavoriteWriteLock(func(_, _ int64) func() {
		close(waiting)
		writes.Lock()
		return writes.Unlock
	})
	writes.Lock()
	if err := os.Rename(filepath.Join(f.dir, "source.txt"), filepath.Join(f.dir, "new.txt")); err != nil {
		writes.Unlock()
		t.Fatal(err)
	}
	f.Notify(1)
	finished := make(chan error, 1)
	go func() { finished <- f.reconcile(ctx) }()
	select {
	case <-waiting:
	case <-ctx.Done():
		writes.Unlock()
		t.Fatal("worker did not reach favorite reconciliation")
	}
	// This uses the only database connection while the worker waits on the move.
	err := f.MoveLibraryPaths(ctx, 1, "source.txt", 1, "new.txt", "new.txt")
	writes.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = <-finished; err != nil {
		t.Fatal(err)
	}
	pins, err := f.Favorites(ctx, 1, []int64{1})
	if err != nil || len(pins) != 1 || pins[0].Path != "new.txt" {
		t.Fatalf("moved favorite lost: %v %v", pins, err)
	}
}

func TestFavoriteScanPreservesDisconnectedVolume(t *testing.T) {
	f := favoriteScanFixture(t)
	ctx := t.Context()
	f.write("pinned.txt", "data")
	f.scan()
	if err := f.PinFavorite(ctx, 1, 1, "pinned.txt", false); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(t.TempDir(), "original")
	if err := os.Rename(f.dir, original); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.dir, 0700); err != nil {
		t.Fatal(err)
	}
	f.Notify(1)
	_ = f.reconcile(ctx)
	pins, err := f.Favorites(ctx, 1, []int64{1})
	if err != nil || len(pins) != 1 {
		t.Fatalf("offline scan lost pin: %v %v", pins, err)
	}
}
