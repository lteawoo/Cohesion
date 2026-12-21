package handler

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"taeu.kr/cohesion/internal/browse"
)

func TestListingBatchIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var batches listingBatches
		var reads atomic.Int32
		read := func(ctx context.Context) ([]browse.FileInfo, error) {
			reads.Add(1)
			time.Sleep(20 * time.Millisecond)
			return []browse.FileInfo{{Name: "a"}}, nil
		}
		key := listingKey{1, 2, "/space", "docs"}
		start := func(k listingKey) {
			go func() {
				rows, err := batches.list(t.Context(), k, read)
				if err != nil || len(rows) != 1 || rows[0].Name != "a" {
					t.Errorf("unexpected result %v %v", rows, err)
				}
			}()
		}
		for range 8 {
			start(key)
		}
		synctest.Wait()
		time.Sleep(6 * time.Millisecond)
		synctest.Wait()
		if reads.Load() != 1 {
			t.Fatalf("8 requests started %d reads", reads.Load())
		}
		start(key)
		start(listingKey{2, 2, "/space", "docs"})
		start(listingKey{1, 3, "/space", "docs"})
		start(listingKey{1, 2, "/other", "docs"})
		start(listingKey{1, 2, "/space", "else"})
		time.Sleep(40 * time.Millisecond)
		synctest.Wait()
		if reads.Load() != 6 || len(batches.pending) != 0 {
			t.Fatalf("reads %d pending %d", reads.Load(), len(batches.pending))
		}
	})
}

func TestListingBatchCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var batches listingBatches
		key := listingKey{1, 2, "/space", "docs"}
		var reads, stopped atomic.Int32
		read := func(ctx context.Context) ([]browse.FileInfo, error) {
			reads.Add(1)
			<-ctx.Done()
			stopped.Add(1)
			return nil, ctx.Err()
		}
		start := func() context.CancelFunc {
			ctx, cancel := context.WithCancel(t.Context())
			go func() {
				if _, err := batches.list(ctx, key, read); !errors.Is(err, context.Canceled) {
					t.Errorf("cancel: %v", err)
				}
			}()
			synctest.Wait()
			return cancel
		}
		cancel := start()
		cancel()
		synctest.Wait()
		time.Sleep(10 * time.Millisecond)
		if reads.Load() != 0 || len(batches.pending) != 0 {
			t.Fatal("cancelled batch started")
		}
		first, second := start(), start()
		time.Sleep(10 * time.Millisecond)
		first()
		synctest.Wait()
		if reads.Load() != 1 || stopped.Load() != 0 {
			t.Fatal("lost shared read")
		}
		second()
		synctest.Wait()
		if stopped.Load() != 1 {
			t.Fatal("read still active")
		}
	})
}
