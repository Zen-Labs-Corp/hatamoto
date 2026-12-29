package mcpserver

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	hmauth "hatamoto.dev/core/internal/auth"
)

func TestKeyActor(t *testing.T) {
	t.Parallel()
	creator := uuid.New()
	key := &hmauth.APIKey{ID: uuid.New(), Name: "agent", CreatedBy: &creator, KeyHash: "hash-value", KeyPrefix: "hm_pref"}
	a := keyActor(key)
	if a.Kind != "api_key" || a.KeyID != key.ID.String() || a.Name != "api-key:agent" || a.ID != creator.String() || a.Via != "mcp" {
		t.Fatalf("actor = %+v", a)
	}
	if a.IP != "" || a.UserAgent != "" {
		t.Fatalf("MCP has no IP/UA, got %+v", a)
	}
	for _, v := range []string{a.ID, a.KeyID, a.Name, a.Via, a.Kind} {
		if strings.Contains(v, "hash-value") {
			t.Fatalf("actor leaks the key hash: %q", v)
		}
	}
	if a := keyActor(&hmauth.APIKey{ID: uuid.New(), Name: "n"}); a.ID != "" {
		t.Fatalf("creator-less key got actor id %q", a.ID)
	}
}

func TestCallerActorGrant(t *testing.T) {
	t.Parallel()
	person, grant := uuid.New(), uuid.New()
	key := &hmauth.APIKey{ID: grant, Name: "Example MCP client", CreatedBy: &person}
	g := &grantCaller{ID: grant, ClientName: "Example MCP client", PersonName: "Ada"}
	a := callerActor(key, g)
	if a.Kind != "grant" || a.KeyID != grant.String() || a.ID != person.String() || a.Name != "Ada" || a.Via != "mcp" {
		t.Fatalf("actor = %+v", a)
	}
	if a.Detail["client"] != "Example MCP client" || a.Detail["grant_id"] != grant.String() {
		t.Fatalf("detail = %v", a.Detail)
	}
}

func TestCallerActorKeyIsKeyActor(t *testing.T) {
	t.Parallel()
	creator := uuid.New()
	key := &hmauth.APIKey{ID: uuid.New(), Name: "agent", CreatedBy: &creator}
	if a, b := callerActor(key, nil), keyActor(key); a.Kind != b.Kind || a.KeyID != b.KeyID || a.Name != b.Name || a.ID != b.ID || a.Via != b.Via || a.Detail != nil {
		t.Fatalf("callerActor = %+v, keyActor = %+v", a, b)
	}
}
