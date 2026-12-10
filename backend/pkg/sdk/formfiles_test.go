package sdk

import "testing"

func TestManifestFormFilesLink(t *testing.T) {
	for _, tc := range []struct {
		name  string
		sdk   string
		perms []Permission
		ok    bool
	}{
		{"without forms.read", "^0.32", []Permission{PermFormsFilesLink}, false},
		{"caret 0.31", "^0.31", []Permission{PermFormsRead, PermFormsFilesLink}, false},
		{"wide range", ">=0.5 <1", []Permission{PermFormsRead, PermFormsFilesLink}, false},
		{"caret 0.32", "^0.32", []Permission{PermFormsRead, PermFormsFilesLink}, true},
		{"permission absent", "^0.6", []Permission{PermFormsRead}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Manifest{Name: "pager", Version: "0.1.0", SDK: tc.sdk, Permissions: tc.perms}
			if err := m.Validate(); (err == nil) != tc.ok {
				t.Errorf("Validate() = %v, want ok=%v", err, tc.ok)
			}
		})
	}
}
