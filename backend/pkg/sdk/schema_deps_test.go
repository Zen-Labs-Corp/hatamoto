package sdk

import (
	"fmt"
	"strings"
	"testing"
)

func TestUsesTypesValidate(t *testing.T) {
	use := func(sdk string, u ...TypeUse) Manifest {
		return Manifest{Name: "agenda", Version: "0.1.0", SDK: sdk, UsesTypes: u}
	}
	var many []TypeUse
	for i := 0; i <= MaxUsesTypes; i++ {
		many = append(many, TypeUse{Type: fmt.Sprintf("t%d", i), Fingerprint: "4f2a"})
	}
	ok := TypeUse{Type: "event", Fingerprint: "4f2a"}
	cases := []struct {
		name string
		m    Manifest
		want string
	}{
		{"none on old range", use("^0.34"), ""},
		{"valid", use("^0.35", ok), ""},
		{"old range", use("^0.34", ok), `declare "sdk": "^0.35"`},
		{"bad type", use("^0.35", TypeUse{Type: "Event", Fingerprint: "4f2a"}), "content type slug"},
		{"bad fingerprint", use("^0.35", TypeUse{Type: "event", Fingerprint: "4F2A"}), "four hex digits"},
		{"short fingerprint", use("^0.35", TypeUse{Type: "event", Fingerprint: "4f2"}), "four hex digits"},
		{"duplicate", use("^0.35", ok, ok), "twice"},
		{"too many", use("^0.35", many...), "at most"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.m.Validate()
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
