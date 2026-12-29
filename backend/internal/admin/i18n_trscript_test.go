package admin

import (
	"context"
	"html"
	"html/template"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/jsonx"
)

func TestAdminTrScript(t *testing.T) {
	st, _ := fixtureLanguages(t)
	if got := adminTrScript(&View{}, "admin.t.hello"); got != "" {
		t.Fatalf("english = %q", got)
	}
	v := &View{loc: st.AdminLocalizer(context.Background(), i18ntest.PseudoTag, "")}
	parse := func(s string) map[string]string {
		t.Helper()
		var m map[string]string
		if err := jsonx.Unmarshal([]byte(s), &m); err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		return m
	}
	ab := adminTrScript(v, "admin.t.hello", "admin.t.amp", "admin.no.such")
	m := parse(ab)
	if len(m) != 2 || m["admin.t.hello"] != i18ntest.Pseudo("Hello {name}") || m["admin.t.amp"] != i18ntest.Pseudo("Privacy & tracking") {
		t.Fatalf("map = %v", m)
	}
	if ba := adminTrScript(v, "admin.t.amp", "admin.t.hello"); ba != ab {
		t.Fatalf("order changes the output: %q vs %q", ab, ba)
	}
	if got := adminTrScript(map[string]any{"V": v}, "admin.t.amp"); len(parse(got)) != 1 {
		t.Fatalf("dict view = %q", got)
	}
	if got := adminTrScript(v, "admin.no.such"); got != "" {
		t.Fatalf("unknown id only = %q", got)
	}
}

func TestTrScriptTemplate(t *testing.T) {
	st, _ := fixtureLanguages(t)
	g := newRig(t)
	tpl, err := template.New("t").Funcs(g.a.funcMap()).Parse(`<div{{with trScript . "admin.t.amp"}} data-hm-t="{{.}}"{{end}}>`)
	if err != nil {
		t.Fatal(err)
	}
	run := func(v *View) string {
		var b strings.Builder
		if err := tpl.Execute(&b, v); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if got := run(&View{}); got != "<div>" {
		t.Fatalf("english = %q", got)
	}
	got := run(&View{loc: st.AdminLocalizer(context.Background(), i18ntest.PseudoTag, "")})
	if !strings.Contains(got, "&#34;") || strings.Contains(got, `{"`) {
		t.Fatalf("attribute not escaped: %q", got)
	}
	const pre = `<div data-hm-t="`
	val := html.UnescapeString(strings.TrimSuffix(strings.TrimPrefix(got, pre), `">`))
	var m map[string]string
	if err := jsonx.Unmarshal([]byte(val), &m); err != nil || m["admin.t.amp"] == "" {
		t.Fatalf("value %q: %v", val, err)
	}
}

func TestAdminTrScriptPluralForms(t *testing.T) {
	st, _ := fixtureLanguages(t)
	v := &View{loc: st.AdminLocalizer(context.Background(), i18ntest.PseudoTag, "")}
	var m map[string]string
	if err := jsonx.Unmarshal([]byte(adminTrScript(v, "admin.t.items", "admin.t.hello")), &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 3 || m["admin.t.items"] != i18ntest.Pseudo("{n} items") || m["admin.t.items:one"] != i18ntest.Pseudo("{n} item") || m["admin.t.hello"] == "" {
		t.Fatalf("map = %v", m)
	}
	if _, ok := m["admin.t.hello:one"]; ok {
		t.Fatalf("an id without plural forms got a form key: %v", m)
	}
	if got := adminTrScript(&View{}, "admin.t.items"); got != "" {
		t.Fatalf("english = %q", got)
	}
	eng := &View{}
	if n := testing.AllocsPerRun(100, func() { _ = adminTrScript(eng, "admin.t.items", "admin.t.hello") }); n > 0 {
		t.Fatalf("english path allocates %v", n)
	}
}
