package schemaform

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/i18nstore"
)

const wordsSchema = `{"type":"object","properties":{
"title":{"type":"string","title":"Title","x-hm-group":"Profile"},
"list":{"type":"array","title":"Rows","x-hm-item-label":"row","items":{"type":"object","properties":{"q":{"type":"string","title":"Q"},"name":{"type":"string","title":"Name"}}}},
"notes":{"type":"array","title":"Notes","x-hm-field":"lines","items":{"type":"string"},"x-hm-group":"More"},
"key":{"type":"string","title":"Key","writeOnly":true}}}`

func TestRenderWords(t *testing.T) {
	t.Parallel()

	pf := i18ntest.PackFile(i18n.Admin(), i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo)
	packs := i18n.CompilePacksWith(i18n.Public(), i18n.Admin(), nil, []*i18n.PackFile{&pf})
	pseudo := i18nstore.NewStaticAdmin(i18n.Public(), i18n.Admin(), packs).AdminLocalizer(context.Background(), i18ntest.PseudoTag, "")
	values := map[string]any{"list": []any{map[string]any{"q": "one"}, map[string]any{"name": "Ada"}}}
	render := func(t *testing.T, opt Options, secrets, lost map[string]bool) string {
		t.Helper()
		opt.Secrets, opt.Unreadable = secrets, lost
		out, err := Render([]byte(wordsSchema), values, opt)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	check := func(t *testing.T, out string, wants []string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("output lacks %q", w)
			}
		}
	}
	stored := map[string]bool{"key": true}

	t.Run("english", func(t *testing.T) {
		t.Parallel()
		out := render(t, Options{}, stored, nil)
		check(t, out, []string{`>Profile</h3>`, `Add row`, `>Item 1</summary>`, `>Ada</summary>`, `placeholder="One item per line"`, `placeholder="Stored. Leave blank to keep it."`})
		check(t, render(t, Options{}, nil, map[string]bool{"key": true}), []string{`placeholder="Enter this value again"`})
	})
	t.Run("pseudo", func(t *testing.T) {
		t.Parallel()
		out := render(t, Options{Localizer: pseudo}, stored, nil)
		check(t, out, []string{
			`>` + i18n.Format(i18ntest.Pseudo("Item {n}"), i18n.A("n", "1")) + `</summary>`,
			`>Ada</summary>`,
			`placeholder="` + i18ntest.Pseudo("One item per line") + `"`,
			`placeholder="` + i18ntest.Pseudo("Stored. Leave blank to keep it.") + `"`,
		})
		lost := render(t, Options{Localizer: pseudo}, nil, map[string]bool{"key": true})
		check(t, lost, []string{`placeholder="` + i18ntest.Pseudo("Enter this value again") + `"`})
	})
	t.Run("override", func(t *testing.T) {
		t.Parallel()
		for _, sections := range []bool{false, true} {
			out := render(t, Options{Sections: sections, Groups: map[string]string{"Profile": "[xx] Profile"}, ItemLabels: map[string]string{"list": "[xx] Row"}}, nil, nil)
			check(t, out, []string{`>[xx] Profile</h3>`, `>More</h3>`, `Add [xx] Row`, `>Ada</summary>`})
			if strings.Contains(out, `>Profile</h3>`) {
				t.Errorf("sections %v: the schema heading is still shown", sections)
			}
		}
	})
	for name, opt := range map[string]Options{
		"control nil":   {},
		"control empty": {Groups: map[string]string{"Profile": ""}, ItemLabels: map[string]string{"list": ""}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			check(t, render(t, opt, nil, nil), []string{`>Profile</h3>`, `Add row`})
		})
	}
}
