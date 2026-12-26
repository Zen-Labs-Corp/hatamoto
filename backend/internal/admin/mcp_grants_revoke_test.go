package admin

import (
	"context"
	"net/url"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// grntRevoker records whose MCP connections were revoked.
type grntRevoker struct {
	mu    sync.Mutex
	calls []uuid.UUID
}

func (f *grntRevoker) RevokeGrantsForUser(_ context.Context, id uuid.UUID) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	return 1, nil
}

func (f *grntRevoker) got() []uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func TestLogoutAllRevokesGrants(t *testing.T) {
	t.Parallel()

	f := &grntRevoker{}
	g := newRig(t, func(d *Deps) { d.Grants = f })
	if rec := g.do("POST", "/admin/logout", "owner-token", url.Values{"all": {"1"}}, nil); rec.Code != 303 {
		t.Fatalf("logout all: %d", rec.Code)
	}
	if got := f.got(); !slices.Equal(got, []uuid.UUID{g.owner.ID}) {
		t.Fatalf("revoked %v, want the owner once", got)
	}
}

func TestLogoutPlainKeepsGrants(t *testing.T) {
	t.Parallel()

	f := &grntRevoker{}
	g := newRig(t, func(d *Deps) { d.Grants = f })
	if rec := g.do("POST", "/admin/logout", "owner-token", url.Values{}, nil); rec.Code != 303 {
		t.Fatalf("logout: %d", rec.Code)
	}
	if got := f.got(); len(got) != 0 {
		t.Fatalf("plain logout revoked %v", got)
	}
}

func TestLogoutAllWithoutGrantsWired(t *testing.T) {
	t.Parallel()

	g := newRig(t)
	if rec := g.do("POST", "/admin/logout", "owner-token", url.Values{"all": {"1"}}, nil); rec.Code != 303 {
		t.Fatalf("logout all without grants: %d", rec.Code)
	}
}

func TestRecoveryCodesRegenerateRevokesGrants(t *testing.T) {
	t.Parallel()

	f := &grntRevoker{}
	g := newTwoFactorSecRig(t)
	g.a.deps.Grants = f
	g.tf.totpOn, g.tf.left = true, 3
	g.grant()
	if rec := g.do("POST", "/admin/profile/security/codes", "owner-token", url.Values{}, nil); rec.Code != 303 {
		t.Fatalf("regenerate: %d", rec.Code)
	}
	if got := f.got(); !slices.Equal(got, []uuid.UUID{g.owner.ID}) {
		t.Fatalf("revoked %v, want the owner once", got)
	}
}

func TestDeleteUserRevokesGrants(t *testing.T) {
	t.Parallel()

	f := &grntRevoker{}
	g := newOwnerRig(t, true)
	g.a.deps.Grants = f
	if rec := g.do("POST", "/admin/settings/users/"+g.editor.ID.String()+"/delete", "owner-token", url.Values{}, nil); rec.Code != 303 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if got := f.got(); !slices.Equal(got, []uuid.UUID{g.editor.ID}) {
		t.Fatalf("revoked %v, want the editor once", got)
	}
}
