package i18n

import "testing"

var themeDecl = map[string]string{
	"breadcrumb_home": "Home",
	"age_min":         "You must be {n} or older to enter.",
}

func themeCat(t *testing.T) *Catalog {
	t.Helper()
	c, err := ThemeCatalog(themeDecl)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// markerPack translates every entry of the catalogs with an ASCII marker.
func markerPack(tag string, cats ...*Catalog) PackFile {
	f := PackFile{Format: FileFormat, Scope: ScopePublic, Locale: tag}
	for _, c := range cats {
		for _, e := range c.Entries() {
			f.Entries = append(f.Entries, PackEntry{ID: e.ID, Text: "[xa] " + e.Text, Source: SourceHash(e)})
		}
	}
	return f
}

func TestCompilePacks(t *testing.T) {
	f := markerPack("en-XA", Public(), themeCat(t))
	p := CompilePacks(Public(), themeCat(t), []*PackFile{&f})
	if p.Len() != 1 {
		t.Fatalf("Len = %d", p.Len())
	}
	if p.core["en-XA"]["core.page.not_found"] == "" {
		t.Error("core text missing")
	}
	th := p.theme["en-XA"]
	if th["breadcrumb_home"] != "[xa] Home" || th["age_min"] == "" {
		t.Errorf("theme texts = %v", th)
	}
	if _, ok := p.core["en-XA"][ThemeNamespace+"age_min"]; ok {
		t.Error("theme key leaked into core texts")
	}
}

func TestCompilePacksDropsUnusable(t *testing.T) {
	f := markerPack("en-XA", Public(), themeCat(t))
	f.Entries = append(f.Entries,
		PackEntry{ID: "core.no.such.id", Text: "X"},
		PackEntry{ID: ThemeNamespace + "nope", Text: "X"},
	)
	for i := range f.Entries {
		switch f.Entries[i].ID {
		case ThemeNamespace + "age_min":
			f.Entries[i].Text = "no placeholder"
		case "core.page.not_found":
			f.Entries[i].Text = "A & B"
		}
	}
	p := CompilePacks(Public(), themeCat(t), []*PackFile{&f})
	core, th := p.core["en-XA"], p.theme["en-XA"]
	if _, ok := core["core.no.such.id"]; ok {
		t.Error("unknown id resolved")
	}
	if core["core.page.not_found"] != "A & B" {
		t.Errorf("& text = %q", core["core.page.not_found"])
	}
	if _, ok := th["nope"]; ok {
		t.Error("undeclared theme key kept")
	}
	if _, ok := th["age_min"]; ok {
		t.Error("theme text with wrong placeholders kept")
	}
	if th["breadcrumb_home"] == "" {
		t.Error("valid theme text dropped")
	}
}

func TestCompilePacksScopeAndEmpty(t *testing.T) {
	f := markerPack("en-XA", Public())
	f.Scope = "admin"
	if p := CompilePacks(Public(), nil, []*PackFile{&f, nil}); p != nil {
		t.Errorf("admin scope compiled: %v", p)
	}
	if p := CompilePacks(Public(), nil, nil); p != nil {
		t.Error("empty input must give nil")
	}
	if (*Packs)(nil).Len() != 0 {
		t.Error("nil Len")
	}
}

func TestCompilePacksFirstLocaleWinsAndInputKept(t *testing.T) {
	a := markerPack("en-XA", Public())
	b := markerPack("en-XA", Public())
	b.Entries[0].Text = "other"
	n, first := len(a.Entries), a.Entries[0].Text
	p := CompilePacks(Public(), nil, []*PackFile{&a, &b})
	if p.core["en-XA"][a.Entries[0].ID] != first {
		t.Error("first file must win")
	}
	if len(a.Entries) != n || a.Entries[0].Text != first {
		t.Error("input mutated")
	}
}

func TestThemeCatalogInvalidKey(t *testing.T) {
	if _, err := ThemeCatalog(map[string]string{"Bad Key": "x"}); err == nil {
		t.Error("invalid key accepted")
	}
}

func adminFixture(t *testing.T) *Catalog {
	t.Helper()
	c, err := NewAdminCatalog(Entry{ID: "admin.t.save", Text: "Save"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCompilePacksAdminScope(t *testing.T) {
	adm := adminFixture(t)
	f := markerPack("en-XA", adm)
	f.Scope = ScopeAdmin
	p := compilePacks(Public(), adm, nil, []*PackFile{&f})
	if got := p.AdminTexts("en-XA")["admin.t.save"]; got != "[xa] Save" {
		t.Fatalf("admin text = %q", got)
	}
	if p.Len() != 1 {
		t.Fatalf("Len = %d", p.Len())
	}
	if len(p.core) != 0 {
		t.Errorf("admin pack leaked into core texts: %v", p.core)
	}
	if p.AdminTexts("en-YY") != nil {
		t.Error("unknown locale has admin texts")
	}
}

func TestCompilePacksAdminKeepsPublicAndFirstWins(t *testing.T) {
	adm := adminFixture(t)
	a := markerPack("en-XA", adm)
	a.Scope = ScopeAdmin
	b := markerPack("en-XA", adm)
	b.Scope = ScopeAdmin
	b.Entries[0].Text = "other"
	pub := markerPack("en-XA", Public())
	p := compilePacks(Public(), adm, nil, []*PackFile{&a, &pub, &b})
	if p.core["en-XA"]["core.page.not_found"] == "" {
		t.Error("public texts lost after an admin file for the same locale")
	}
	if got := p.AdminTexts("en-XA")["admin.t.save"]; got != "[xa] Save" {
		t.Errorf("first admin file did not win: %q", got)
	}
	if p.Len() != 1 {
		t.Errorf("Len = %d, want 1 locale", p.Len())
	}
}

func TestAdminTextsNilSafe(t *testing.T) {
	if (*Packs)(nil).AdminTexts("x") != nil {
		t.Error("nil Packs returned texts")
	}
}

func TestPackResolverIgnoresAdminOnlyPacks(t *testing.T) {
	adm := adminFixture(t)
	f := markerPack("en-XA", adm)
	f.Scope = ScopeAdmin
	p := compilePacks(Public(), adm, nil, []*PackFile{&f})
	if p.Len() != 1 {
		t.Fatalf("Len = %d, want 1", p.Len())
	}
	if NewPackResolver(Public(), nil, p).Localized() {
		t.Error("admin-only pack made the public resolver localized")
	}
	pub := markerPack("en-XA", Public())
	p = compilePacks(Public(), adm, nil, []*PackFile{&f, &pub})
	if !NewPackResolver(Public(), nil, p).Localized() {
		t.Error("public pack did not make the resolver localized")
	}
}
