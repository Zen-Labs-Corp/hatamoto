package mcpserver

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	hmauth "hatamoto.dev/core/internal/auth"
)

type grntCapture struct{ got []AuditEntry }

func (c *grntCapture) Record(_ context.Context, e AuditEntry) { c.got = append(c.got, e) }

func TestGrantScopesClamp(t *testing.T) {
	t.Parallel()
	granted := []string{"read:entities", "write:seo", "*", "write:settings", "read:seo", "write:terms", "write:entities"}
	editor := grantScopes(granted, "editor")
	if want := []hmauth.APIKeyScope{"read:entities", "write:entities"}; !slices.Equal(editor, want) {
		t.Fatalf("editor = %v, want %v", editor, want)
	}
	owner := grantScopes(granted, "owner")
	if want := []hmauth.APIKeyScope{"read:entities", "write:seo", "read:seo", "write:terms", "write:entities"}; !slices.Equal(owner, want) {
		t.Fatalf("owner = %v, want %v", owner, want)
	}
}

func TestGrantCtxRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	if grantFrom(ctx) != nil || grantFrom(withGrant(ctx, nil)) != nil {
		t.Fatal("no grant expected")
	}
	g := &grantCaller{ID: uuid.New(), PersonName: "Ada"}
	if got := grantFrom(withGrant(ctx, g)); got != g {
		t.Fatalf("got %v", got)
	}
}

func TestRecordGrantEntry(t *testing.T) {
	t.Parallel()
	c := &grntCapture{}
	s := &Server{d: Deps{Audit: c}}
	key := &hmauth.APIKey{ID: uuid.New(), Name: "Example MCP client"}
	g := &grantCaller{ID: uuid.New(), ClientName: "Example MCP client", PersonName: "Ada"}
	s.record(withGrant(context.Background(), g), key, "t", nil, errors.New("x"))
	s.record(context.Background(), &hmauth.APIKey{ID: key.ID, Name: "ci"}, "t", nil, nil)
	if e := c.got[0]; e.KeyID != uuid.Nil || e.GrantID != g.ID || e.KeyName != "Ada" || e.Err == nil {
		t.Fatalf("grant entry = %+v", e)
	}
	if e := c.got[1]; e.KeyID != key.ID || e.GrantID != uuid.Nil || e.KeyName != "ci" {
		t.Fatalf("key entry = %+v", e)
	}
}
