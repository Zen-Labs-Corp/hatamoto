package sdk

import "testing"

func TestManifestDataSealNeedsNothingElse(t *testing.T) {
	m := contractManifest()
	m.SDK = "^0.30"
	m.Permissions = []Permission{PermDataSeal}
	if err := m.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestManifestUnknownSealNameRefused(t *testing.T) {
	m := contractManifest()
	m.SDK = "^0.30"
	m.Permissions = []Permission{"data.sealx"}
	if err := m.Validate(); err == nil {
		t.Fatal("unknown permission accepted")
	}
}
