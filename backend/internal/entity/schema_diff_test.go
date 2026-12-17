package entity

import (
	"encoding/json/jsontext"
	"testing"
)

func TestDiffSchemas(t *testing.T) {
	was := `{"properties":{"a":{"type":"string"},"b":{"type":"string"},"c":{"type":"string"},"d":{"type":"string"},"e":{"type":"string"},"f":{"type":"string"}},"required":["e"]}`
	tests := []struct {
		name     string
		now      string
		renames  map[string]string
		field    string
		kind     ChangeKind
		breaking bool
	}{
		{"removed", `{"properties":{"b":{"type":"string"}}}`, nil, "a", ChangeRemoved, true},
		{"retyped", `{"properties":{"a":{"type":"integer"}}}`, nil, "a", ChangeRetyped, true},
		{"format", `{"properties":{"a":{"type":"string","format":"uri"}}}`, nil, "a", ChangeRetyped, true},
		{"required", `{"properties":{"a":{"type":"string"}},"required":["a"]}`, nil, "a", ChangeRequired, true},
		{"added required", `{"properties":{"z":{"type":"string"}},"required":["z"]}`, nil, "z", ChangeAddedRequired, true},
		{"added", `{"properties":{"z":{"type":"string"}}}`, nil, "z", ChangeAdded, false},
		{"optional", `{"properties":{"e":{"type":"string"}}}`, nil, "e", ChangeOptional, false},
		{"enum", `{"properties":{"a":{"type":"string","enum":["x"]}}}`, nil, "a", ChangeEnum, false},
		{"renamed", `{"properties":{"z":{"type":"string"}}}`, map[string]string{"a": "z"}, "a", ChangeRenamed, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cs, err := DiffSchemas(jsontext.Value(was), jsontext.Value(tc.now), tc.renames)
			if err != nil {
				t.Fatal(err)
			}
			var found *FieldChange
			for i := range cs {
				if cs[i].Field == tc.field && cs[i].Kind == tc.kind {
					found = &cs[i]
				}
			}
			if found == nil {
				t.Fatalf("no %s change for %s in %+v", tc.kind, tc.field, cs)
			}
			if found.Breaking != tc.breaking {
				t.Fatalf("breaking = %v", found.Breaking)
			}
		})
	}
}

func TestDiffSchemasRenameAndRetype(t *testing.T) {
	cs, err := DiffSchemas(
		jsontext.Value(`{"properties":{"a":{"type":"string"}}}`),
		jsontext.Value(`{"properties":{"z":{"type":"integer"}}}`),
		map[string]string{"a": "z"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].Kind != ChangeRenamed || cs[0].FromType != "string" || cs[0].ToType != "integer" || cs[0].To != "z" {
		t.Fatalf("%+v", cs)
	}
}

func TestDiffSchemasIgnoresBadRenames(t *testing.T) {
	was := jsontext.Value(`{"properties":{"a":{"type":"string"},"b":{"type":"string"}}}`)
	now := jsontext.Value(`{"properties":{"b":{"type":"string"},"z":{"type":"string"}}}`)
	// a->b: b already existed; a->nope: nope is not in the new schema.
	for _, r := range []map[string]string{{"a": "b"}, {"a": "nope"}, {"q": "z"}} {
		cs, err := DiffSchemas(was, now, r)
		if err != nil {
			t.Fatal(err)
		}
		if len(cs) != 2 || cs[0].Kind != ChangeRemoved || cs[1].Kind != ChangeAdded {
			t.Fatalf("%v: %+v", r, cs)
		}
	}
}

func TestBreakingChanges(t *testing.T) {
	if BreakingChanges([]FieldChange{{Kind: ChangeAdded}}) {
		t.Fatal("added is not breaking")
	}
	if !BreakingChanges([]FieldChange{{Kind: ChangeAdded}, {Kind: ChangeRemoved, Breaking: true}}) {
		t.Fatal("removed is breaking")
	}
}

func TestDiffSchemasFieldKinds(t *testing.T) {
	tags := `{"properties":{"f":{"type":"array","items":{"type":"string"}}}}`
	ref := func(to string) string {
		return `{"properties":{"f":{"type":"array","items":{"type":"string"},"x-entity-schema":"` + to + `"}}}`
	}
	tests := []struct{ name, was, now string }{
		{"tags to reference", tags, ref("event")},
		{"reference target", ref("event"), ref("person")},
		{"text to html", `{"properties":{"f":{"type":"string"}}}`, `{"properties":{"f":{"type":"string","x-hm-field":"html"}}}`},
		{"url to image", `{"properties":{"f":{"type":"string","format":"uri"}}}`, `{"properties":{"f":{"type":"string","format":"uri","x-media":true}}}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cs, err := DiffSchemas(jsontext.Value(tc.was), jsontext.Value(tc.now), nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(cs) != 1 || cs[0].Kind != ChangeRetyped || !cs[0].Breaking {
				t.Fatalf("got %+v", cs)
			}
		})
	}
}
