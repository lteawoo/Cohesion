package libraryindex

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestSearchWaitsForWorkerWithoutScanningOrQueuing(t *testing.T) {
	f := setup(t, nil)
	f.write("pending.mkv", "video")
	generation := f.generation
	for range 2 {
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
		_, err := f.Search(ctx, []int64{1}, "pending", 10)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("search without worker: %v", err)
		}
	}
	if status := f.status(); status.Revision != 0 || status.Discovered != 0 || status.Pending != 0 {
		t.Fatalf("search modified catalog or thumbnail queue: %+v", status)
	}
	if f.generation != generation {
		t.Fatalf("search scheduled new work, generation %d", f.generation)
	}

	ctx, stop := context.WithCancel(t.Context())
	var workers sync.WaitGroup
	workers.Go(func() { f.Run(ctx) })
	defer func() { stop(); workers.Wait() }()
	expectSearchHit := func(name string) {
		t.Helper()
		got, err := f.Search(t.Context(), []int64{1}, name, 10)
		if err != nil || len(got) != 1 || got[0].Name != name {
			t.Fatalf("search after publication of %s: %v, %v", name, got, err)
		}
	}
	expectSearchHit("pending.mkv")
	f.write("published.txt", "contents")
	f.NotifyPath(1, "published.txt")
	expectSearchHit("published.txt")
}

func TestSearchWaitCoversCapturedSpaceGenerations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Service{
			requested: map[int64]uint64{0: 3, 1: 4, 2: 5},
			settled:   map[int64]uint64{},
			advanced:  make(chan struct{}),
		}
		done := make(chan error, 1)
		go func() { done <- s.waitForCatalog(t.Context(), []int64{1}) }()
		synctest.Wait()
		s.mu.Lock()
		s.requested[1] = 6
		s.mu.Unlock()
		s.finishScan(2, 5)
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("a different space released the search")
		default:
		}
		start := time.Now()
		s.finishScan(1, 4)
		if err := <-done; err != nil || !time.Now().Equal(start) {
			t.Fatal("search waited for a later write", err)
		}
		if err := s.waitForCatalog(t.Context(), []int64{1}); err != nil || time.Since(start) != searchFreshnessWait {
			t.Fatal("search did not fall back to the committed catalog after the wait limit", err)
		}
	})
}
