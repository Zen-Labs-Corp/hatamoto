package server

import (
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// asOfThemeTTL is how long the theme resolved for one time is reused: the assets of a page
// and the next pages of the same time resolve it once.
const asOfThemeTTL = asOfTransientTTL

type asOfThemeMemoEntry struct {
	at    int64
	th    asOfTheme
	added time.Time
}

// asOfThemeMemo keeps the theme resolved per as-of time (LRU of asOfCacheSize). The zero
// value is ready; a nil now means time.Now.
type asOfThemeMemo struct {
	mu      sync.Mutex
	entries []asOfThemeMemoEntry // most recently used first
	now     func() time.Time
	flight  singleflight.Group // concurrent misses of one time share one resolve
}

func (m *asOfThemeMemo) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m *asOfThemeMemo) lookup(at int64) (asOfTheme, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.clock()
	for i, e := range m.entries {
		if e.at != at {
			continue
		}
		if now.Sub(e.added) > asOfThemeTTL {
			m.entries = append(m.entries[:i], m.entries[i+1:]...)
			return asOfTheme{}, false
		}
		copy(m.entries[1:i+1], m.entries[:i])
		m.entries[0] = e
		return e.th, true
	}
	return asOfTheme{}, false
}

func (m *asOfThemeMemo) put(at int64, th asOfTheme) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, e := range m.entries {
		if e.at == at {
			m.entries = append(m.entries[:i], m.entries[i+1:]...)
			break
		}
	}
	m.entries = append([]asOfThemeMemoEntry{{at: at, th: th, added: m.clock()}}, m.entries...)
	if len(m.entries) > asOfCacheSize {
		m.entries = m.entries[:asOfCacheSize]
	}
}

// get returns the theme resolved for at within asOfThemeTTL, or resolves it once
// (concurrent misses share one resolve). resolve runs outside the memo lock.
func (m *asOfThemeMemo) get(at time.Time, resolve func() asOfTheme) asOfTheme {
	k := at.UnixNano()
	if th, ok := m.lookup(k); ok {
		return th
	}
	v, _, _ := m.flight.Do(strconv.FormatInt(k, 10), func() (any, error) {
		if th, ok := m.lookup(k); ok { // a resolve that finished while this call queued
			return th, nil
		}
		th := resolve()
		m.put(k, th)
		return th, nil
	})
	return v.(asOfTheme)
}
