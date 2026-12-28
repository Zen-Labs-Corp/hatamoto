package admin

import (
	"context"
	"html/template"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/i18nstore"
)

// adminFixtureCatalog holds the admin ids the tests translate: the shipped
// admin catalog is empty until the admin strings land.
func adminFixtureCatalog(t *testing.T) *i18n.Catalog {
	t.Helper()
	c, err := i18n.NewAdminCatalog(
		i18n.Entry{ID: "admin.t.hello", Text: "Hello {name}"},
		i18n.Entry{ID: "admin.t.items", Text: "{n} items", Plural: map[string]string{"one": "{n} item"}},
		i18n.Entry{ID: "admin.t.amp", Text: "Privacy & tracking"},
	)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// fixtureLanguages is a store serving the pseudo (left-to-right) and mirrored
// (right-to-left) admin packs over the fixture catalog.
func fixtureLanguages(t *testing.T) (*i18nstore.Store, *i18n.Catalog) {
	t.Helper()
	adm := adminFixtureCatalog(t)
	ps := i18ntest.PackFile(adm, i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo)
	mr := i18ntest.PackFile(adm, i18n.ScopeAdmin, i18ntest.MirroredTag, i18ntest.Mirrored)
	packs := i18n.CompilePacksWith(i18n.Public(), adm, nil, []*i18n.PackFile{&ps, &mr})
	return i18nstore.NewStaticAdmin(i18n.Public(), adm, packs), adm
}

func TestAdminLanguageHTMLTag(t *testing.T) {
	st, _ := fixtureLanguages(t)
	withStore := func(d *Deps) { d.AdminLanguages = st }
	setDefault := func(tag string) func(*Deps) {
		return func(d *Deps) { d.Site.(*fakeSite).cfg.AdminLanguage = tag }
	}
	tests := []struct {
		name     string
		mutate   []func(*Deps)
		userLang string
		path     string
		token    string
		want     string
		notWant  string
	}{
		{"user preference, rtl", []func(*Deps){withStore}, i18ntest.MirroredTag, "/admin/profile", "owner-token", `<html lang="en-Arab-XB" dir="rtl" `, ""},
		{"site default, ltr", []func(*Deps){withStore, setDefault(i18ntest.PseudoTag)}, "", "/admin/settings/general", "owner-token", `<html lang="en-XA" data-admin-theme`, ` dir=`},
		{"sign-in uses the default", []func(*Deps){withStore, setDefault(i18ntest.MirroredTag)}, "", "/admin/login", "", `<html lang="en-Arab-XB" dir="rtl" `, ""},
		{"preference without a pack falls through", []func(*Deps){withStore, setDefault(i18ntest.PseudoTag)}, "fr", "/admin/profile", "owner-token", `<html lang="en-XA" data-admin-theme`, ""},
		{"explicit English beats the default", []func(*Deps){withStore, setDefault(i18ntest.PseudoTag)}, "en", "/admin/profile", "owner-token", `<html lang="en" data-admin-theme`, ""},
		{"no dep is English", nil, "", "/admin/login", "", `<html lang="en" data-admin-theme`, ` dir=`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g := newRig(t, tc.mutate...)
			if tc.userLang != "" {
				g.owner.Language = ptr(tc.userLang)
			}
			rec := g.do("GET", tc.path, tc.token, nil, nil)
			if rec.Code != 200 {
				t.Fatalf("%s: status %d", tc.path, rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, tc.want) {
				t.Fatalf("missing %q in %s", tc.want, firstLines(body, 3))
			}
			if tc.notWant != "" && strings.Contains(firstLines(body, 3), tc.notWant) {
				t.Fatalf("unexpected %q in %s", tc.notWant, firstLines(body, 3))
			}
		})
	}
}

func firstLines(s string, n int) string {
	lines := strings.SplitN(s, "\n", n+1)
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n")
}

func TestAdminTr(t *testing.T) {
	st, _ := fixtureLanguages(t)
	g := newRig(t)
	mirrored := &View{loc: st.AdminLocalizer(context.Background(), i18ntest.MirroredTag, "")}
	run := func(src string, data any) string {
		t.Helper()
		tpl, err := template.New("t").Funcs(g.a.funcMap()).Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		if err := tpl.Execute(&b, data); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	want := i18n.Format(i18ntest.Mirrored("Hello {name}"), i18n.A("name", "Ann")) + "|" +
		i18n.Format(i18ntest.Mirrored("Hello {name}"), i18n.A("name", "Bo"))
	src := `{{tr . "admin.t.hello" "name" "Ann"}}|{{tr (dict "V" .) "admin.t.hello" "name" "Bo"}}`
	if got := run(src, mirrored); got != want {
		t.Fatalf("mirrored view: %q, want %q", got, want)
	}
	// A zero View serves the shipped admin catalog, which is empty until the
	// admin strings land: an unknown id prints as itself.
	if got := run(src, &View{}); got != "admin.t.hello|admin.t.hello" {
		t.Fatalf("zero view: %q", got)
	}
	if got := run(`{{tr . "admin.t.items" 3}}`, nil); got != "admin.t.items" {
		t.Fatalf("nil dot: %q", got)
	}
	enView := &View{loc: i18nstore.NewStaticAdmin(i18n.Public(), adminFixtureCatalog(t), nil).AdminLocalizer(context.Background(), "", "")}
	if got := run(`{{tr . "admin.t.items" 1}}/{{tr . "admin.t.items" 3}}`, enView); got != "1 item/3 items" {
		t.Fatalf("plural: %q", got)
	}
	if got := run(`{{tr . "admin.t.amp"}}`, mirrored); !strings.Contains(got, "&amp;") || strings.Contains(got, "& ") {
		t.Fatalf("pack text is not escaped: %q", got)
	}
	if got := enView.T("admin.t.hello", i18n.A("name", "X")); got != "Hello X" {
		t.Fatalf("T = %q", got)
	}
	if got := (&View{}).T("admin.t.hello"); got != "admin.t.hello" {
		t.Fatalf("zero View T = %q", got)
	}
}

func TestAdminLanguageNoDepNoAllocs(t *testing.T) {
	g := newRig(t)
	ctx := context.Background()
	if n := testing.AllocsPerRun(100, func() { _ = g.a.adminLocalizer(ctx, nil, nil) }); n != 0 {
		t.Fatalf("%v allocs on the English path, want 0", n)
	}
	if viewDir("en") != "ltr" || viewDir("") != "ltr" || viewDir(i18ntest.MirroredTag) != "rtl" {
		t.Fatal("viewDir")
	}
}
