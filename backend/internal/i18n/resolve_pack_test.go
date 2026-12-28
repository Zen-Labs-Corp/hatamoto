package i18n_test

import (
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

var packCat = i18n.MustCatalog(
	i18n.Entry{ID: "core.t.plain", Text: "Plain"},
	i18n.Entry{ID: "core.t.count", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
)

func packThemeCat(t *testing.T) *i18n.Catalog {
	t.Helper()
	c, err := i18n.ThemeCatalog(map[string]string{"breadcrumb_home": "Home"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// packFor is a generated pack of packCat plus theme.default.breadcrumb_home.
func packFor(t *testing.T, tag string) *i18n.PackFile {
	t.Helper()
	f := i18ntest.PackFile(packCat, i18n.ScopePublic, tag, func(s string) string { return "[" + tag + "] " + s })
	th := i18ntest.PackFile(packThemeCat(t), i18n.ScopePublic, tag, func(s string) string { return "[" + tag + "] " + s })
	f.Entries = append(f.Entries, th.Entries...)
	return &f
}

func compile(t *testing.T, tags ...string) *i18n.Packs {
	t.Helper()
	var files []*i18n.PackFile
	for _, tag := range tags {
		files = append(files, packFor(t, tag))
	}
	return i18n.CompilePacks(packCat, packThemeCat(t), files)
}

func TestPackResolverOrder(t *testing.T) {
	ov := i18n.Overrides{"en-XA": {"core.t.plain": "owner xa"}}
	r := i18n.NewPackResolver(packCat, ov, compile(t, "en-XA", "fr", "fr-CA"))
	if got := r.For("en-XA").T("core.t.plain"); got != "owner xa" {
		t.Errorf("owner must beat pack: %q", got)
	}
	if got := r.For("en-XA").T("core.t.count", i18n.N(2)); got != "[en-XA] {n} items" && got != "[en-XA] 2 items" {
		t.Errorf("pack text = %q", got)
	}
	if got := r.For("fr-CA").T("core.t.plain"); got != "[fr-CA] Plain" {
		t.Errorf("exact pack preferred: %q", got)
	}
	if got := r.For("en").T("core.t.plain"); got != "Plain" {
		t.Errorf("en stays English: %q", got)
	}

	only := i18n.NewPackResolver(packCat, nil, compile(t, "fr"))
	if got := only.For("fr-CA").T("core.t.plain"); got != "[fr] Plain" {
		t.Errorf("fr-CA must fall to fr pack: %q", got)
	}
	// Owner base text beats a pack for the exact tag (owner first).
	mixed := i18n.NewPackResolver(packCat, i18n.Overrides{"fr": {"core.t.plain": "owner fr"}}, compile(t, "fr-CA"))
	if got := mixed.For("fr-CA").T("core.t.plain"); got != "owner fr" {
		t.Errorf("owner base must beat pack exact: %q", got)
	}
}

func TestPackResolverScriptRule(t *testing.T) {
	r := i18n.NewPackResolver(packCat, nil, compile(t, "zh"))
	if got := r.For("zh-Hant-TW").T("core.t.plain"); got != "Plain" {
		t.Errorf("zh-Hant-TW fell to zh pack: %q", got)
	}
	if got := r.For("zh-CN").T("core.t.plain"); got == "Plain" {
		t.Errorf("zh-CN should fall to zh pack")
	}
}

func TestPackResolverPlural(t *testing.T) {
	r := i18n.NewPackResolver(packCat, nil, compile(t, "fr"))
	one := r.For("fr").Plural("core.t.count", 1)
	other := r.For("fr").Plural("core.t.count", 5)
	if one != "[fr] 1 item" || other != "[fr] 5 items" {
		t.Errorf("plural = %q, %q", one, other)
	}
	if got := r.For("en").Plural("core.t.count", 1); got != "1 item" {
		t.Errorf("english plural = %q", got)
	}
}

func TestPackResolverTextVersusOverride(t *testing.T) {
	r := i18n.NewPackResolver(packCat, nil, compile(t, "en-XA"))
	l := r.For("en-XA")
	if _, ok := l.Override("core.t.plain"); ok {
		t.Error("Override must be owner-only")
	}
	if got, ok := l.Text("core.t.plain"); !ok || got != "[en-XA] Plain" {
		t.Errorf("Text = %q, %v", got, ok)
	}
	if !l.Localized() || l.HasOverrides() || !r.Localized() || r.HasOverrides() {
		t.Errorf("Localized %v HasOverrides %v", l.Localized(), l.HasOverrides())
	}
	exact, base := l.ThemePack()
	if exact["breadcrumb_home"] != "[en-XA] Home" || base != nil {
		t.Errorf("ThemePack = %v, %v", exact, base)
	}
	_, base = i18n.NewPackResolver(packCat, nil, compile(t, "fr")).For("fr-CA").ThemePack()
	if base["breadcrumb_home"] != "[fr] Home" {
		t.Errorf("base theme pack = %v", base)
	}
}

func TestPackResolverEnglishAllocs(t *testing.T) {
	r := i18n.NewPackResolver(packCat, nil, nil)
	if n := testing.AllocsPerRun(100, func() { _ = r.For("en") }); n != 0 {
		t.Errorf("For allocates %v", n)
	}
	if r.Localized() {
		t.Error("no packs, no overrides: not localized")
	}
}
