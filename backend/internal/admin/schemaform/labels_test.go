package schemaform

import (
	"context"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/i18nstore"
)

const labelsSchema = `{"type":"object","properties":{
"a":{"type":"string","title":"Title A"},
"k":{"type":"string","enum":["x","y"],"title":"Title K"},
"o":{"type":"object","title":"Title O","properties":{"s":{"type":"string","title":"Title S"}}},
"list":{"type":"array","title":"Title List","items":{"type":"object","properties":{"q":{"type":"string","title":"Title Q"}}}},
"tags":{"type":"array","title":"Title Tags","items":{"type":"string","format":"uri"}},
"key":{"type":"string","title":"Title Key","writeOnly":true}}}`

func TestRenderLabels(t *testing.T) {
	t.Parallel()

	values := map[string]any{"list": []any{map[string]any{"q": "one"}}, "tags": []any{"https://example.com"}}
	render := func(t *testing.T, labels map[string]string) string {
		t.Helper()
		out, err := Render([]byte(labelsSchema), values, Options{Labels: labels})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	check := func(t *testing.T, out string, want []string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("missing %q in:\n%s", w, out)
			}
		}
	}

	t.Run("override", func(t *testing.T) {
		t.Parallel()
		out := render(t, map[string]string{"a": "Alpha", "k": "Kind", "o": "Obj", "o.s": "Sub", "list": "Rows", "list.q": "Question", "tags": "Links", "key": "Secret"})
		check(t, out, []string{
			`for="sf-a">Alpha<`, `placeholder="Enter Alpha"`,
			`<option value="">Select Kind</option>`,
			`<legend class="hm-field__label">Obj</legend>`, `for="sf-o-s">Sub<`,
			`for="sf-list-0-q">Question<`, `aria-label="Move Rows item 1 up"`,
			`Links 1`, `placeholder="Enter Links"`, `placeholder="Enter Secret"`,
		})
		if strings.Contains(out, "Title A") || strings.Contains(out, "Title Q") {
			t.Error("a title survived its override")
		}
	})

	for name, labels := range map[string]map[string]string{"nil": nil, "empty entry": {"a": ""}} {
		t.Run("control "+name, func(t *testing.T) {
			t.Parallel()
			check(t, render(t, labels), []string{`for="sf-a">Title A<`, `placeholder="Enter Title A"`, `<option value="">Select Title K</option>`, `for="sf-list-0-q">Title Q<`, `placeholder="Enter Tags"`})
		})
	}
}

func TestRenderLabelsTranslatePlaceholders(t *testing.T) {
	t.Parallel()

	pf := i18ntest.PackFile(i18n.Admin(), i18n.ScopeAdmin, i18ntest.PseudoTag, i18ntest.Pseudo)
	packs := i18n.CompilePacksWith(i18n.Public(), i18n.Admin(), nil, []*i18n.PackFile{&pf})
	l := i18nstore.NewStaticAdmin(i18n.Public(), i18n.Admin(), packs).AdminLocalizer(context.Background(), i18ntest.PseudoTag, "")
	values := map[string]any{"tags": []any{"https://example.com"}}
	out, err := Render([]byte(labelsSchema), values, Options{Localizer: l, Labels: map[string]string{"a": "Alpha", "k": "Kind", "tags": "Links"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`placeholder="` + i18n.Format(i18ntest.Pseudo("Enter {label}"), i18n.A("label", "Alpha")) + `"`,
		`<option value="">` + i18n.Format(i18ntest.Pseudo("Select {label}"), i18n.A("label", "Kind")) + `</option>`,
		`placeholder="` + i18n.Format(i18ntest.Pseudo("Enter {label}"), i18n.A("label", "Links")) + `"`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
