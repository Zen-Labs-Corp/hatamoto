package admin

import (
	"context"
	"html/template"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestTrustedEnglish(t *testing.T) {
	if _, ok := trustedEnglish("it's", "it's").(template.HTML); !ok {
		t.Error("plain English with an apostrophe should be template.HTML")
	}
	for name, c := range map[string][2]string{
		"pack":      {i18ntest.Pseudo("it's"), "it's"},
		"ampersand": {"a & b", "a & b"},
		"quote":     {`say "x"`, `say "x"`},
		"angle":     {"a <b>", "a <b>"},
		"nul":       {"a\x00b", "a\x00b"},
	} {
		if _, ok := trustedEnglish(c[0], c[1]).(string); !ok {
			t.Errorf("%s: want a plain string", name)
		}
	}
}

func TestTrText(t *testing.T) {
	st, _ := fixtureLanguages(t)
	g := newRig(t)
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
	const id = "admin.error.back_admin"
	if got := run(`<p>{{trText . "`+id+`"}}</p>`, &View{}); got != "<p>Back to the admin</p>" {
		t.Fatalf("english: %q", got)
	}
	if got := run(`<a title="{{trText . "`+id+`"}}">x</a>`, &View{}); got != `<a title="Back to the admin">x</a>` {
		t.Fatalf("attribute: %q", got)
	}
	pseudo := &View{loc: st.AdminLocalizer(context.Background(), i18ntest.PseudoTag, "")}
	if got := run(`{{trText . "admin.t.hello"}}`, pseudo); got != template.HTMLEscapeString(i18ntest.Pseudo("Hello {name}")) {
		t.Fatalf("pseudo: %q", got)
	}
	if got := run(`{{trText . "admin.no.such"}}`, &View{}); got != "admin.no.such" {
		t.Fatalf("unknown id: %q", got)
	}
}
