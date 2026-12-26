package packages

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"time"

	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/render"
)

type fakeHistory struct {
	asOf     func(k history.Kind, obj string, at time.Time) (*history.Version, error)
	start    time.Time
	hasStart bool
	startErr error
}

func (f fakeHistory) AsOf(_ context.Context, k history.Kind, obj string, at time.Time) (*history.Version, error) {
	return f.asOf(k, obj, at)
}

func (f fakeHistory) Start(context.Context, history.Kind) (time.Time, bool, error) {
	return f.start, f.hasStart, f.startErr
}

func TestAsOfClamped(t *testing.T) {
	start := time.Unix(1000, 0)
	first := &history.Version{ID: 1}
	h := fakeHistory{start: start, hasStart: true, asOf: func(_ history.Kind, _ string, at time.Time) (*history.Version, error) {
		if at.Before(start) {
			return nil, history.ErrNotFound
		}
		return first, nil
	}}
	ctx := context.Background()
	if v, err := asOfClamped(ctx, h, history.KindThemeActive, "site", start.Add(-time.Hour)); err != nil || v != first {
		t.Errorf("before start: %v %v, want the first state", v, err)
	}
	if v, err := asOfClamped(ctx, h, history.KindThemeActive, "site", start.Add(time.Hour)); err != nil || v != first {
		t.Errorf("after start: %v %v", v, err)
	}

	// After the start, a missing row stays missing (the object did not exist yet).
	gone := fakeHistory{start: start, hasStart: true, asOf: func(history.Kind, string, time.Time) (*history.Version, error) {
		return nil, history.ErrNotFound
	}}
	if _, err := asOfClamped(ctx, gone, history.KindThemeSettings, "t", start.Add(time.Hour)); !errors.Is(err, history.ErrNotFound) {
		t.Errorf("after start without a row: %v, want ErrNotFound", err)
	}
	gone.hasStart = false
	if _, err := asOfClamped(ctx, gone, history.KindThemeSettings, "t", start.Add(-time.Hour)); !errors.Is(err, history.ErrNotFound) {
		t.Errorf("kind without rows: %v, want ErrNotFound", err)
	}

	boom := errors.New("boom")
	bad := fakeHistory{asOf: func(history.Kind, string, time.Time) (*history.Version, error) { return nil, boom }}
	if _, err := asOfClamped(ctx, bad, history.KindThemeActive, "site", start); !errors.Is(err, boom) {
		t.Errorf("error passthrough: %v", err)
	}
	badStart := fakeHistory{startErr: boom, asOf: func(history.Kind, string, time.Time) (*history.Version, error) { return nil, history.ErrNotFound }}
	if _, err := asOfClamped(ctx, badStart, history.KindThemeActive, "site", start); !errors.Is(err, boom) {
		t.Errorf("start error passthrough: %v", err)
	}
}

func TestThemeActiveSnapshot(t *testing.T) {
	if n, v, s := themeActiveSnapshot([]byte(`{"name":null,"version":null,"sha256":null}`)); n != "" || v != "" || s != "" {
		t.Errorf("built-in: %q %q %q", n, v, s)
	}
	if n, v, s := themeActiveSnapshot([]byte(`{"name":"kiri","version":"1.4.0","sha256":"ab"}`)); n != "kiri" || v != "1.4.0" || s != "ab" {
		t.Errorf("kiri: %q %q %q", n, v, s)
	}
	if n, _, _ := themeActiveSnapshot([]byte(`{"name":"default","version":null,"sha256":null}`)); n != "" {
		t.Errorf("the default theme is the built-in one, got %q", n)
	}
	if n, v, s := themeActiveSnapshot([]byte(`{"name":"kiri","version":null,"sha256":null}`)); n != "kiri" || v != "" || s != "" {
		t.Errorf("a theme without a package row: %q %q %q", n, v, s)
	}
}

func TestThemeSettingsSnapshot(t *testing.T) {
	if got := string(themeSettingsSnapshot([]byte(`{"theme":"kiri","settings":{"accent":"red"}}`))); got != `{"accent":"red"}` {
		t.Errorf("settings = %s", got)
	}
	for _, in := range []string{`{"theme":"kiri"}`, `{"theme":"kiri","settings":null}`, `junk`} {
		if got := string(themeSettingsSnapshot([]byte(in))); got != `{}` {
			t.Errorf("%s -> %s, want {}", in, got)
		}
	}
}

func TestAsOfThemeWithoutHistory(t *testing.T) {
	m := &Manager{}
	got := m.AsOfTheme(context.Background(), time.Now())
	if got.Engine != nil || got.Fallback != "" || got.Name != "" {
		t.Errorf("no history must mean today's theme: %+v", got)
	}
}

func TestAsOfThemeTransientHistoryError(t *testing.T) {
	boom := errors.New("boom")
	newPreview := func([]fs.FS, map[string]any) (*render.Engine, error) { return nil, nil }
	m := &Manager{NewPreview: newPreview, History: fakeHistory{asOf: func(history.Kind, string, time.Time) (*history.Version, error) {
		return nil, boom
	}}}
	if th := m.AsOfTheme(context.Background(), time.Unix(2000, 0)); !th.Transient || !errors.Is(th.Err, boom) {
		t.Errorf("read error: Transient=%v Err=%v, want transient", th.Transient, th.Err)
	}
	m.History = fakeHistory{asOf: func(history.Kind, string, time.Time) (*history.Version, error) {
		return nil, history.ErrNotFound
	}}
	if th := m.AsOfTheme(context.Background(), time.Unix(2000, 0)); th.Transient || th.Err == nil {
		t.Errorf("nothing recorded: Transient=%v Err=%v, want a non-transient Err", th.Transient, th.Err)
	}
}
