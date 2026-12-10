package entity

import (
	"slices"
	"testing"
)

func TestAttrContains(t *testing.T) {
	for _, tc := range []struct {
		v    string
		want []string
	}{
		{"a", []string{`{"k":"a"}`, `{"k":["a"]}`}},
		{"3", []string{`{"k":"3"}`, `{"k":3}`, `{"k":["3"]}`, `{"k":[3]}`}},
		{"true", []string{`{"k":"true"}`, `{"k":true}`, `{"k":["true"]}`, `{"k":[true]}`}},
		{"03", []string{`{"k":"03"}`, `{"k":["03"]}`}},
		{"NaN", []string{`{"k":"NaN"}`, `{"k":["NaN"]}`}},
	} {
		if got := attrContains("k", tc.v); !slices.Equal(got, tc.want) {
			t.Errorf("attrContains(%q) = %v, want %v", tc.v, got, tc.want)
		}
	}
}
