package app

import (
	"bytes"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/schemaimpact"
)

func TestFormatImpactBreaking(t *testing.T) {
	rep := &schemaimpact.Report{
		Type: "event", Fingerprint: "event@4f2a", Proposed: "event@9c1d", Breaking: true,
		Changes: []entity.FieldChange{
			{Field: "seats", Kind: entity.ChangeRemoved, Breaking: true},
			{Field: "city", Kind: entity.ChangeAdded},
		},
		Plugins: []schemaimpact.PluginUse{
			{Name: "agenda", Via: "uses_types", Declared: "0000"},
			{Name: "writer", Via: "entity_schema", Fields: []string{"seats"}},
		},
		Templates: []schemaimpact.TemplateUse{
			{Package: "fancy", File: "layouts/single-event.html", Line: 12, Field: "seats", Certain: true},
			{Package: "fancy", File: "layouts/single.html", Line: 3, Field: "seats"},
		},
	}
	var b bytes.Buffer
	formatImpact(&b, rep)
	want := `event@4f2a -> event@9c1d (breaking)
changes:
  seats removed (breaking)
  city added
plugins:
  agenda: built against event@0000 (out of date)
  writer: writes this type: seats
templates:
  fancy: fancy/layouts/single-event.html:12 uses seats
  fancy: fancy/layouts/single.html:3 may use seats
`
	if b.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestFormatImpactDependentsOnly(t *testing.T) {
	var b bytes.Buffer
	formatImpact(&b, &schemaimpact.Report{Type: "event", Fingerprint: "event@4f2a"})
	if b.String() != "event@4f2a\n" {
		t.Fatalf("%q", b.String())
	}
}

func TestRenameFlag(t *testing.T) {
	r := renameFlag{}
	if err := r.Set("a=b"); err != nil || r["a"] != "b" {
		t.Fatalf("%v %v", err, r)
	}
	for _, bad := range []string{"ab", "=b", "a="} {
		if err := r.Set(bad); err == nil || !strings.Contains(err.Error(), "old=new") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
