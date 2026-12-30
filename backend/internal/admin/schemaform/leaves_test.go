package schemaform

import (
	"encoding/json/jsontext"
	"reflect"
	"testing"
)

// TestScalarLeaves checks nesting, skipped kinds, order and labels.
func TestScalarLeaves(t *testing.T) {
	t.Parallel()

	const schema = `{"type":"object","properties":{
	 "name":{"type":"string","title":"Display name"},
	 "tags":{"type":"array","items":{"type":"string"}},
	 "bio":{"type":"string","x-hm-field":"richtext"},
	 "owner":{"type":"string","x-entity-schema":"person"},
	 "secret":{"type":"string","writeOnly":true},
	 "bad key":{"type":"string"},
	 "seats":{"type":"integer"},
	 "open":{"type":"boolean"},
	 "hours":{"type":"object","title":"Hours","properties":{
	   "friday":{"type":"string","title":"Friday"},
	   "photo":{"type":"string","x-hm-field":"image"}}},
	 "a":{"type":"object","properties":{"b":{"type":"object","properties":{"c":{"type":"object","properties":{
	   "d":{"type":"string"},"e":{"type":"object","properties":{"f":{"type":"string"}}}}}}}}},
	 "late":{"type":"string","x-hm-group":"More"}}}`
	got := ScalarLeaves(jsontext.Value(schema))
	want := []Leaf{
		{"name", "Display name", "string"},
		{"seats", "Seats", "integer"},
		{"open", "Open", "boolean"},
		{"hours.friday", "Hours › Friday", "string"},
		{"a.b.c.d", "A › B › C › D", "string"},
		{"late", "Late", "string"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ScalarLeaves = %+v\nwant %+v", got, want)
	}
}

// TestScalarLeavesBadSchema checks an unparsable schema yields nil.
func TestScalarLeavesBadSchema(t *testing.T) {
	t.Parallel()
	if got := ScalarLeaves(jsontext.Value(`[1]`)); got != nil {
		t.Fatalf("got %+v, want nil", got)
	}
}
