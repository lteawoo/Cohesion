package space

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type lifecycleStore struct {
	Storer
	current Space
	fail    bool
}

func (s *lifecycleStore) GetByID(_ context.Context, id int64) (*Space, error) {
	if s.current.ID != id {
		return nil, errors.New("not found")
	}
	return &s.current, nil
}
func (s *lifecycleStore) Delete(_ context.Context, id int64) error {
	if s.fail {
		return errors.New("delete failed")
	}
	s.current.ID = 0
	return nil
}
func retained(m *sync.Map) int {
	n := 0
	m.Range(func(_, _ any) bool { n++; return true })
	return n
}
func TestSpaceResourceLifetime(t *testing.T) {
	store := &lifecycleStore{current: Space{SpacePath: t.TempDir()}}
	svc := NewService(store)
	q := NewQuotaService(svc)
	for id := int64(1); id <= 10000; id++ {
		store.current.ID = id
		unlock := svc.LockWrites(id, id)
		if _, err := q.GetSpaceUsage(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		if id == 1 {
			store.fail = true
			if svc.DeleteSpace(t.Context(), id) == nil || retained(&svc.usageCache) != 1 {
				t.Fatal("failed deletion lost usage")
			}
			store.fail = false
		}
		if err := svc.DeleteSpace(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		unlock()
	}
	if n := len(svc.writeLocks.entries); n != 0 {
		t.Errorf("idle write locks = %d", n)
	}
	if n := len(svc.publicationLocks.entries); n != 0 {
		t.Errorf("idle publication locks = %d", n)
	}
	if n := retained(&svc.usageCache); n != 0 {
		t.Errorf("deleted usage entries = %d", n)
	}
}

func TestOppositeSpaceWrites(t *testing.T) {
	s := NewService(nil)
	var wg sync.WaitGroup
	count := 0
	for i := range 16 {
		wg.Go(func() {
			for range 500 {
				unlock := s.LockWrites(int64(i%2+1), int64(2-i%2))
				count++
				unlock()
			}
		})
	}
	wg.Wait()
	if count != 8000 {
		t.Fatal(count)
	}
}

func TestIndependentSpaceWrites(t *testing.T) {
	svc := NewService(nil)
	release := svc.LockWrites(1, 1)
	defer release()
	done := make(chan struct{})
	go func() {
		unlock := svc.LockWrites(2, 2)
		unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("independent space blocked")
	}
}
