package schemaform

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
)

const enumLabelSchema = `{"type":"object","properties":{"kind":{"type":"string","enum":["IceCreamShop","Park"]}}}`

func renderEnum(t *testing.T, labels map[string]func(string) string) string {
	t.Helper()
	out, err := Render(jsontext.Value(enumLabelSchema), map[string]any{"kind": "Park"}, Options{Prefix: "n.", EnumLabels: labels})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestEnumLabelsOverride(t *testing.T) {
	t.Parallel()
	out := renderEnum(t, map[string]func(string) string{"kind": func(v string) string {
		if v == "IceCreamShop" {
			return "Ice cream shop"
		}
		return ""
	}})
	for _, want := range []string{`<option value="IceCreamShop">Ice cream shop</option>`, `<option value="Park" selected>Park</option>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

func TestEnumLabelsAbsentKeepsDerived(t *testing.T) {
	t.Parallel()
	out := renderEnum(t, nil)
	if !strings.Contains(out, ">"+optionLabel("IceCreamShop")+"</option>") {
		t.Errorf("derived label missing: %s", out)
	}
}
