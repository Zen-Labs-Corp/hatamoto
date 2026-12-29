package refindex

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestWalk(t *testing.T) {
	tests := []struct {
		name          string
		schema, value string
		want          []Ref
	}{
		{"top-level string", `{"properties":{"author":{"type":"string","x-entity-schema":"person"}}}`,
			`{"author":"a1"}`, []Ref{{"author", "a1"}}},
		{"array ref on the property", `{"properties":{"related":{"type":"array","x-entity-schema":"page","items":{"type":"string"}}}}`,
			`{"related":["a","b"]}`, []Ref{{"related", "a"}, {"related", "b"}}},
		{"ref on items only", `{"properties":{"related":{"type":"array","items":{"type":"string","x-entity-schema":"page"}}}}`,
			`{"related":["a","b"]}`, []Ref{{"related", "a"}, {"related", "b"}}},
		{"nested object", `{"properties":{"footer":{"type":"object","properties":{"fact":{"x-entity-schema":"fact"}}}}}`,
			`{"footer":{"fact":"f1"}}`, []Ref{{"footer.fact", "f1"}}},
		{"repeater paths", `{"properties":{"ctas":{"type":"array","items":{"type":"object","properties":{"page":{"x-entity-schema":"page"},"label":{"type":"string"}}}}}}`,
			`{"ctas":[{"page":"p0","label":"x"},{"label":"y"},{"page":"p2"}]}`, []Ref{{"ctas[0].page", "p0"}, {"ctas[2].page", "p2"}}},
		{"sorted property order", `{"properties":{"b":{"x-entity-schema":"x"},"a":{"x-entity-schema":"x"}}}`,
			`{"b":"2","a":"1"}`, []Ref{{"a", "1"}, {"b", "2"}}},
		{"duplicates and blanks dropped per path", `{"properties":{"r":{"x-entity-schema":"x"},"s":{"x-entity-schema":"x"}}}`,
			`{"r":["a"," a ","","a","b"],"s":["a"]}`, []Ref{{"r", "a"}, {"r", "b"}, {"s", "a"}}},
		{"numbers null and objects skipped", `{"properties":{"n":{"x-entity-schema":"x"},"z":{"x-entity-schema":"x"},"o":{"x-entity-schema":"x"},"m":{"x-entity-schema":"x"}}}`,
			`{"n":5,"z":null,"o":{"id":"a"},"m":[1,"ok",null]}`, []Ref{{"m", "ok"}}},
		{"not a ref field", `{"properties":{"title":{"type":"string"}}}`, `{"title":"a"}`, nil},
		{"invalid schema", `{`, `{"a":"b"}`, nil},
		{"invalid value", `{"properties":{"a":{"x-entity-schema":"x"}}}`, `[`, nil},
		{"empty inputs", ``, ``, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Walk(jsontext.Value(tt.schema), jsontext.Value(tt.value))
			if !slices.Equal(got, tt.want) {
				t.Fatalf("Walk = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWalk_Cap(t *testing.T) {
	ids := make([]string, MaxRefsPerUser+50)
	for i := range ids {
		ids[i] = fmt.Sprintf(`"id%d"`, i)
	}
	got := Walk(jsontext.Value(`{"properties":{"r":{"x-entity-schema":"x"}}}`),
		jsontext.Value(`{"r":[`+strings.Join(ids, ",")+`]}`))
	if len(got) != MaxRefsPerUser {
		t.Fatalf("len = %d, want %d", len(got), MaxRefsPerUser)
	}
}
