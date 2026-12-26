package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/render"
)

func newTestEngine(t *testing.T, layers ...fstest.MapFS) *render.Engine {
	t.Helper()
	o := render.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, l := range layers {
		o.Layers = append(o.Layers, l)
	}
	e, err := render.New(o)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func asOfHandlers(fallback func() (pageRenderer, error), live pageRenderer) *renderHandlers {
	return &renderHandlers{
		engine:       live,
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		asOfFallback: fallback,
	}
}

func TestAsOfThemeFromHistory(t *testing.T) {
	today := func() (asOfTheme, error) {
		return asOfTheme{Layers: []fs.FS{fstest.MapFS{}}, Key: "today"}, nil
	}
	old := newTestEngine(t)
	layers := []fs.FS{fstest.MapFS{"old": &fstest.MapFile{}}}
	cases := []struct {
		name          string
		in            packages.AsOfTheme
		wantKey       string
		wantNote      string
		wantOld       bool
		wantInfo      bool
		ownLayers     bool
		wantTransient bool
	}{
		{"old engine", packages.AsOfTheme{Name: "kiri", Version: "1.4.0", Engine: old, Layers: layers, Settings: map[string]any{"a": 1}, Key: "kiri@x#y"},
			"v|kiri@x#y", "Theme: kiri 1.4.0 (as it was then)", true, true, true, false},
		{"same as live", packages.AsOfTheme{Name: "kiri", Version: "1.0.0"},
			"today", "Theme: kiri 1.0.0 (as it was then)", false, true, false, false},
		{"invalid", packages.AsOfTheme{Name: "kiri", Version: "1.4.0", Fallback: packages.FallbackInvalid, Err: errors.New("x")},
			"today|invalid", "Shown in today's theme: kiri 1.4.0 could not be loaded by this version of Hatamoto.", false, true, false, false},
		{"nothing recorded", packages.AsOfTheme{Err: errors.New("none")},
			"today", "", false, false, false, false},
		{"history read failed", packages.AsOfTheme{Err: errors.New("db"), Transient: true},
			"today", "", false, false, false, true},
		{"invalid, transient", packages.AsOfTheme{Name: "kiri", Version: "1.4.0", Fallback: packages.FallbackInvalid, Err: errors.New("x"), Transient: true},
			"today|invalid", "Shown in today's theme: kiri 1.4.0 could not be loaded by this version of Hatamoto.", false, true, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := asOfThemeFromHistory(c.in, today)
			if err != nil {
				t.Fatal(err)
			}
			if got.Key != c.wantKey || got.Note != c.wantNote || got.Old != c.wantOld || (got.Info != nil) != c.wantInfo {
				t.Fatalf("got key %q note %q old %v info %v", got.Key, got.Note, got.Old, got.Info)
			}
			if got.Transient != c.wantTransient {
				t.Fatalf("Transient = %v, want %v", got.Transient, c.wantTransient)
			}
			if c.ownLayers && (len(got.Layers) != 1 || got.Settings["a"] != 1) {
				t.Fatalf("not the old version's inputs: %v %v", got.Layers, got.Settings)
			}
		})
	}
	boom := errors.New("boom")
	if _, err := asOfThemeFromHistory(packages.AsOfTheme{Name: "kiri"}, func() (asOfTheme, error) { return asOfTheme{}, boom }); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
}

func TestAsOfThemeLine(t *testing.T) {
	cases := []struct {
		info *asOfThemeInfo
		want string
	}{
		{nil, ""},
		{&asOfThemeInfo{Name: "kiri", Version: "1.4.0"}, "Theme: kiri 1.4.0 (as it was then)"},
		{&asOfThemeInfo{}, "Theme: the built-in theme (as it was then)"},
		{&asOfThemeInfo{Name: "kiri", Version: "1.4.0", Fallback: packages.FallbackInvalid}, "Shown in today's theme: kiri 1.4.0 could not be loaded by this version of Hatamoto."},
		{&asOfThemeInfo{Name: "kiri", Version: "1.4.0", Fallback: packages.FallbackRender}, "Shown in today's theme: kiri 1.4.0 could not be loaded by this version of Hatamoto."},
		{&asOfThemeInfo{Name: "kiri", Version: "1.4.0", Fallback: packages.FallbackRevoked}, "Shown in today's theme: kiri 1.4.0 was revoked."},
		{&asOfThemeInfo{Name: "kiri", Version: "1.4.0", Fallback: packages.FallbackUntrusted}, "Shown in today's theme: kiri 1.4.0 is not signed by a key this site trusts."},
		{&asOfThemeInfo{Name: "kiri", Version: "1.4.0", Fallback: packages.FallbackMissing}, "Shown in today's theme: kiri 1.4.0 was not kept on this site."},
	}
	for _, c := range cases {
		if got := asOfThemeLine(c.info); got != c.want {
			t.Errorf("%+v:\n got %q\nwant %q", c.info, got, c.want)
		}
	}
}

func TestRenderAsOfFallback(t *testing.T) {
	live := newTestEngine(t)
	today := newTestEngine(t)
	h := asOfHandlers(func() (pageRenderer, error) { return today, nil }, live)
	info := &asOfThemeInfo{Name: "kiri", Version: "1.4.0"}
	ctx := withAsOfTheme(context.Background(), info)
	v := &render.PageView{BaseURL: "https://example.test", Path: "/", Site: render.SiteView{Name: "T", Language: "en"}, Page: render.PageMeta{Name: "T", Title: "T"}}

	buf := bytes.NewBufferString("partial output of the old theme")
	if !h.renderAsOfFallback(ctx, buf, v, errors.New("boom")) {
		t.Fatal("fallback did not render")
	}
	if strings.Contains(buf.String(), "partial output") || !strings.Contains(buf.String(), "<html") {
		t.Fatalf("buffer not reset and re-rendered: %q", buf.String())
	}
	if info.Fallback != packages.FallbackRender {
		t.Fatalf("fallback = %q", info.Fallback)
	}
	if asOfHandlers(nil, live).renderAsOfFallback(ctx, &bytes.Buffer{}, v, errors.New("boom")) {
		t.Fatal("a live handler must not fall back")
	}
	failing := asOfHandlers(func() (pageRenderer, error) { return nil, errors.New("no engine") }, live)
	if failing.renderAsOfFallback(withAsOfTheme(context.Background(), &asOfThemeInfo{}), &bytes.Buffer{}, v, errors.New("boom")) {
		t.Fatal("an unavailable fallback engine must report false")
	}
}
