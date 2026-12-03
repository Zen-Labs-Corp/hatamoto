package siteconfig

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hatamoto.dev/core/internal/jsonx"
)

func seamStore(load func(context.Context) (*Config, error)) *Store {
	return &Store{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), loader: load}
}

func getBurst(s *Store, n int) ([]*Config, []error) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	cfgs, errs := make([]*Config, n), make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			cfgs[i], errs[i] = s.Get(context.Background())
		}()
	}
	close(start)
	wg.Wait()
	return cfgs, errs
}

func TestGetColdBurstSharesOneLoad(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	release := make(chan struct{})
	s := seamStore(func(context.Context) (*Config, error) {
		calls.Add(1)
		<-release
		return &Config{CompanyName: "Example"}, nil
	})
	go func() {
		if !s.flight.WaitForWaiters(50, 30*time.Second) {
			t.Error("not every caller joined the flight")
		}
		close(release)
	}()
	cfgs, errs := getBurst(s, 50)
	for i := range cfgs {
		if errs[i] != nil || cfgs[i].CompanyName != "Example" {
			t.Fatalf("caller %d: %v %v", i, cfgs[i], errs[i])
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader ran %d times, want 1", n)
	}
	// Warm now: no further load.
	if _, err := s.Get(context.Background()); err != nil || calls.Load() != 1 {
		t.Fatalf("warm Get reloaded: err=%v calls=%d", err, calls.Load())
	}
}

func TestGetFailedLoadIsShared(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	boom := errors.New("db down")
	s := seamStore(func(context.Context) (*Config, error) {
		calls.Add(1)
		time.Sleep(30 * time.Millisecond)
		return nil, boom
	})
	_, errs := getBurst(s, 50)
	for _, err := range errs {
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader ran %d times, want 1", n)
	}
}

func TestInvalidateDuringLoadIsNotOverwritten(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	release := make(chan struct{})
	s := seamStore(func(context.Context) (*Config, error) {
		if calls.Add(1) == 1 {
			<-release
			return &Config{CompanyName: "old"}, nil
		}
		return &Config{CompanyName: "new"}, nil
	})
	done := make(chan struct{})
	go func() { defer close(done); _, _ = s.Get(context.Background()) }()
	for calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	s.Invalidate()
	close(release)
	<-done

	cfg, err := s.Get(context.Background())
	if err != nil || cfg.CompanyName != "new" {
		t.Fatalf("got %+v %v; the older load must not be cached over the invalidation", cfg, err)
	}
}

func TestGetServesStaleOnError(t *testing.T) {
	t.Parallel()
	var fail atomic.Bool
	s := seamStore(func(context.Context) (*Config, error) {
		if fail.Load() {
			return nil, errors.New("db down")
		}
		return &Config{CompanyName: "cached"}, nil
	})
	if _, err := s.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	s.mu.Lock()
	s.cachedAt = time.Now().Add(-2 * cacheTTL)
	s.mu.Unlock()
	cfg, err := s.Get(context.Background())
	if err != nil || cfg.CompanyName != "cached" {
		t.Fatalf("got %+v %v, want stale copy", cfg, err)
	}
}

// A locale list without countries encodes exactly as it did before the field
// existed, so saving it back leaves the stored JSON unchanged.
func TestLocaleEntryEncodingWithoutCountriesIsUnchanged(t *testing.T) {
	raw, err := jsonx.Marshal([]LocaleEntry{{Tag: "en", Segment: ""}, {Tag: "fr", Segment: "fr", Name: "Français", Hidden: true}})
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"tag":"en","segment":""},{"tag":"fr","segment":"fr","name":"Français","hidden":true}]`
	if string(raw) != want {
		t.Errorf("encoded = %s, want %s", raw, want)
	}
	raw, err = jsonx.Marshal([]LocaleEntry{{Tag: "fr", Segment: "fr", Countries: []string{"FR"}}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `[{"tag":"fr","segment":"fr","countries":["FR"]}]`; string(raw) != want {
		t.Errorf("encoded = %s, want %s", raw, want)
	}
}

// A stored document without the keys decodes to the zero value (off), and the
// zero value encodes to {}, the column default.
func TestVisitorEntryZeroValueIsTheColumnDefault(t *testing.T) {
	var v VisitorEntry
	if err := jsonx.Unmarshal([]byte(`{}`), &v, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	if v.Enabled || v.Paths != nil || v.LegacyCookie != "" {
		t.Errorf("decoded = %#v, want zero", v)
	}
	raw, err := jsonx.Marshal(VisitorEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{}` {
		t.Errorf("zero value encodes to %s, want {}", raw)
	}
}

// A failed switch read answers off only from a fresh cached copy that says off.
func TestCachedReviewOff(t *testing.T) {
	s := &Store{}
	if s.cachedReviewOff() {
		t.Error("an empty cache answered off")
	}
	s.cached, s.cachedAt = &Config{}, time.Now()
	if !s.cachedReviewOff() {
		t.Error("a fresh cached copy with review off did not answer off")
	}
	s.cached.ReviewEnabled = true
	if s.cachedReviewOff() {
		t.Error("a cached copy with review on answered off")
	}
	s.cached.ReviewEnabled, s.cachedAt = false, time.Now().Add(-2*cacheTTL)
	if s.cachedReviewOff() {
		t.Error("a stale cached copy answered off")
	}
}

// The cached-off fallback answers off after a failed read and logs a warning
// with the error; without a fresh off copy the error is returned.
func TestReviewEnabledFallbackLogsWarning(t *testing.T) {
	var buf bytes.Buffer
	s := &Store{logger: slog.New(slog.NewTextHandler(&buf, nil))}
	s.reviewReader = func(context.Context) (bool, error) { return false, errors.New("pool timeout") }
	if _, err := s.ReviewEnabled(context.Background()); err == nil {
		t.Fatal("no cached copy: want the read error")
	}
	if buf.Len() != 0 {
		t.Errorf("logged without answering from the cache: %s", buf.String())
	}
	s.cached, s.cachedAt = &Config{}, time.Now()
	on, err := s.ReviewEnabled(context.Background())
	if on || err != nil {
		t.Fatalf("ReviewEnabled = %v, %v; want false, nil", on, err)
	}
	if out := buf.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "component=siteconfig") || !strings.Contains(out, "pool timeout") {
		t.Errorf("log = %q", out)
	}
}

// Cached never loads: nil before the first Get, the loaded config after it.
func TestCachedNeverLoads(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	s := seamStore(func(context.Context) (*Config, error) {
		calls.Add(1)
		return &Config{Timezone: "Australia/Sydney"}, nil
	})
	if s.Cached() != nil || calls.Load() != 0 {
		t.Fatalf("Cached before any Get: %v, %d loads", s.Cached(), calls.Load())
	}
	if _, err := s.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := s.Cached(); c == nil || c.Timezone != "Australia/Sydney" || calls.Load() != 1 {
		t.Fatalf("Cached after Get: %+v, %d loads", c, calls.Load())
	}
}
