package changeset

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestMergeSEOTitleExact(t *testing.T) {
	cases := []struct {
		name  string
		attrs string
		seo   EntitySEO
		want  string // "" = key absent
	}{
		{"exact with title", `{}`, EntitySEO{MetaTitle: "T", MetaTitleExact: true}, "true"},
		{"exact with blank title", `{}`, EntitySEO{MetaTitle: "  ", MetaTitleExact: true}, ""},
		{"exact with existing title", `{"meta_title":"Old"}`, EntitySEO{MetaTitleExact: true}, "true"},
		{"false keeps existing flag", `{"meta_title":"Old","meta_title_exact":true}`, EntitySEO{MetaTitle: "T"}, "true"},
	}
	for _, c := range cases {
		out, err := MergeSEO(jsontext.Value(c.attrs), &c.seo)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var m map[string]any
		if err := jsonx.Unmarshal(out, &m, jsonx.StoredLoose); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := ""
		if v, ok := m["meta_title_exact"]; ok {
			got = fmt.Sprint(v)
		}
		if got != c.want {
			t.Errorf("%s: meta_title_exact = %q, want %q (%s)", c.name, got, c.want, out)
		}
	}
}
