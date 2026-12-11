package packages

import (
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

func TestKitAgeConfirmRequires(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		extra string
		want  string // substring of the error; empty means ok
	}{
		"true with requires":    {`,"requires":["site.age-confirm"],"switches":{"age_confirm":true}`, ""},
		"true without requires": {`,"switches":{"age_confirm":true}`, "site.age-confirm"},
		"false without":         {`,"switches":{"age_confirm":false}`, ""},
		"not a boolean":         {`,"requires":["site.age-confirm"],"switches":{"age_confirm":"yes"}`, "age_confirm"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := parseKit([]byte(kitWith(c.extra)))
			if c.want == "" {
				if err != nil {
					t.Fatalf("err = %v, want ok", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want one naming %q", err, c.want)
			}
		})
	}
}

// TestKitAgeConfirmOldStructRefuses: a Kit whose Switches lack AgeConfirm, which
// is what an older core decodes into, refuses the new key instead of dropping it.
func TestKitAgeConfirmOldStructRefuses(t *testing.T) {
	t.Parallel()
	swType := reflect.TypeFor[KitSwitches]()
	var sw []reflect.StructField
	for i := range swType.NumField() {
		if f := swType.Field(i); f.Name != "AgeConfirm" {
			sw = append(sw, f)
		}
	}
	kt := reflect.TypeFor[Kit]()
	var fs []reflect.StructField
	for i := range kt.NumField() {
		f := kt.Field(i)
		if f.Name == "Switches" {
			f.Type = reflect.StructOf(sw)
		}
		fs = append(fs, f)
	}
	doc := []byte(kitWith(`,"requires":["site.age-confirm"],"switches":{"age_confirm":true}`))
	old := reflect.New(reflect.StructOf(fs)).Interface()
	err := jsonx.Unmarshal(doc, old, jsonx.StrictNoUnknown)
	if err == nil || !strings.Contains(err.Error(), "age_confirm") {
		t.Fatalf("old struct err = %v, want one naming age_confirm", err)
	}
	if _, err := parseKit(doc); err != nil {
		t.Fatalf("current parse: %v", err)
	}
}
