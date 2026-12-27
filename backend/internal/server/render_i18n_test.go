package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"hatamoto.dev/core/internal/entity"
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

func TestVisitorLocale(t *testing.T) {
	t.Parallel()
	set, err := entity.NewLocaleSet("es-MX", []entity.LocaleEntry{{Tag: "es-MX"}, {Tag: "nl", Segment: "nl"}, {Tag: "fr-FR", Segment: "fr", Hidden: true}}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{"/nl/contact": "nl", "/contact": "es-MX", "/nlx": "es-MX", "": "es-MX", "/fr/contact": "es-MX"} {
		if got := visitorLocale(context.Background(), set, path, "es-MX"); got != want {
			t.Errorf("path %q: %q, want %q", path, got, want)
		}
	}
	if got := visitorLocale(context.Background(), nil, "/nl/contact", "fr-FR"); got != "fr-FR" {
		t.Errorf("nil set: %q", got)
	}
}

func TestVisitorLocalePreviewServesHidden(t *testing.T) {
	t.Parallel()
	set, err := entity.NewLocaleSet("es-MX", []entity.LocaleEntry{{Tag: "es-MX"}, {Tag: "fr-FR", Segment: "fr", Hidden: true}}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := visitorLocale(withHiddenLocalesServed(context.Background()), set, "/fr/contact", "es-MX"); got != "fr-FR" {
		t.Errorf("preview: %q, want fr-FR", got)
	}
}

func TestPagePath(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"", "https://x.test/nl/a?b=1"}, "/nl/a"},
		{[]string{"/nl/c"}, "/nl/c"},
		{[]string{"", "%zz", "https://x.test"}, ""},
		{nil, ""},
	} {
		if got := pagePath(c.in...); got != c.want {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
}

func TestVisitorLocalizerNoStore(t *testing.T) {
	t.Parallel()
	if !(&Server{}).visitorLocalizer(context.Background(), "/nl/x").IsZero() {
		t.Fatal("localizer set without a store")
	}
}

func TestVisitorLocalizerNoOverridesAllocs(t *testing.T) {
	s := &Server{i18n: i18nstore.NewStatic(localizerTestCatalog(), nil)}
	ctx := context.Background()
	if s.visitorLocalizer(ctx, "/nl/x").IsZero() {
		t.Fatal("localizer is zero")
	}
	if n := testing.AllocsPerRun(100, func() { _ = s.visitorLocalizer(ctx, "/nl/x") }); n != 0 {
		t.Fatalf("allocs = %v, want 0", n)
	}
}

func TestVisitorLocalizerNoEntityService(t *testing.T) {
	t.Parallel()
	s := &Server{i18n: i18nstore.NewStatic(localizerTestCatalog(), i18n.Overrides{"nl": {"core.test.hello": "[nl] Hello"}})}
	l := s.visitorLocalizer(context.Background(), "/nl/x")
	if l.IsZero() || l.Locale() != "" {
		t.Fatalf("locale %q, zero %v", l.Locale(), l.IsZero())
	}
}

func TestVisitorTextEnglish(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	for name, s := range map[string]*Server{
		"no store":    {},
		"static none": {i18n: i18nstore.NewStatic(i18n.Public(), nil)},
	} {
		if got := s.visitorText(req, idErrInternal); got != "Something went wrong" {
			t.Errorf("%s: text %q", name, got)
		}
		rec := httptest.NewRecorder()
		s.visitorError(rec, req, http.StatusForbidden, idErrForbidden)
		if rec.Code != http.StatusForbidden || rec.Body.String() != "Forbidden\n" {
			t.Errorf("%s: %d %q", name, rec.Code, rec.Body.String())
		}
	}
}

func TestVisitorTextNoEntityService(t *testing.T) {
	t.Parallel()
	s := &Server{i18n: i18nstore.NewStatic(i18n.Public(), i18n.Overrides{"nl": {"core.error.internal": "[nl] oops"}})}
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("Referer", "https://x.test/nl/a")
	if got := s.visitorText(req, idErrInternal); got != "Something went wrong" {
		t.Fatalf("text %q", got)
	}
}
