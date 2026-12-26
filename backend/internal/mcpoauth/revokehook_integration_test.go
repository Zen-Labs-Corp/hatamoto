//go:build integration

package mcpoauth

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// hookLog records what the OnRevoke hook was told.
type hookLog struct {
	mu    sync.Mutex
	calls [][]uuid.UUID
}

func (h *hookLog) record(ids []uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, slices.Clone(ids))
}

func (h *hookLog) take() [][]uuid.UUID {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.calls
	h.calls = nil
	return out
}

func (h *hookLog) wantOne(t *testing.T, what string, grant uuid.UUID) {
	t.Helper()
	calls := h.take()
	if len(calls) != 1 || len(calls[0]) != 1 || calls[0][0] != grant {
		t.Errorf("%s: hook calls = %v, want one call with %v", what, calls, grant)
	}
}

func TestRevokeHook(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	var log hookLog
	r.store.OnRevoke(log.record)
	var replaced hookLog
	r.store.OnReplace(replaced.record)
	admin := r.newUser(t, "owner")

	t.Run("RevokeByToken", func(t *testing.T) {
		u, c := r.newUser(t, "editor"), r.newClient(t)
		pair := tokMint(t, r, u, c)
		log.take()
		if _, ok, err := r.store.RevokeByToken(ctx, pair.Refresh, c.ID); err != nil || !ok {
			t.Fatalf("revoke: %v %v", ok, err)
		}
		log.wantOne(t, "RevokeByToken", pair.GrantID)
		if _, ok, _ := r.store.RevokeByToken(ctx, pair.Refresh, c.ID); ok {
			t.Fatal("second revoke reported a revoke")
		}
		if calls := log.take(); len(calls) != 0 {
			t.Errorf("no-op revoke called the hook: %v", calls)
		}
	})
	t.Run("RevokeOwn", func(t *testing.T) {
		u, c := r.newUser(t, "editor"), r.newClient(t)
		pair := tokMint(t, r, u, c)
		log.take()
		if err := r.store.RevokeOwn(ctx, u, pair.GrantID); err != nil {
			t.Fatal(err)
		}
		log.wantOne(t, "RevokeOwn", pair.GrantID)
	})
	t.Run("RevokeAny", func(t *testing.T) {
		u, c := r.newUser(t, "editor"), r.newClient(t)
		pair := tokMint(t, r, u, c)
		log.take()
		if err := r.store.RevokeAny(ctx, pair.GrantID, admin); err != nil {
			t.Fatal(err)
		}
		log.wantOne(t, "RevokeAny", pair.GrantID)
	})
	t.Run("RevokeGrantsForUser", func(t *testing.T) {
		u, c := r.newUser(t, "editor"), r.newClient(t)
		pair := tokMint(t, r, u, c)
		log.take()
		if n, err := r.store.RevokeGrantsForUser(ctx, u); err != nil || n != 1 {
			t.Fatalf("revoke: %d %v", n, err)
		}
		log.wantOne(t, "RevokeGrantsForUser", pair.GrantID)
	})
	t.Run("re-consent", func(t *testing.T) {
		u, c := r.newUser(t, "editor"), r.newClient(t)
		pair := tokMint(t, r, u, c)
		log.take()
		replaced.take()
		code, verifier := codeFlow(t, r, u, c, codeReadWriteScopes())
		if _, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil); err != nil {
			t.Fatal(err)
		}
		replaced.wantOne(t, "re-consent", pair.GrantID)
		if calls := log.take(); len(calls) != 0 {
			t.Errorf("re-consent called OnRevoke: %v", calls)
		}
	})
	t.Run("stale grant", func(t *testing.T) {
		u, c := r.newUser(t, "editor"), r.newClient(t)
		pair := tokMint(t, r, u, c)
		r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET revoked_at = now() WHERE grant_id = $1`, pair.GrantID)
		log.take()
		code, verifier := codeFlow(t, r, u, c, codeReadScopes())
		if _, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil); err != nil {
			t.Fatal(err)
		}
		log.wantOne(t, "stale grant", pair.GrantID)
		if calls := replaced.take(); len(calls) != 0 {
			t.Errorf("stale grant called OnReplace: %v", calls)
		}
	})
	t.Run("code reuse", func(t *testing.T) {
		u, c := r.newUser(t, "editor"), r.newClient(t)
		code, verifier := codeFlow(t, r, u, c, codeReadScopes())
		pair, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
		if err != nil {
			t.Fatal(err)
		}
		log.take()
		if _, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil); err == nil {
			t.Fatal("second exchange of a code succeeded")
		}
		calls := log.take()
		if len(calls) != 1 || len(calls[0]) == 0 {
			t.Fatalf("hook calls = %v", calls)
		}
		for _, id := range calls[0] {
			if id != pair.GrantID {
				t.Errorf("hook got grant %v, want %v", id, pair.GrantID)
			}
		}
	})
	t.Run("refresh reuse", func(t *testing.T) {
		u, c := r.newUser(t, "editor"), r.newClient(t)
		pair := tokMint(t, r, u, c)
		if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); err != nil {
			t.Fatal(err)
		}
		r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET spent_at = now() - interval '31 seconds' WHERE token_hash = $1`, hashSecret(pair.Refresh))
		log.take()
		if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); err == nil {
			t.Fatal("reuse succeeded")
		}
		log.wantOne(t, "refresh reuse", pair.GrantID)
	})
}
