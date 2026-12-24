package tags

import (
	"reflect"
	"testing"
)

func TestDiff(t *testing.T) {
	off := Settings{Vendors: map[string]VendorState{"ga4": {Enabled: false, ID: "G-AAAAAA"}}}
	on := Settings{Vendors: map[string]VendorState{"ga4": {Enabled: true, ID: "G-AAAAAA"}}}
	onOther := Settings{Vendors: map[string]VendorState{"ga4": {Enabled: true, ID: "G-BBBBBB"}}}
	offOther := Settings{Vendors: map[string]VendorState{"ga4": {Enabled: false, ID: "G-BBBBBB"}}}
	tests := []struct {
		name                     string
		before, after            Settings
		enabled, disabled, chang []string
	}{
		{"turned on", off, on, []string{"ga4"}, []string{}, []string{}},
		{"turned off", on, off, []string{}, []string{"ga4"}, []string{}},
		{"id changed while on", on, onOther, []string{}, []string{}, []string{"ga4"}},
		{"id changed while off", off, offOther, []string{}, []string{}, []string{}},
		{"nothing", on, on, []string{}, []string{}, []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e, d, c := Diff(tc.before, tc.after)
			if !reflect.DeepEqual(e, tc.enabled) || !reflect.DeepEqual(d, tc.disabled) || !reflect.DeepEqual(c, tc.chang) {
				t.Fatalf("Diff = %v %v %v, want %v %v %v", e, d, c, tc.enabled, tc.disabled, tc.chang)
			}
		})
	}
}
