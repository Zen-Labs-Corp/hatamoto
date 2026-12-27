package render

import (
	"strings"
	"testing"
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
