package server

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

func TestAsOfThemeMemo(t *testing.T) {
	now := asOfTestNow
	m := &asOfThemeMemo{now: func() time.Time { return now }}
	var n int
	resolve := func() asOfTheme { n++; return asOfTheme{Key: "k"} }

	m.get(asOfTestNow, resolve)
	m.get(asOfTestNow, resolve)
	if n != 1 {
		t.Fatalf("resolves within the TTL = %d, want 1", n)
	}
	now = now.Add(asOfThemeTTL + time.Second)
	m.get(asOfTestNow, resolve)
	if n != 2 {
		t.Fatalf("resolves after the TTL = %d, want 2", n)
	}
	m.get(asOfTestNow.Add(-time.Hour), resolve)
	if n != 3 {
		t.Fatalf("resolves for another time = %d, want 3", n)
	}
	for i := range 3 * asOfCacheSize {
		m.get(asOfTestNow.Add(-time.Duration(i+2)*time.Hour), resolve)
	}
	if len(m.entries) > asOfCacheSize {
		t.Fatalf("entries = %d, want <= %d", len(m.entries), asOfCacheSize)
	}
}

func TestAsOfThemeMemoConcurrent(t *testing.T) {
	m := &asOfThemeMemo{}
	var n atomic.Int32
	resolve := func() asOfTheme {
		n.Add(1)
		time.Sleep(50 * time.Millisecond)
		return asOfTheme{Key: "k"}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.get(asOfTestNow, resolve)
		}()
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Fatalf("resolves = %d, want 1", n.Load())
	}
}

func TestAsOfGateThemeIsMemoized(t *testing.T) {
	g := newTestAsOfGate(nil)
	g.sources = &asOfCache{now: time.Now}
	var n int
	g.themeAt = func(context.Context, time.Time) (asOfTheme, error) {
		n++
		return asOfTheme{Key: "v|x"}, nil
	}
	for range 3 {
		if th := g.theme(context.Background(), asOfTestNow); th.Key != "v|x" {
			t.Fatalf("theme = %+v", th)
		}
	}
	if n != 1 {
		t.Fatalf("themeAt calls = %d, want 1", n)
	}
}

func TestAsOfThemeMemoTransientWithin15s(t *testing.T) {
	const maxTransient = 15 * time.Second
	now := asOfTestNow
	m := &asOfThemeMemo{now: func() time.Time { return now }}
	n := 0
	resolve := func() asOfTheme { n++; return asOfTheme{Key: defaultThemeKey, Transient: true} }
	m.get(asOfTestNow, resolve)
	now = now.Add(maxTransient + time.Second)
	m.get(asOfTestNow, resolve)
	if n != 2 {
		t.Fatalf("transient theme reused after %v (resolves=%d)", maxTransient+time.Second, n)
	}
}

// levelCount counts log records per level.
type levelCount struct {
	mu sync.Mutex
	n  map[slog.Level]int
}

func (h *levelCount) Enabled(context.Context, slog.Level) bool { return true }
func (h *levelCount) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.n[r.Level]++
	return nil
}
func (h *levelCount) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *levelCount) WithGroup(string) slog.Handler      { return h }
func (h *levelCount) count(l slog.Level) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n[l]
}

// themeHist is a theme history that has nothing, or fails.
type themeHist struct{ err error }

func (f themeHist) AsOf(context.Context, history.Kind, string, time.Time) (*history.Version, error) {
	return nil, f.err
}
func (f themeHist) Start(context.Context, history.Kind) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

// A page links several assets, each an as-of request: the theme is resolved once per time,
// and a lasting fallback is no log record above Debug (A3).
func TestAsOfAssetLookupsAreQuiet(t *testing.T) {
	for _, c := range []struct {
		name    string
		err     error
		maxWarn int
	}{
		{"lasting fallback", history.ErrNotFound, 0},
		{"transient read error", errors.New("db down"), 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			lc := &levelCount{n: map[slog.Level]int{}}
			// A pool that never connects: today's theme cannot be read, which the gate turns
			// into a short-lived built-in fallback.
			pool, err := pgxpool.New(context.Background(), "postgres://x@127.0.0.1:1/x?connect_timeout=1")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)
			s := &Server{logger: slog.New(lc), packages: packages.NewManager(packages.Options{
				Pool: pool, History: themeHist{c.err},
				NewPreview: func([]fs.FS, map[string]any) (*render.Engine, error) { return nil, nil },
			})}

			owner := uuid.New()
			g := newTestAsOfGate(map[string]*auth.Claims{"owner": {UserID: owner, Role: "owner"}})
			g.sources = &asOfCache{now: time.Now}
			g.themeAt = s.historyThemeAt
			g.build = func(_ context.Context, at time.Time, _ asOfTheme) (*asOfSource, error) {
				return newAsOfSource(at, time.Time{}), nil
			}
			at := asOfTestNow.Add(-24 * time.Hour)
			for range 20 {
				r := asOfRequest("/theme/assets/theme.abc.css",
					&http.Cookie{Name: asOfCookie, Value: g.sign(at, owner, asOfTestNow.Add(time.Hour))},
					&http.Cookie{Name: auth.SessionCookieName, Value: "owner"})
				if _, ok := g.requestSource(r); !ok {
					t.Fatal("no source")
				}
			}
			if n := lc.count(slog.LevelInfo) + lc.count(slog.LevelError); n != 0 {
				t.Errorf("%d Info or Error records over 20 asset lookups, want 0", n)
			}
			if w := lc.count(slog.LevelWarn); w > c.maxWarn {
				t.Errorf("%d warnings over 20 asset lookups, want <= %d", w, c.maxWarn)
			}
		})
	}
}
