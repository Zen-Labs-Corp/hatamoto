//go:build integration

package mcpoauth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func pendingInput(clientID uuid.UUID) PendingInput {
	return PendingInput{
		ClientID:      clientID,
		RedirectURI:   "https://client.example/cb",
		State:         "opaque-state",
		CodeChallenge: strings.Repeat("c", 43),
		Resource:      "https://site.example/mcp",
		Scope:         "read:entities",
	}
}

func TestPendingCreateGetConsume(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	c := r.newClient(t)
	id, err := r.store.CreatePending(ctx, pendingInput(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		p, err := r.store.GetPending(ctx, id)
		if err != nil {
			t.Fatalf("get %d: %v", i, err)
		}
		if p.ClientName != "Example MCP client" || p.State != "opaque-state" || p.RedirectURI != "https://client.example/cb" || p.Scope != "read:entities" || p.ExpiresAt.IsZero() {
			t.Errorf("pending = %+v", p)
		}
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_pending WHERE id_hash = convert_to($1, 'UTF8')
		OR state = $1 OR code_challenge = $1 OR resource = $1 OR scope = $1`, id); n != 0 {
		t.Error("plain id stored in the database")
	}
	if _, err := r.store.ConsumePending(ctx, id); err != nil {
		t.Fatalf("consume: %v", err)
	}
	if _, err := r.store.ConsumePending(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("second consume: err = %v, want ErrNotFound", err)
	}
	if _, err := r.store.GetPending(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("get after consume: err = %v, want ErrNotFound", err)
	}

	expired, _ := r.store.CreatePending(ctx, pendingInput(c.ID))
	r.exec(t, `UPDATE hatamoto_mcp_oauth_pending SET expires_at = now() - interval '1 second'`)
	if _, err := r.store.GetPending(ctx, expired); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired get: err = %v, want ErrNotFound", err)
	}
	if _, err := r.store.ConsumePending(ctx, expired); !errors.Is(err, ErrNotFound) {
		t.Errorf("expired consume: err = %v, want ErrNotFound", err)
	}

	gone, _ := r.store.CreatePending(ctx, pendingInput(c.ID))
	r.exec(t, `DELETE FROM hatamoto_mcp_oauth_clients WHERE id = $1`, c.ID)
	if _, err := r.store.ConsumePending(ctx, gone); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted client: err = %v, want ErrNotFound", err)
	}
	if _, err := r.store.CreatePending(ctx, pendingInput(c.ID)); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown client: err = %v, want ErrNotFound", err)
	}
}

func TestPendingCapEvictsOldest(t *testing.T) {
	r := newRig(t, Options{MaxPending: 2})
	ctx := context.Background()
	c := r.newClient(t)
	first, _ := r.store.CreatePending(ctx, pendingInput(c.ID))
	second, _ := r.store.CreatePending(ctx, pendingInput(c.ID))
	r.exec(t, `UPDATE hatamoto_mcp_oauth_pending SET created_at = now() - interval '1 minute' WHERE id_hash = $1`, hashSecret(first))
	third, err := r.store.CreatePending(ctx, pendingInput(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.GetPending(ctx, first); !errors.Is(err, ErrNotFound) {
		t.Errorf("oldest survived: err = %v", err)
	}
	for _, id := range []string{second, third} {
		if _, err := r.store.GetPending(ctx, id); err != nil {
			t.Errorf("newer request lost: %v", err)
		}
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_pending`); n != 2 {
		t.Errorf("pending count = %d, want 2", n)
	}
}

func TestPendingRejectsOversize(t *testing.T) {
	r := newRig(t, Options{})
	c := r.newClient(t)
	in := pendingInput(c.ID)
	in.State = strings.Repeat("s", 2049)
	if _, err := r.store.CreatePending(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("oversize state: err = %v, want ErrInvalidInput", err)
	}
	in = pendingInput(c.ID)
	in.CodeChallenge = strings.Repeat("c", 42)
	if _, err := r.store.CreatePending(context.Background(), in); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("short challenge: err = %v, want ErrInvalidInput", err)
	}
}
