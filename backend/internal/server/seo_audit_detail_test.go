package server

import (
	"testing"

	"hatamoto.dev/core/internal/seosvc"
)

func TestSEOAuditDetailGrant(t *testing.T) {
	t.Parallel()
	d := seoAuditDetail(seosvc.Actor{Via: "mcp", UserID: "u1", Email: "Ada", GrantID: "g1", Client: "Example MCP client"}, []string{"robots"})
	if d["grant_id"] != "g1" || d["client"] != "Example MCP client" || d["via"] != "mcp" {
		t.Fatalf("detail = %v", d)
	}
	if _, ok := d["key"]; ok {
		t.Fatalf("grant detail names a key: %v", d)
	}
}

func TestSEOAuditDetailKeyUnchanged(t *testing.T) {
	t.Parallel()
	d := seoAuditDetail(seosvc.Actor{Via: "mcp", KeyName: "deploy", KeyID: "k1"}, []string{"robots"})
	if len(d) != 3 || d["key"] != "deploy" || d["via"] != "mcp" {
		t.Fatalf("detail = %v", d)
	}
}
