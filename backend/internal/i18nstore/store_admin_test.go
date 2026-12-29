package i18nstore

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

var testAdm = func() *i18n.Catalog {
	c, err := i18n.NewAdminCatalog(i18n.Entry{ID: "admin.t.hello", Text: "Hello {name}"})
	if err != nil {
		panic(err)
	}
	return c
}()

func adminSnapshot(t *testing.T, files ...i18n.PackFile) *Snapshot {
	t.Helper()
	ptrs := make([]*i18n.PackFile, len(files))
	for i := range files {
		ptrs[i] = &files[i]
	}
	p := i18n.CompilePacksWith(testCat, testAdm, nil, ptrs)
	return NewStaticAdmin(testCat, testAdm, p).Get(context.Background())
}

func bothAdminPacks() []i18n.PackFile {
	return []i18n.PackFile{
		i18ntest.PackFile(testAdm, i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo),
		i18ntest.PackFile(testAdm, i18n.ScopeAdmin, i18ntest.MirroredTag, i18ntest.Mirrored),
	}
}

func TestSnapshotAdminFor(t *testing.T) {
	sn := adminSnapshot(t, bothAdminPacks()...)
	tests := []struct {
		pref, def, want string
		text            func(string) string
	}{
		{i18ntest.MirroredTag, "", i18ntest.MirroredTag, i18ntest.Mirrored},
		{"", i18ntest.PseudoTag, i18ntest.PseudoTag, i18ntest.Pseudo},
		{"fr", i18ntest.PseudoTag, i18ntest.PseudoTag, i18ntest.Pseudo}, // pack gone: falls through
		{"en", i18ntest.PseudoTag, "en", nil},                           // explicit English wins
		{"", "", "en", nil},
		{"en-arab-xb", "", i18ntest.MirroredTag, i18ntest.Mirrored}, // normalized on a miss
		{"not a tag!", i18ntest.PseudoTag, i18ntest.PseudoTag, i18ntest.Pseudo},
	}
	for _, tc := range tests {
		l := sn.AdminFor(tc.pref, tc.def)
		if l.Locale() != tc.want {
			t.Errorf("AdminFor(%q, %q).Locale() = %q, want %q", tc.pref, tc.def, l.Locale(), tc.want)
		}
		want := "Hello Ann"
		if tc.text != nil {
			want = i18n.Format(tc.text("Hello {name}"), i18n.A("name", "Ann"))
		}
		if got := l.T("admin.t.hello", i18n.A("name", "Ann")); got != want {
			t.Errorf("AdminFor(%q, %q) text = %q, want %q", tc.pref, tc.def, got, want)
		}
	}
}

func TestSnapshotAdminLocales(t *testing.T) {
	sn := adminSnapshot(t, bothAdminPacks()...)
	got := sn.AdminLocales()
	if !slices.Equal(got, []string{i18ntest.MirroredTag, i18ntest.PseudoTag}) {
		t.Fatalf("AdminLocales = %v", got)
	}
	got[0] = "zz"
	if sn.AdminLocales()[0] != i18ntest.MirroredTag {
		t.Fatal("mutating the returned slice changed the snapshot")
	}
}

func TestSnapshotAdminPublicOnlyPack(t *testing.T) {
	pub := i18ntest.PackFile(testCat, i18n.ScopePublic, i18ntest.PseudoTag, i18ntest.Pseudo)
	sn := adminSnapshot(t, pub)
	if sn.AdminLocales() != nil {
		t.Fatalf("a public-only pack lists admin locales: %v", sn.AdminLocales())
	}
	if l := sn.AdminFor(i18ntest.PseudoTag, ""); l.Locale() != "en" {
		t.Fatalf("a public-only pack served admin text: %q", l.Locale())
	}
}

func TestSnapshotAdminForAllocs(t *testing.T) {
	none := adminSnapshot(t)
	if n := testing.AllocsPerRun(100, func() { none.AdminFor(i18ntest.PseudoTag, "") }); n != 0 {
		t.Fatalf("no admin packs: %v allocs, want 0", n)
	}
	with := adminSnapshot(t, bothAdminPacks()...)
	if n := testing.AllocsPerRun(100, func() { with.AdminFor(i18ntest.PseudoTag, "") }); n != 0 {
		t.Fatalf("exact stored tag: %v allocs, want 0", n)
	}
}

func TestStoreAdminShippedCatalogIsEnglish(t *testing.T) {
	f := i18ntest.PackFile(testAdm, i18n.ScopeAdmin, i18ntest.MirroredTag, i18ntest.Mirrored)
	p := i18n.CompilePacks(testCat, nil, []*i18n.PackFile{&f})
	st := NewStaticPacks(testCat, nil, p)
	ctx := context.Background()
	if l := st.AdminLocalizer(ctx, i18ntest.MirroredTag, ""); l.Locale() != "en" {
		t.Fatalf("shipped admin catalog resolved %q, want en", l.Locale())
	}
	if st.AdminLocales(ctx) != nil {
		t.Fatalf("AdminLocales = %v", st.AdminLocales(ctx))
	}
	if l := NewStatic(testCat, nil).AdminLocalizer(ctx, "", ""); l.Locale() != "en" {
		t.Fatalf("NewStatic resolved %q", l.Locale())
	}
}

func baseAdminSnapshot(t *testing.T) *Snapshot {
	t.Helper()
	return adminSnapshot(t,
		i18ntest.PackFile(testAdm, i18n.ScopeAdmin, "fr", i18ntest.Pseudo),
		i18ntest.PackFile(testAdm, i18n.ScopeAdmin, "sr", i18ntest.Pseudo),
		i18ntest.PackFile(testAdm, i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo),
	)
}

func TestSnapshotAdminForBaseLanguage(t *testing.T) {
	sn := baseAdminSnapshot(t)
	l := sn.AdminFor("fr-CA", "")
	if l.Locale() != "fr-CA" {
		t.Fatalf("fr-CA Locale() = %q, want fr-CA", l.Locale())
	}
	if got, want := l.T("admin.t.hello", i18n.A("name", "Ann")), i18n.Format(i18ntest.Pseudo("Hello {name}"), i18n.A("name", "Ann")); got != want {
		t.Fatalf("fr-CA text = %q, want the fr pack text %q", got, want)
	}
	if l := sn.AdminFor("sr-Latn", ""); l.Locale() != "en" {
		t.Fatalf("sr-Latn over an sr pack = %q, want en", l.Locale())
	}
	if l := sn.AdminFor("en", i18ntest.PseudoTag); l.Locale() != "en" {
		t.Fatalf("explicit en = %q, want en", l.Locale())
	}
}

func TestSnapshotAdminForBaseAllocs(t *testing.T) {
	sn := baseAdminSnapshot(t)
	if n := testing.AllocsPerRun(100, func() { sn.AdminFor("en", i18ntest.PseudoTag) }); n != 0 {
		t.Fatalf("stored en: %v allocs, want 0", n)
	}
	for _, tag := range []string{"fr-CA", "xx"} {
		sn.AdminFor(tag, "") // warm the memo
		if n := testing.AllocsPerRun(100, func() { sn.AdminFor(tag, "") }); n != 0 {
			t.Fatalf("warm %s: %v allocs, want 0", tag, n)
		}
	}
}

func TestSnapshotAdminMemoBounded(t *testing.T) {
	sn := baseAdminSnapshot(t)
	for i := range 70 {
		sn.AdminFor(fmt.Sprintf("x%c%c", 'a'+i/26, 'a'+i%26), "")
	}
	if n := sn.admN.Load(); n > maxMemo {
		t.Fatalf("admin memo holds %d entries, want <= %d", n, maxMemo)
	}
}
