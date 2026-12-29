package packages

import (
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/audit"
)

func TestActorEvent(t *testing.T) {
	creator, keyID := uuid.New(), uuid.New().String()
	cases := []struct {
		name      string
		actor     Actor
		wantKind  string
		wantActor string
		wantKey   string
		wantVia   any
		wantBy    any
		wantIP    string
	}{
		{"api key", Actor{ID: creator, Email: "api-key:ci", Kind: audit.KindAPIKey, KeyID: keyID, Via: "api", IP: "192.0.2.1"},
			audit.KindAPIKey, "api-key:ci", keyID, "api", nil, "192.0.2.1"},
		{"cli", Actor{Email: "cli"}, audit.KindCLI, "cli", "", nil, nil, ""},
		{"admin user", Actor{ID: creator, Email: "owner@example.test", Name: "Pat Owner"},
			audit.KindUser, "owner@example.test", "", nil, "Pat Owner", ""},
		{"zero actor", Actor{Email: "unknown"}, audit.KindSystem, "unknown", "", nil, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev := c.actor.event("package.activate", "theme:kumo", nil)
			if ev.ActorKind != c.wantKind || ev.Actor != c.wantActor || ev.KeyID != c.wantKey || ev.IP != c.wantIP {
				t.Fatalf("event = kind %q actor %q key %q ip %q", ev.ActorKind, ev.Actor, ev.KeyID, ev.IP)
			}
			if ev.Detail["via"] != c.wantVia || ev.Detail["by"] != c.wantBy {
				t.Fatalf("detail = %v, want via %v by %v", ev.Detail, c.wantVia, c.wantBy)
			}
		})
	}
}
