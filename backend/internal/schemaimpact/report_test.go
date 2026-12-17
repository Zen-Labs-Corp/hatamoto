package schemaimpact

import (
	"context"
	"encoding/json/jsontext"
	"io/fs"
	"testing"
	"testing/fstest"

	"hatamoto.dev/core/internal/entity"
)

const eventSchema = `{"properties":{"venue":{"type":"string"},"seats":{"type":"integer"},"city":{"type":"string"}},"required":["venue"]}`

func eventType() *entity.EntitySchema {
	return &entity.EntitySchema{Slug: "event", Schema: jsontext.Value(eventSchema)}
}

type fakeSource struct {
	pkgs  []Package
	opens *int
}

func (f fakeSource) Packages(context.Context) ([]Package, error) { return f.pkgs, nil }

func theme(opens *int) Package {
	return Package{Kind: "theme", Name: "fancy", SHA: "abc", Active: true, Open: func(context.Context) (fs.FS, error) {
		if opens != nil {
			*opens++
		}
		return fstest.MapFS{
			"layouts/single-event.html": {Data: []byte("<h1>{{.Title}}</h1>\n<p>{{.Attrs.venue}}</p>\n<p>{{.Attrs.seats}}</p>")},
			"layouts/single.html":       {Data: []byte("{{.Attrs.city}} {{.Attrs.title}}")},
		}, nil
	}}
}

func plugin(manifest string) Package {
	return Package{Kind: "plugin", Name: "agenda", SHA: "p1", Manifest: jsontext.Value(manifest)}
}

func TestImpactRemovedFieldReportsLine(t *testing.T) {
	a := New(fakeSource{pkgs: []Package{theme(nil)}})
	proposed := jsontext.Value(`{"properties":{"venue":{"type":"string"},"city":{"type":"string"}},"required":["venue"]}`)
	rep, err := a.Impact(context.Background(), eventType(), proposed, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Breaking || rep.Confirm == "" {
		t.Fatalf("%+v", rep)
	}
	var seats, city *TemplateUse
	for i, u := range rep.Templates {
		switch u.Field {
		case "seats":
			seats = &rep.Templates[i]
		case "city":
			city = &rep.Templates[i]
		case "venue":
			t.Errorf("unchanged field reported: %+v", u)
		}
	}
	if seats == nil || seats.File != "layouts/single-event.html" || seats.Line != 3 || !seats.Certain || seats.Package != "fancy" || !seats.Active {
		t.Fatalf("seats: %+v", rep.Templates)
	}
	if city != nil {
		t.Fatalf("city is not changed: %+v", city)
	}
}

func TestImpactUnscopedOnlyForBreaking(t *testing.T) {
	a := New(fakeSource{pkgs: []Package{theme(nil)}})
	// city becomes an enum: changed but not breaking, so the unscoped ref stays quiet.
	soft := jsontext.Value(`{"properties":{"venue":{"type":"string"},"seats":{"type":"integer"},"city":{"type":"string","enum":["a"]}},"required":["venue"]}`)
	rep, err := a.Impact(context.Background(), eventType(), soft, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Breaking || len(rep.Templates) != 0 {
		t.Fatalf("%+v", rep)
	}
	hard := jsontext.Value(`{"properties":{"venue":{"type":"string"},"seats":{"type":"integer"}},"required":["venue"]}`)
	rep, err = a.Impact(context.Background(), eventType(), hard, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Templates) != 1 || rep.Templates[0].Field != "city" || rep.Templates[0].Certain {
		t.Fatalf("%+v", rep.Templates)
	}
}

func TestImpactPlugins(t *testing.T) {
	fp, _ := entity.SchemaFingerprint("event", jsontext.Value(eventSchema))
	cur := fp[len("event@"):]
	a := New(fakeSource{pkgs: []Package{
		plugin(`{"name":"agenda","sdk":"^0.35","uses_types":[{"type":"event","fingerprint":"` + cur + `"},{"type":"job","fingerprint":"0000"}]}`),
		{Kind: "plugin", Name: "writer", SHA: "p2", Manifest: jsontext.Value(`{"name":"writer","entity_schema":"event","entity_fields":["seats","city"]}`)},
	}})
	hard := jsontext.Value(`{"properties":{"venue":{"type":"string"},"city":{"type":"string"}},"required":["venue"]}`)
	rep, err := a.Impact(context.Background(), eventType(), hard, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Plugins) != 2 {
		t.Fatalf("%+v", rep.Plugins)
	}
	if p := rep.Plugins[0]; p.Name != "agenda" || p.Via != "uses_types" || !p.MatchesCurrent || p.Declared != cur {
		t.Fatalf("%+v", p)
	}
	if p := rep.Plugins[1]; p.Name != "writer" || p.Via != "entity_schema" || len(p.Fields) != 1 || p.Fields[0] != "seats" {
		t.Fatalf("%+v", p)
	}
}

func TestImpactDependentsOnly(t *testing.T) {
	a := New(fakeSource{pkgs: []Package{
		theme(nil),
		{Kind: "plugin", Name: "writer", SHA: "p2", Manifest: jsontext.Value(`{"name":"writer","entity_schema":"event","entity_fields":["seats"]}`)},
	}})
	rep, err := a.Impact(context.Background(), eventType(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Proposed != "" || rep.Confirm != "" || rep.Breaking || len(rep.Changes) != 0 {
		t.Fatalf("%+v", rep)
	}
	if len(rep.Templates) != 2 || len(rep.Plugins) != 1 || len(rep.Plugins[0].Fields) != 1 {
		t.Fatalf("%+v", rep)
	}
}

func TestImpactCachesRefsPerPackage(t *testing.T) {
	opens := 0
	a := New(fakeSource{pkgs: []Package{theme(&opens)}})
	for range 2 {
		if _, err := a.Impact(context.Background(), eventType(), nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if opens != 1 {
		t.Fatalf("Open called %d times", opens)
	}
}

func TestImpactNilSourceUsesBuiltinTheme(t *testing.T) {
	rep, err := New(nil).Impact(context.Background(), eventType(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Fingerprint == "" || len(rep.Plugins) != 0 {
		t.Fatalf("%+v", rep)
	}
}

func TestImpactPluginMissingNewRequiredField(t *testing.T) {
	a := New(fakeSource{pkgs: []Package{
		{Kind: "plugin", Name: "writer", SHA: "p2", Manifest: jsontext.Value(`{"name":"writer","entity_schema":"event","entity_fields":["venue","seats"]}`)},
		{Kind: "plugin", Name: "full", SHA: "p3", Manifest: jsontext.Value(`{"name":"full","entity_schema":"event","entity_fields":["venue","seats","city","zip"]}`)},
	}})
	proposed := jsontext.Value(`{"properties":{"venue":{"type":"string"},"seats":{"type":"integer"},"city":{"type":"string"},"zip":{"type":"string"}},"required":["venue","zip"]}`)
	rep, err := a.Impact(context.Background(), eventType(), proposed, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Plugins) != 1 || rep.Plugins[0].Name != "writer" {
		t.Fatalf("%+v", rep.Plugins)
	}
	if f := rep.Plugins[0].Fields; len(f) != 1 || f[0] != "zip (now required)" {
		t.Fatalf("%v", f)
	}
}

func TestImpactReportsUncheckedPackages(t *testing.T) {
	bad := Package{Kind: "theme", Name: "broken", SHA: "x", Open: func(context.Context) (fs.FS, error) { return nil, fs.ErrNotExist }}
	a := New(fakeSource{pkgs: []Package{bad}})
	rep, err := a.Impact(context.Background(), eventType(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Unchecked) != 1 || rep.Unchecked[0] != "broken" {
		t.Fatalf("%v", rep.Unchecked)
	}
}
