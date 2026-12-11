package standing

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/jsonx"
)

const (
	manifestNoReadStore   = `{"name":"p","runs":[{"name":"r","standing_approval":{"fields":["price"],"schemas":["product"]}}]}`
	manifestWithReadStore = `{"name":"p","runs":[{"name":"r","standing_approval":{"fields":["price"],"schemas":["product"],"read_store":true}}]}`
)

func TestReadStorePolicyJSON(t *testing.T) {
	b, err := jsonx.Marshal(Policy{Fields: []string{"price"}, Schemas: []string{"product"}, MaxPerHour: 10})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"fields":["price"],"schemas":["product"],"max_per_hour":10}`
	if string(b) != want {
		t.Fatalf("Policy JSON = %s, want %s", b, want)
	}
	var p Policy
	if err := jsonx.Unmarshal([]byte(want), &p, jsonx.StoredLoose); err != nil || p.ReadStore {
		t.Fatalf("old JSON: ReadStore = %v, %v", p.ReadStore, err)
	}
	b, err = jsonx.Marshal(Policy{ReadStore: true})
	if err != nil || !strings.Contains(string(b), `"read_store":true`) {
		t.Fatalf("Policy JSON = %s, %v", b, err)
	}
}

func TestReadStoreChangesManifestHashAndVoidsApproval(t *testing.T) {
	without, err := ManifestHash([]byte(manifestNoReadStore))
	if err != nil {
		t.Fatal(err)
	}
	with, err := ManifestHash([]byte(manifestWithReadStore))
	if err != nil {
		t.Fatal(err)
	}
	if without == with {
		t.Fatal("adding read_store did not change the manifest hash")
	}
	a := Approval{
		Policy: Policy{Schemas: []string{"product"}},
		FP:     Fingerprint{Version: "1.0.0", ManifestHash: without, SchemaHashes: map[string]string{"product": "h"}},
	}
	cur := Fingerprint{Version: "1.0.0", ManifestHash: with, SchemaHashes: map[string]string{"product": "h"}}
	if a.Matches(cur) {
		t.Fatal("approval still matches after read_store was added")
	}
}
