package entity

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// refPathVenueID is the id of the referenced venue in these tests.
const refPathVenueID = "11111111-1111-4111-8111-111111111111"

// refPathEntity builds an event whose location property reads path from the referenced venue.
func refPathEntity(from string, venueRef string) *Entity {
	schema := `{"type":"object","x-schema-org-type":"Event","properties":{"location":{"type":"string","x-entity-schema":"venue","x-schema-org-property":"location","x-schema-org-from":"` + from + `"}}}`
	return &Entity{
		ID:         uuid.New(),
		Attributes: jsontext.Value(`{"location":` + venueRef + `}`),
		Schema:     &EntitySchema{Schema: jsontext.Value(schema)},
	}
}

// refPathVenue builds a venue entity with the given attributes.
func refPathVenue(attrs string) *Entity {
	schema := `{"type":"object","properties":{` +
		`"phone":{"type":"string"},` +
		`"owner":{"type":"string","x-entity-schema":"person"},` +
		`"address":{"type":"object","x-schema-org-type":"PostalAddress","properties":{"city":{"type":"string","x-schema-org-property":"addressLocality"}}}}}`
	return &Entity{Attributes: jsontext.Value(attrs), Schema: &EntitySchema{Slug: "venue", Schema: jsontext.Value(schema)}}
}

// TestRefPathObject checks an object path becomes a typed node.
func TestRefPathObject(t *testing.T) {
	t.Parallel()
	ent := refPathEntity("address", `"`+refPathVenueID+`"`)
	doc := map[string]any{}
	ApplyReferencePaths(doc, ent, map[string]*Entity{refPathVenueID: refPathVenue(`{"address":{"city":"Oslo"}}`)})
	loc, ok := doc["location"].(map[string]any)
	if !ok || loc["@type"] != "PostalAddress" || loc["addressLocality"] != "Oslo" {
		t.Fatalf("location = %#v", doc["location"])
	}
}

// TestRefPathScalar checks a scalar path is copied.
func TestRefPathScalar(t *testing.T) {
	t.Parallel()
	ent := refPathEntity("phone", `"`+refPathVenueID+`"`)
	doc := map[string]any{}
	ApplyReferencePaths(doc, ent, map[string]*Entity{refPathVenueID: refPathVenue(`{"phone":"123"}`)})
	if doc["location"] != "123" {
		t.Fatalf("location = %#v", doc["location"])
	}
}

// TestRefPathTwoHopSkipped checks a path through another reference prints nothing.
func TestRefPathTwoHopSkipped(t *testing.T) {
	t.Parallel()
	ent := refPathEntity("owner", `"`+refPathVenueID+`"`)
	doc := map[string]any{}
	ApplyReferencePaths(doc, ent, map[string]*Entity{refPathVenueID: refPathVenue(`{"owner":"` + refPathVenueID + `"}`)})
	if _, ok := doc["location"]; ok {
		t.Fatalf("two-hop value printed: %#v", doc)
	}
}

// TestRefPathNoTargetNoRawID checks a missing target prints nothing, not the raw id.
func TestRefPathNoTargetNoRawID(t *testing.T) {
	t.Parallel()
	ent := refPathEntity("address", `"`+refPathVenueID+`"`)
	if ids := RefPathIDs(ent); len(ids) != 1 || ids[0] != refPathVenueID {
		t.Fatalf("ids = %v", ids)
	}
	doc := map[string]any{}
	ApplyReferencePaths(doc, ent, nil)
	mapPropertiesToJSONLD(doc, map[string]any{"location": refPathVenueID}, refPathSchema(ent), "Event", nil)
	if len(doc) != 0 {
		t.Fatalf("doc = %#v", doc)
	}
	if ids := RefPathIDs(refPathEntity("address", `["x"]`)); len(ids) != 0 {
		t.Fatalf("array value ids = %v", ids)
	}
}

// TestRefPathAnnotationFindings checks the annotation checker rules for x-schema-org-from.
func TestRefPathAnnotationFindings(t *testing.T) {
	t.Parallel()
	mk := func(prop string) jsontext.Value {
		return jsontext.Value(`{"type":"object","x-schema-org-type":"Event","properties":{"location":` + prop + `}}`)
	}
	cases := []struct{ name, prop, want string }{
		{"ok", `{"type":"string","x-entity-schema":"venue","x-schema-org-property":"location","x-schema-org-from":"address"}`, ""},
		{"no schema", `{"type":"string","x-schema-org-property":"location","x-schema-org-from":"address"}`, "no x-entity-schema"},
		{"no property", `{"type":"string","x-entity-schema":"venue","x-schema-org-from":"address"}`, "no x-schema-org-property"},
		{"array", `{"type":"array","x-entity-schema":"venue","x-schema-org-property":"location","x-schema-org-from":"address"}`, "array property"},
		{"bad path", `{"type":"string","x-entity-schema":"venue","x-schema-org-property":"location","x-schema-org-from":"a..b"}`, "not a valid field path"},
	}
	for _, c := range cases {
		f := CheckSchemaAnnotations(mk(c.prop))
		got := strings.Join(f.Errors, "|")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: errors = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestRefPathGatedOrWrongTypeTarget checks a paid, members or other-type target gives no value.
func TestRefPathGatedOrWrongTypeTarget(t *testing.T) {
	t.Parallel()
	other := refPathVenue(`{"phone":"123"}`)
	other.Schema.Slug = "person"
	cases := map[string]*Entity{
		"paid":    refPathVenue(`{"phone":"123","access":"paid"}`),
		"members": refPathVenue(`{"phone":"123","access":{"level":"members"}}`),
		"type":    other,
		"public":  nil,
	}
	for name, target := range cases {
		ent := refPathEntity("phone", `"`+refPathVenueID+`"`)
		doc := map[string]any{}
		if target == nil {
			target = refPathVenue(`{"phone":"123"}`)
		}
		ApplyReferencePaths(doc, ent, map[string]*Entity{refPathVenueID: target})
		if name == "public" {
			if doc["location"] != "123" {
				t.Errorf("public target: doc = %#v", doc)
			}
			continue
		}
		if len(doc) != 0 {
			t.Errorf("%s target leaked: %#v", name, doc)
		}
	}
}
