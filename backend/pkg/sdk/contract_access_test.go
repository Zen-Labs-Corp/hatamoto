package sdk

import (
	jsonv2 "encoding/json/v2"
	"slices"
	"strings"
	"testing"
)

// TestContractAccessProvider pins the SDK 0.31 access provider surface.
func TestContractAccessProvider(t *testing.T) {
	m := Manifest{Name: "pager", Version: "0.1.0", SDK: "^0.31", AccessProvider: true,
		Limits: Limits{HookTimeoutsMS: map[string]uint64{"access.check": 1000}}}
	if err := m.Validate(); err != nil {
		t.Fatalf("access provider manifest refused: %v", err)
	}
	if ok, err := m.Compatible(); err != nil || !ok {
		t.Fatalf("^0.31 not served: %v, %v", ok, err)
	}
	b, err := jsonv2.Marshal(m)
	if err != nil || !strings.Contains(string(b), `"access_provider":true`) {
		t.Fatalf("manifest JSON = %s, %v; want access_provider", b, err)
	}
	if got := AccessCheck.Export(); got != "filter_access_check" {
		t.Errorf("AccessCheck export = %q", got)
	}
	if !slices.Contains(FilterNames, "access.check") {
		t.Errorf("FilterNames = %v, missing access.check", FilterNames)
	}
	if Version != "0.31.0" {
		t.Errorf("Version = %q, want 0.31.0", Version)
	}
	if !slices.Contains(CompatibleWith, "0.30.0") {
		t.Errorf("CompatibleWith = %v, missing 0.30.0", CompatibleWith)
	}
	v := AccessCheckValue{Required: AccessRequirement{Level: AccessTiers, Tiers: []string{"pro", "founding"}}}
	b, err = jsonv2.Marshal(v)
	if err != nil || !strings.Contains(string(b), `"required":{"level":"tiers","tiers":["pro","founding"]}`) {
		t.Errorf("access.check value JSON = %s, %v", b, err)
	}
}
