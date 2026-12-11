package sdk

import (
	jsonv2 "encoding/json/v2"
	"testing"
)

// TestContractRedirectHosts pins the redirect_hosts surface (SDK 0.32).
func TestContractRedirectHosts(t *testing.T) {
	if MaxRedirectHosts != 4 {
		t.Errorf("MaxRedirectHosts = %d, want 4", MaxRedirectHosts)
	}
	var m Manifest
	if err := jsonv2.Unmarshal([]byte(`{"redirect_hosts":["a.example.com"]}`), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.RedirectHosts) != 1 || m.RedirectHosts[0] != "a.example.com" {
		t.Errorf("RedirectHosts = %v", m.RedirectHosts)
	}
}
