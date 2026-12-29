//go:build integration

package mcpoauth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestClientRegisterAndGet(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	c, err := r.store.RegisterClient(ctx, "  Example MCP client ", []string{"https://client.example/cb", "http://127.0.0.1:8123/cb"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.store.GetClient(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Example MCP client" || len(got.RedirectURIs) != 2 || got.RedirectURIs[1] != "http://127.0.0.1:8123/cb" || got.CreatedAt.IsZero() {
		t.Errorf("round trip = %+v", got)
	}
	if _, err := r.store.GetClient(ctx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
	uris := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "https://client.example/cb"
		}
		return out
	}
	for name, tc := range map[string]struct {
		name string
		uris []string
	}{
		"empty name":    {"", uris(1)},
		"blank name":    {"   ", uris(1)},
		"long name":     {strings.Repeat("é", 101), uris(1)},
		"no uris":       {"x", nil},
		"eleven uris":   {"x", uris(11)},
		"empty uri":     {"x", []string{""}},
		"oversized uri": {"x", []string{strings.Repeat("a", 2049)}},
	} {
		if _, err := r.store.RegisterClient(ctx, tc.name, tc.uris); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: err = %v, want ErrInvalidInput", name, err)
		}
	}
	if _, err := r.store.RegisterClient(ctx, strings.Repeat("é", 100), uris(10)); err != nil {
		t.Errorf("boundary values refused: %v", err)
	}
}

func TestClientCapEvictsOldestUngranted(t *testing.T) {
	r := newRig(t, Options{MaxClients: 3})
	first := r.newClient(t)
	r.newClient(t)
	r.newClient(t)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_clients SET created_at = now() - interval '1 hour' WHERE id = $1`, first.ID)
	r.newClient(t)
	if _, err := r.store.GetClient(context.Background(), first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("oldest client still present: err = %v", err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_clients`); n != 3 {
		t.Errorf("client count = %d, want 3", n)
	}
}

func TestClientCapRefusesWhenAllGranted(t *testing.T) {
	r := newRig(t, Options{MaxClients: 3})
	for i := 0; i < 3; i++ {
		r.newClient(t)
	}
	r.exec(t, `UPDATE hatamoto_mcp_oauth_clients SET last_granted_at = now()`)
	_, err := r.store.RegisterClient(context.Background(), "Example MCP client", []string{"https://client.example/cb"})
	if !errors.Is(err, ErrClientCap) {
		t.Errorf("err = %v, want ErrClientCap", err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_clients`); n != 3 {
		t.Errorf("client count = %d, want 3", n)
	}
}
