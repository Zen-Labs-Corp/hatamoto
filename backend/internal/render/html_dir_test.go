package render

import (
	"html/template"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestHTMLDir(t *testing.T) {
	t.Parallel()
	e := newTestEngine(t, Options{})
	render := func(lang string) string {
		v := minimalView()
		v.Site.Language = lang
		return renderToString(t, e, v)
	}
	if out := render("ar"); !strings.Contains(out, `<html lang="ar" dir="rtl" data-hm-contract="1"`) {
		t.Errorf("ar: want dir=rtl on <html>:\n%.300s", out)
	}
	for _, tc := range []struct{ lang, attr string }{{"en", "en"}, {"fr-FR", "fr-FR"}, {"", "en"}} {
		out := render(tc.lang)
		if !strings.Contains(out, `<html lang="`+tc.attr+`" data-hm-contract="1"`) {
			t.Errorf("%q: unexpected <html>:\n%.300s", tc.lang, out)
		}
		if strings.Contains(out, " dir=") {
			t.Errorf("%q: prints a dir attribute", tc.lang)
		}
	}
	for name, call := range map[string]func(*strings.Builder, *PageView) error{
		"not found": func(b *strings.Builder, v *PageView) error { return e.RenderNotFound(b, v) },
		"error":     func(b *strings.Builder, v *PageView) error { return e.RenderError(b, v, 500) },
	} {
		v := minimalView()
		v.Site.Language = "ar"
		var b strings.Builder
		if err := call(&b, v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(b.String(), ` dir="rtl"`) {
			t.Errorf("%s: no dir=rtl", name)
		}
	}
}

// A mirrored pack (right-to-left script) drives dir and text on the not-found
// and error pages (the error page's theme text comes from the pack), with the pack's & printed escaped exactly once.
func TestHTMLDirMirroredPack(t *testing.T) {
	t.Parallel()
	tag := i18ntest.MirroredTag
	amp := func(s string) string { return i18ntest.Mirrored(s) + " & co" }
	themeCat, err := i18n.ThemeCatalog(BuiltinStrings())
	if err != nil {
		t.Fatal(err)
	}
	pf := i18ntest.PackFile(i18n.Public(), i18n.ScopePublic, tag, amp)
	th := i18ntest.PackFile(themeCat, i18n.ScopePublic, tag, amp)
	pf.Entries = append(pf.Entries, th.Entries...)
	l := i18n.NewPackResolver(i18n.Public(), nil, i18n.CompilePacks(i18n.Public(), themeCat, []*i18n.PackFile{&pf})).For(tag)
	themePack, _ := l.ThemePack()
	if themePack["error_message"] == "" {
		t.Fatal("localizer holds no theme pack text for error_message")
	}
	nf, _ := i18n.Public().Lookup("core.page.not_found")
	e := newTestEngine(t, Options{})
	for name, call := range map[string]func(*strings.Builder, *PageView) error{
		"not found": func(b *strings.Builder, v *PageView) error { return e.RenderNotFound(b, v) },
		"error":     func(b *strings.Builder, v *PageView) error { return e.RenderError(b, v, 500) },
	} {
		v := minimalView()
		v.Page.Title = ""
		v.Site.Language = tag
		v.Localizer = l
		v.StringOverrides = themePack // the server layers the theme pack text this way (chainThemeStrings)
		var b strings.Builder
		if err := call(&b, v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out := b.String()
		if !strings.Contains(out, `<html lang="en-Arab-XB" dir="rtl" data-hm-contract="1"`) {
			t.Errorf("%s: unexpected <html>:\n%.300s", name, out)
		}
		if name == "error" {
			if want := "<p>" + template.HTMLEscapeString(amp(BuiltinStrings()["error_message"])) + "</p>"; !strings.Contains(out, want) {
				t.Errorf("%s: want %q in:\n%s", name, want, out)
			}
		}
		if name == "not found" {
			if want := "<title>" + template.HTMLEscapeString(amp(nf.Text)) + " | Test Site</title>"; !strings.Contains(out, want) {
				t.Errorf("%s: want %q in:\n%s", name, want, out)
			}
		}
		if strings.Contains(out, "&amp;amp;") {
			t.Errorf("%s: pack text escaped twice", name)
		}
	}
}
