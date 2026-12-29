package i18n_test

import (
	"slices"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func adminFixture(t *testing.T) *i18n.Catalog {
	t.Helper()
	adm, err := i18n.NewAdminCatalog(
		i18n.Entry{ID: "admin.t.hello", Text: "Hello {name}"},
		i18n.Entry{ID: "admin.t.items", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	return adm
}

func adminPacks(t *testing.T, adm *i18n.Catalog) *i18n.Packs {
	t.Helper()
	mir := i18ntest.PackFile(adm, i18n.ScopeAdmin, i18ntest.MirroredTag, i18ntest.Mirrored)
	pub := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	return i18n.CompilePacksWith(i18n.Public(), adm, nil, []*i18n.PackFile{&mir, &pub})
}

func TestAdminResolverUsesAdminPackText(t *testing.T) {
	adm := adminFixture(t)
	r := i18n.NewAdminResolver(adm, adminPacks(t, adm))
	want := i18ntest.Mirrored("Hello {name}")
	want = i18n.Format(want, i18n.A("name", "Ann"))
	if got := r.For(i18ntest.MirroredTag).T("admin.t.hello", i18n.A("name", "Ann")); got != want {
		t.Fatalf("mirrored = %q, want %q", got, want)
	}
	if got := r.For("en").T("admin.t.hello", i18n.A("name", "Ann")); got != "Hello Ann" {
		t.Fatalf("english = %q", got)
	}
	if got := r.For(i18ntest.PseudoTag).T("admin.t.hello", i18n.A("name", "Ann")); got != "Hello Ann" {
		t.Fatalf("a locale with no admin text = %q, want English", got)
	}
	if got := r.For("en").Plural("admin.t.items", 1); got != "1 item" {
		t.Fatalf("plural = %q", got)
	}
}

func TestAdminResolverDoesNotServePublicIDs(t *testing.T) {
	adm := adminFixture(t)
	r := i18n.NewAdminResolver(adm, adminPacks(t, adm))
	id := i18n.Public().IDs()[0]
	if got := r.For(i18ntest.PseudoTag).T(id); got != id {
		t.Fatalf("public id served by the admin resolver: %q", got)
	}
}

func TestAdminLocales(t *testing.T) {
	adm := adminFixture(t)
	p := adminPacks(t, adm)
	if got := p.AdminLocales(); !slices.Equal(got, []string{i18ntest.MirroredTag}) {
		t.Fatalf("AdminLocales = %v", got)
	}
	// A file with no known ids compiles to nothing.
	other, _ := i18n.NewAdminCatalog(i18n.Entry{ID: "admin.t.other", Text: "Other"})
	f := i18ntest.PackFile(other, i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo)
	if got := i18n.CompilePacksWith(i18n.Public(), adm, nil, []*i18n.PackFile{&f}).AdminLocales(); got != nil {
		t.Fatalf("AdminLocales of an unknown-id file = %v", got)
	}
	var nilPacks *i18n.Packs
	if nilPacks.AdminLocales() != nil {
		t.Fatal("nil Packs lists locales")
	}
}

func TestShippedAdminCatalogCompilesNoAdminText(t *testing.T) {
	adm := adminFixture(t)
	f := i18ntest.PackFile(adm, i18n.ScopeAdmin, i18ntest.MirroredTag, i18ntest.Mirrored)
	if got := i18n.CompilePacks(i18n.Public(), nil, []*i18n.PackFile{&f}).AdminLocales(); got != nil {
		t.Fatalf("shipped catalog compiled admin text: %v", got)
	}
}
