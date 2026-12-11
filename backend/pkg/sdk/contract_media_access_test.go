package sdk

import (
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"
)

// TestContractAccessCheckMedia pins the SDK 0.32 media reference in access.check.
func TestContractAccessCheckMedia(t *testing.T) {
	id := "0b8f6f1e-6c1a-4a53-9a3e-0d9c1d7f2a11"
	b, err := jsonv2.Marshal(AccessCheckValue{Media: &MediaRef{ID: id}, Required: AccessRequirement{Level: AccessMembers}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"media":{"id":"`+id+`"}`) {
		t.Errorf("value JSON = %s, want media id", b)
	}
	if strings.Contains(string(b), `"media":{"id":"`+id+`","level"`) {
		t.Errorf("media carries a level: %s", b)
	}
	b, err = jsonv2.Marshal(AccessCheckValue{Entity: EntityRef{ID: "e1"}, Required: AccessRequirement{Level: AccessMembers}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"media"`) {
		t.Errorf("entry value has a media key: %s", b)
	}
	if Version != "0.33.0" {
		t.Errorf("Version = %q, want 0.33.0", Version)
	}
}
