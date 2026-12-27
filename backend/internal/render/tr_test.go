package render

import (
	"bytes"
	"html/template"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func trTestResolver(ov i18n.Overrides) *i18n.Resolver {
	cat := i18n.MustCatalog(
		i18n.Entry{ID: "core.test.hello", Text: "Hello"},
		i18n.Entry{ID: "core.test.greet", Text: "Hi {name}"},
		i18n.Entry{ID: "core.test.items", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
	)
	return i18n.NewResolver(cat, ov)
}

func trFrOverrides() i18n.Overrides {
	return i18n.Overrides{"fr": {
		"core.test.hello":     "[fr] Hello",
		"core.test.greet":     "[fr] Hi {name}",
		"core.test.items":     "[fr] {n} items",
		"core.test.items:one": "[fr] {n} item",
	}}
}

func TestTrThroughTemplates(t *testing.T) {
	t.Parallel()
	loc := trTestResolver(trFrOverrides()).For("fr")
	src := `{{tr . "core.test.hello"}}|{{tr . "core.test.greet" "name" "Ann"}}|{{tr . "core.test.greet" "name" "<b>"}}|{{tr . "core.test.items" 1}}|{{tr . "core.test.items" 2}}`
	tpl := template.Must(template.New("t").Funcs(baseFuncs()).Parse(src))
	want := "[fr] Hello|[fr] Hi Ann|[fr] Hi &lt;b&gt;|[fr] 1 item|[fr] 2 items"
	dots := map[string]any{
		"pageData":        &pageData{PageView: PageView{Localizer: loc}},
		"preparedSection": preparedSection{Page: sectionPage{Localizer: loc}},
		"sectionPage":     sectionPage{Localizer: loc},
		"dict":            map[string]any{"Localizer": loc},
	}
	for name, dot := range dots {
		var b bytes.Buffer
		if err := tpl.Execute(&b, dot); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if b.String() != want {
			t.Errorf("%s: got %q want %q", name, b.String(), want)
		}
	}
}

func TestTrZeroLocalizerFallsBack(t *testing.T) {
	t.Parallel()
	var nilPD *pageData
	var nilPS *preparedSection
	for _, dot := range []any{&pageData{}, PageView{}, nilPD, nilPS, 42, nil, map[string]any{}} {
		if got := trFunc(dot, "core.test.unknown"); got != "core.test.unknown" {
			t.Errorf("%T: got %q", dot, got)
		}
	}
	if englishLocalizer.IsZero() {
		t.Fatal("englishLocalizer is zero")
	}
}

func TestTrEnglishFastPathAllocs(t *testing.T) {
	pd := &pageData{PageView: PageView{Localizer: trTestResolver(nil).For("en")}}
	if got := trFunc(pd, "core.test.hello"); got != "Hello" {
		t.Fatalf("got %q", got)
	}
	if n := testing.AllocsPerRun(100, func() { _ = trFunc(pd, "core.test.hello") }); n != 0 {
		t.Fatalf("allocs = %v, want 0", n)
	}
	zero := &pageData{}
	if n := testing.AllocsPerRun(100, func() { _ = trFunc(zero, "core.test.hello") }); n != 0 {
		t.Fatalf("zero localizer allocs = %v, want 0", n)
	}
}

func TestFinishBlockCarriesLocalizer(t *testing.T) {
	t.Parallel()
	loc := trTestResolver(trFrOverrides()).For("fr")
	v := &PageView{Localizer: loc}
	var p preparedSection
	finishBlock(&p, v, nil, nil)
	if got := p.Page.Localizer.T("core.test.hello"); got != "[fr] Hello" {
		t.Fatalf("got %q", got)
	}
}

func TestTrPublicCatalogSeed(t *testing.T) {
	t.Parallel()
	pd := &pageData{}
	for _, c := range []struct {
		want, id string
		args     []any
	}{
		{"Accept all", "core.consent.accept", nil},
		{"Email is required", "core.form.required", []any{"label", "Email"}},
		{"Image 2 of 5", "core.gallery.image_of", []any{"n", "2", "m", "5"}},
	} {
		if got := trFunc(pd, c.id, c.args...); got != c.want {
			t.Errorf("%s: got %q, want %q", c.id, got, c.want)
		}
	}
}

func TestTrDataFunc(t *testing.T) {
	r := trTestResolver(i18n.Overrides{"fr": {"core.test.greet": "[fr] Hi {name}"}})
	page := func(locale string) *pageData {
		return &pageData{PageView: PageView{Localizer: r.For(locale)}}
	}
	if got := trDataFunc(page("fr"), "core.test.greet"); got != "[fr] Hi {name}" {
		t.Errorf("fr = %q, want the raw override", got)
	}
	for name, v := range map[string]any{"english": page("en"), "zero": &pageData{}, "not a page": 7} {
		if got := trDataFunc(v, "core.test.greet"); got != "" {
			t.Errorf("%s = %q, want empty", name, got)
		}
	}
}
