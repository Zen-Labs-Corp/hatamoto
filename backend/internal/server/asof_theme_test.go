package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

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

func asOfHandlers(resolve func(context.Context, time.Time) packages.AsOfTheme, live pageRenderer) *renderHandlers {
	return &renderHandlers{
		engine:    live,
		logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		asOfTheme: resolve,
		buildView: func(context.Context, *http.Request, *routeResult) (*render.PageView, error) { return nil, nil },
	}
}

func TestApplyAsOfThemeSwapsEngine(t *testing.T) {
	live, old := newTestEngine(t), newTestEngine(t)
	h := asOfHandlers(func(context.Context, time.Time) packages.AsOfTheme {
		return packages.AsOfTheme{Name: "kiri", Version: "1.4.0", Engine: old}
	}, live)
	hp := *h
	ctx := h.applyAsOfTheme(context.Background(), &hp, time.Now())
	if hp.engine != pageRenderer(old) || hp.asOfFallback != pageRenderer(live) {
		t.Fatalf("copy engine %v fallback %v", hp.engine, hp.asOfFallback)
	}
	if h.engine != pageRenderer(live) || h.asOfFallback != nil {
		t.Fatal("the shared handlers were changed")
	}
	if info := asOfThemeFrom(ctx); info == nil || info.Name != "kiri" || info.Version != "1.4.0" || info.Fallback != "" {
		t.Fatalf("info %+v", info)
	}
}

func TestApplyAsOfThemeViewBuilderUsesOldThemeStrings(t *testing.T) {
	old := newTestEngine(t)
	h := asOfHandlers(func(context.Context, time.Time) packages.AsOfTheme {
		return packages.AsOfTheme{Name: "kiri", Engine: old}
	}, newTestEngine(t))
	var seen string
	h.buildView = func(ctx context.Context, _ *http.Request, _ *routeResult) (*render.PageView, error) {
		seen = stringsTheme(ctx, "active")
		return nil, nil
	}
	hp := *h
	h.applyAsOfTheme(context.Background(), &hp, time.Now())
	_, _ = hp.buildView(context.Background(), nil, nil)
	if seen != old.ThemeName() {
		t.Errorf("strings theme = %q, want %q", seen, old.ThemeName())
	}
}

func TestApplyAsOfThemeFallbackKeepsEngine(t *testing.T) {
	live := newTestEngine(t)
	h := asOfHandlers(func(context.Context, time.Time) packages.AsOfTheme {
		return packages.AsOfTheme{Name: "kiri", Version: "1.4.0", Fallback: packages.FallbackRevoked, Err: errors.New("detail")}
	}, live)
	hp := *h
	ctx := h.applyAsOfTheme(context.Background(), &hp, time.Now())
	if hp.engine != pageRenderer(live) || hp.asOfFallback != nil {
		t.Fatal("a fallback must keep today's engine")
	}
	if info := asOfThemeFrom(ctx); info == nil || info.Fallback != packages.FallbackRevoked {
		t.Fatalf("info %+v", info)
	}
}

func TestApplyAsOfThemeWithoutResolver(t *testing.T) {
	h := asOfHandlers(nil, newTestEngine(t))
	hp := *h
	ctx := context.Background()
	if got := h.applyAsOfTheme(ctx, &hp, time.Now()); got != ctx || asOfThemeFrom(got) != nil {
		t.Fatal("without a resolver the context must be unchanged")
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
	broken := newTestEngine(t)
	live := newTestEngine(t)
	h := asOfHandlers(func(context.Context, time.Time) packages.AsOfTheme {
		return packages.AsOfTheme{Name: "kiri", Version: "1.4.0", Engine: broken}
	}, live)
	hp := *h
	ctx := h.applyAsOfTheme(context.Background(), &hp, time.Now())
	v := &render.PageView{BaseURL: "https://example.test", Path: "/", Site: render.SiteView{Name: "T", Language: "en"}, Page: render.PageMeta{Name: "T", Title: "T"}}

	buf := bytes.NewBufferString("partial output of the old theme")
	if !hp.renderAsOfFallback(ctx, buf, v, errors.New("boom")) {
		t.Fatal("fallback did not render")
	}
	if strings.Contains(buf.String(), "partial output") || !strings.Contains(buf.String(), "<html") {
		t.Fatalf("buffer not reset and re-rendered: %q", buf.String())
	}
	if got := asOfThemeFrom(ctx).Fallback; got != packages.FallbackRender {
		t.Fatalf("fallback = %q", got)
	}
	if h.renderAsOfFallback(context.Background(), &bytes.Buffer{}, v, errors.New("boom")) {
		t.Fatal("a live handler must not fall back")
	}
}
