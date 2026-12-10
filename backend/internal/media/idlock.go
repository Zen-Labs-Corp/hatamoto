package media

import (
	"sync"

	"github.com/google/uuid"
)

// idLocks is a mutex per media id. Everything that reads a row, does slow work
// on the bytes and writes the row back (move, rebuild, replace, metadata save,
// delete) holds the lock of its id, so none of them writes back a copy of the
// row that another one has since changed. Entries exist only while in use.
type idLocks struct {
	mu sync.Mutex
	m  map[uuid.UUID]*idLock
}

type idLock struct {
	mu   sync.Mutex
	refs int
}

// lock blocks until id is free and returns the function that releases it.
func (l *idLocks) lock(id uuid.UUID) (unlock func()) {
	l.mu.Lock()
	if l.m == nil {
		l.m = map[uuid.UUID]*idLock{}
	}
	e := l.m[id]
	if e == nil {
		e = &idLock{}
		l.m[id] = e
	}
	e.refs++
	l.mu.Unlock()
	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		l.mu.Lock()
		if e.refs--; e.refs == 0 {
			delete(l.m, id)
		}
		l.mu.Unlock()
	}
}
