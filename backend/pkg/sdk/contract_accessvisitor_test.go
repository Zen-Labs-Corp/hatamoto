package sdk

import (
	jsonv2 "encoding/json/v2"
	"slices"
	"testing"
)

// TestContractAccessVisitorNames pins the names and JSON keys of the
// access.visitor contract.
func TestContractAccessVisitorNames(t *testing.T) {
	if FnAccessVisitor != "access.visitor" || PermAccessRead != "access.read" || PermAccessIdentity != "access.identity" {
		t.Errorf("names = %q, %q, %q", FnAccessVisitor, PermAccessRead, PermAccessIdentity)
	}
	for _, p := range []Permission{PermAccessRead, PermAccessIdentity} {
		if !ValidPermission(p) || !slices.Contains(Permissions, p) {
			t.Errorf("%s is not a listed valid permission", p)
		}
	}
	if AccessVisitor.Name != "access.visitor" || AccessVisitor.Export() != "filter_access_visitor" {
		t.Errorf("filter = %q, %q", AccessVisitor.Name, AccessVisitor.Export())
	}
	if !slices.Contains(FilterNames, AccessVisitor.Name) {
		t.Error("access.visitor is not in FilterNames")
	}
	if got := jsonKeys(t, AccessVisitorResult{Level: "members", Tiers: []string{"gold"}, Subject: "x", Email: "a@example.com"}); !slices.Equal(got, []string{"email", "level", "subject", "tiers"}) {
		t.Errorf("result keys = %v", got)
	}
	b, err := jsonv2.Marshal(AccessVisitorResult{Level: "public", Tiers: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"level":"public","tiers":[]}` {
		t.Errorf("public result = %s", b)
	}
}

func TestContractAccessVisitorManifest(t *testing.T) {
	var m Manifest
	if err := jsonv2.Unmarshal([]byte(`{"shares_identity":true}`), &m); err != nil {
		t.Fatal(err)
	}
	if !m.SharesIdentity {
		t.Error("shares_identity did not decode")
	}
	p := Manifest{
		Name: "pager", Version: "0.1.0", SDK: "^0.32", AccessProvider: true,
		Limits: Limits{HookTimeoutsMS: map[string]uint64{"access.visitor": 1000}},
	}
	if err := p.Validate(); err != nil {
		t.Errorf("hook timeout for access.visitor: %v", err)
	}
}
