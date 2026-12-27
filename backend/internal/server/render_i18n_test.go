package server

import (
	"context"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nstore"
	"hatamoto.dev/core/internal/render"
)

func localizerTestCatalog() *i18n.Catalog {
	return i18n.MustCatalog(i18n.Entry{ID: "core.test.hello", Text: "Hello"})
}

func TestApplyLocalizerPageLocale(t *testing.T) {
	t.Parallel()
	s := &Server{i18n: i18nstore.NewStatic(localizerTestCatalog(), i18n.Overrides{"fr": {"core.test.hello": "[fr] Hello"}})}
	for locale, want := range map[string]string{"fr": "[fr] Hello", "fr-CA": "[fr] Hello", "en": "Hello"} {
		v := &render.PageView{Locale: locale}
		s.applyLocalizer(context.Background(), v)
		if got := v.Localizer.T("core.test.hello"); got != want {
			t.Errorf("locale %q: %q, want %q", locale, got, want)
		}
	}
}

func TestApplyLocalizerNilStore(t *testing.T) {
	t.Parallel()
	s := &Server{}
	v := &render.PageView{Locale: "fr"}
	s.applyLocalizer(context.Background(), v)
	if !v.Localizer.IsZero() {
		t.Fatal("localizer set without a store")
	}
}

func TestApplyLocalizerEmptyStoreAllocs(t *testing.T) {
	s := &Server{i18n: i18nstore.NewStatic(localizerTestCatalog(), nil)}
	ctx := context.Background()
	v := &render.PageView{Locale: "fr"}
	s.applyLocalizer(ctx, v)
	if v.Localizer.IsZero() {
		t.Fatal("localizer is zero")
	}
	if n := testing.AllocsPerRun(100, func() { s.applyLocalizer(ctx, v) }); n != 0 {
		t.Fatalf("allocs = %v, want 0", n)
	}
}

func TestApplyLocalizerDefaultTagWithoutSiteConfig(t *testing.T) {
	t.Parallel()
	s := &Server{i18n: i18nstore.NewStatic(localizerTestCatalog(), i18n.Overrides{"fr": {"core.test.hello": "[fr] Hello"}})}
	v := &render.PageView{}
	s.applyLocalizer(context.Background(), v)
	if got := v.Localizer.T("core.test.hello"); got != "Hello" {
		t.Fatalf("got %q", got)
	}
}
