package space

import "sync"

type spaceLocks struct {
	mu      sync.Mutex
	entries map[int64]*spaceLock
}

type spaceLock struct {
	rw    sync.RWMutex
	users int
}

func (g *spaceLocks) acquire(id int64, read bool) func() {
	g.mu.Lock()
	if g.entries == nil {
		g.entries = make(map[int64]*spaceLock)
	}
	entry := g.entries[id]
	if entry == nil {
		entry = &spaceLock{}
		g.entries[id] = entry
	}
	entry.users++
	g.mu.Unlock()

	var lock sync.Locker = &entry.rw
	if read {
		lock = entry.rw.RLocker()
	}
	lock.Lock()
	return func() {
		lock.Unlock()
		g.mu.Lock()
		entry.users--
		if entry.users == 0 {
			delete(g.entries, id)
		}
		g.mu.Unlock()
	}
}
