package server

import (
	"testing"

	"hatamoto.dev/core/audit"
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

func TestSEOAuditEventActorKind(t *testing.T) {
	t.Parallel()
	g := seoAuditEvent(seosvc.Actor{Via: "mcp", UserID: "u1", Email: "Ada", GrantID: "g1", Client: "Example MCP client"}, []string{"robots"})
	if g.ActorKind != audit.KindGrant || g.KeyID != "g1" {
		t.Fatalf("grant event kind=%q key=%q", g.ActorKind, g.KeyID)
	}
	if k := auditEventFor(g).ActorKind; k != "grant" {
		t.Fatalf("stored kind = %q", k)
	}
	for name, a := range map[string]seosvc.Actor{
		"key":   {Via: "mcp", KeyName: "deploy", KeyID: "k1"},
		"owner": {Via: "admin", UserID: "u1", Email: "ada@example.com"},
	} {
		ev := seoAuditEvent(a, []string{"robots"})
		if ev.ActorKind != "" || ev.KeyID != "" {
			t.Fatalf("%s event kind=%q key=%q", name, ev.ActorKind, ev.KeyID)
		}
	}
}
