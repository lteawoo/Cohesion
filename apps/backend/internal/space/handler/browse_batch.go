package handler

import (
	"context"
	"sync"
	"time"

	"taeu.kr/cohesion/internal/browse"
)

type listingBatches struct {
	mu      sync.Mutex
	pending map[listingKey]*listingBatch
}

type listingBatch struct {
	waiting int
	cancel  context.CancelFunc
	done    chan struct{}
	files   []browse.FileInfo
	err     error
}

// Join only before reading starts. A refresh after a write must never
// inherit a read that could have observed the directory before the write.
func (b *listingBatches) list(ctx context.Context, key listingKey, read func(context.Context) ([]browse.FileInfo, error)) ([]browse.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	batch := b.pending[key]
	if batch == nil {
		if b.pending == nil {
			b.pending = make(map[listingKey]*listingBatch)
		}
		shared, cancel := context.WithCancel(context.Background())
		batch = &listingBatch{cancel: cancel, done: make(chan struct{})}
		b.pending[key] = batch
		time.AfterFunc(5*time.Millisecond, func() {
			b.mu.Lock()
			if b.pending[key] != batch {
				b.mu.Unlock()
				return
			}
			delete(b.pending, key)
			b.mu.Unlock()
			defer cancel()
			batch.files, batch.err = read(shared)
			close(batch.done)
		})
	}
	batch.waiting++
	b.mu.Unlock()

	select {
	case <-ctx.Done():
		b.mu.Lock()
		batch.waiting--
		if batch.waiting == 0 {
			if b.pending[key] == batch {
				delete(b.pending, key)
			}
			batch.cancel()
		}
		b.mu.Unlock()
		return nil, ctx.Err()
	case <-batch.done:
		return batch.files, batch.err
	}
}
