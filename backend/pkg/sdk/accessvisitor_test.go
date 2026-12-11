package sdk

import "testing"

func TestManifestAccessVisitor(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sdk      string
		provider bool
		shares   bool
		perms    []Permission
		ok       bool
	}{
		{"read caret 0.31", "^0.31", false, false, []Permission{PermAccessRead}, false},
		{"identity wide range", ">=0.5 <1", false, false, []Permission{PermAccessIdentity}, false},
		{"read caret 0.32", "^0.32", false, false, []Permission{PermAccessRead, PermAccessIdentity}, true},
		{"shares without provider", "^0.32", false, true, nil, false},
		{"shares on provider 0.31", "^0.31", true, true, nil, false},
		{"shares on provider 0.32", "^0.32", true, true, nil, true},
		{"provider 0.31 no shares", "^0.31", true, false, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Manifest{Name: "pager", Version: "0.1.0", SDK: tc.sdk, Permissions: tc.perms, AccessProvider: tc.provider, SharesIdentity: tc.shares}
			if err := m.Validate(); (err == nil) != tc.ok {
				t.Errorf("Validate() = %v, want ok=%v", err, tc.ok)
			}
		})
	}
}
