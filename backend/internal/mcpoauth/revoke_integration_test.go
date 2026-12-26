//go:build integration

package mcpoauth

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func revGrantRevoked(t *testing.T, r *rig, grantID uuid.UUID) bool {
	t.Helper()
	return r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND revoked_at IS NOT NULL`, grantID) == 1
}

func TestRevokeOwnOnlyOwnGrant(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	a, b, c := r.newUser(t, "editor"), r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, a, c)
	if err := r.store.RevokeOwn(ctx, b, pair.GrantID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other person: err = %v, want ErrNotFound", err)
	}
	if revGrantRevoked(t, r, pair.GrantID) {
		t.Fatal("another person's revoke took effect")
	}
	if list, err := r.store.ListForUser(ctx, b); err != nil || len(list) != 0 {
		t.Errorf("ListForUser(b) = %v, %v", list, err)
	}
	if err := r.store.RevokeOwn(ctx, a, pair.GrantID); err != nil {
		t.Fatal(err)
	}
	if !revGrantRevoked(t, r, pair.GrantID) {
		t.Error("own revoke did not revoke")
	}
	if err := r.store.RevokeOwn(ctx, a, pair.GrantID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second revoke: err = %v, want ErrNotFound", err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND revoked_by = $2`, pair.GrantID, a); n != 1 {
		t.Error("revoked_by not recorded")
	}
}

func TestRevokeByEitherToken(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	for _, kind := range []string{"access", "refresh"} {
		t.Run(kind, func(t *testing.T) {
			pair := tokMint(t, r, u, c)
			token := pair.Access
			if kind == "refresh" {
				token = pair.Refresh
			}
			rg, revoked, err := r.store.RevokeByToken(ctx, token, uuid.Nil)
			if err != nil || !revoked || rg.GrantID != pair.GrantID {
				t.Fatalf("RevokeByToken = %+v, %v, %v", rg, revoked, err)
			}
			if rg.UserID != u || rg.ClientID != c.ID || rg.PersonName != "Sam Person" || rg.ClientName != "Example MCP client" {
				t.Errorf("RevokedGrant = %+v", rg)
			}
			if !revGrantRevoked(t, r, pair.GrantID) {
				t.Error("grant not revoked")
			}
			if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens t JOIN hatamoto_mcp_oauth_grants g ON g.id = t.grant_id
				WHERE g.id = $1 AND g.revoked_at IS NOT NULL AND t.token_hash IN ($2, $3)`,
				pair.GrantID, hashSecret(pair.Access), hashSecret(pair.Refresh)); n != 2 {
				t.Errorf("tokens on the revoked grant = %d, want 2", n)
			}
			for _, again := range []string{token, pair.Access, pair.Refresh} {
				if _, revoked, err := r.store.RevokeByToken(ctx, again, uuid.Nil); err != nil || revoked {
					t.Errorf("repeat = %v, %v, want no second revoke", revoked, err)
				}
			}
		})
	}
	for _, token := range []string{AccessPrefix + "unknown", RefreshPrefix + "unknown", "nxk_x", ""} {
		if rg, revoked, err := r.store.RevokeByToken(ctx, token, uuid.Nil); err != nil || revoked || rg != (RevokedGrant{}) {
			t.Errorf("token %q = %+v, %v, %v", token, rg, revoked, err)
		}
	}
}

func TestRevokeAnyAndForUser(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, admin := r.newUser(t, "editor"), r.newUser(t, "owner")
	c1, c2 := r.newClient(t), r.newClient(t)
	p1, p2 := tokMint(t, r, u, c1), tokMint(t, r, u, c2)
	if err := r.store.RevokeAny(ctx, p1.GrantID, admin); err != nil {
		t.Fatal(err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND revoked_by = $2`, p1.GrantID, admin); n != 1 {
		t.Error("revoked_by not set")
	}
	if err := r.store.RevokeAny(ctx, uuid.New(), admin); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown grant: err = %v", err)
	}
	if revGrantRevoked(t, r, p2.GrantID) {
		t.Fatal("RevokeAny touched another grant")
	}
	p1 = tokMint(t, r, u, c1)
	n, err := r.store.RevokeGrantsForUser(ctx, u)
	if err != nil || n != 2 {
		t.Fatalf("RevokeGrantsForUser = %d, %v, want 2", n, err)
	}
	if !revGrantRevoked(t, r, p1.GrantID) || !revGrantRevoked(t, r, p2.GrantID) {
		t.Error("grants still live")
	}
	if n, err := r.store.RevokeGrantsForUser(ctx, u); err != nil || n != 0 {
		t.Errorf("repeat = %d, %v", n, err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE user_id = $1`, u); n != 3 {
		t.Errorf("grant rows = %d, revoke must not delete", n)
	}
}

func TestListAllAndForUser(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	a, b := r.newUser(t, "editor"), r.newUser(t, "author")
	c1, c2, c3, c4 := r.newClient(t), r.newClient(t), r.newClient(t), r.newClient(t)
	older, newer := tokMint(t, r, a, c1), tokMint(t, r, b, c2)
	revoked, ended := tokMint(t, r, a, c3), tokMint(t, r, a, c4)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_grants SET created_at = now() - interval '2 hours' WHERE id = $1`, older.GrantID)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_grants SET revoked_at = now() WHERE id = $1`, revoked.GrantID)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET expires_at = now() - interval '1 second' WHERE grant_id = $1 AND kind = 'refresh'`, ended.GrantID)

	all, err := r.store.ListAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].ID != newer.GrantID || all[1].ID != older.GrantID {
		t.Fatalf("ListAll = %+v, want newer then older", all)
	}
	if all[0].PersonName != "Sam Person" || all[0].ClientName != c2.Name || all[0].UserID != b || all[0].LastUsedAt != nil {
		t.Errorf("view = %+v", all[0])
	}
	if err := r.store.TouchGrant(ctx, older.GrantID); err != nil {
		t.Fatal(err)
	}
	mine, err := r.store.ListForUser(ctx, a)
	if err != nil || len(mine) != 1 || mine[0].ID != older.GrantID || mine[0].LastUsedAt == nil {
		t.Errorf("ListForUser(a) = %+v, %v", mine, err)
	}
	all, _ = r.store.ListAll(ctx)
	if len(all) != 2 || all[0].ID != older.GrantID {
		t.Errorf("order after use: %+v", all)
	}
}

func TestRevokeForUserDropsUnusedCodes(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, other, c := r.newUser(t, "editor"), r.newUser(t, "editor"), r.newClient(t)
	code, verifier := codeFlow(t, r, u, c, codeReadScopes())
	otherCode, otherVerifier := codeFlow(t, r, other, c, codeReadScopes())
	if n, err := r.store.RevokeGrantsForUser(ctx, u); err != nil || n != 0 {
		t.Fatalf("RevokeGrantsForUser = %d, %v, want 0", n, err)
	}
	if _, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("exchange after revoke: err = %v, want ErrCodeInvalid", err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE user_id = $1`, u); n != 0 {
		t.Errorf("grant rows of the person = %d, want 0", n)
	}
	if _, err := r.store.ExchangeCode(ctx, codeExchange(c, otherCode, otherVerifier), nil); err != nil {
		t.Errorf("another person's code: %v", err)
	}
}

func TestRevokeByTokenClientFilter(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	rg, revoked, err := r.store.RevokeByToken(ctx, pair.Refresh, uuid.New())
	if err != nil || revoked || rg != (RevokedGrant{}) {
		t.Fatalf("other client = %+v, %v, %v", rg, revoked, err)
	}
	if revGrantRevoked(t, r, pair.GrantID) {
		t.Fatal("a mismatched client revoked the grant")
	}
	if _, err := r.store.VerifyAccess(ctx, pair.Access); err != nil {
		t.Fatalf("VerifyAccess after mismatch: %v", err)
	}
	if _, revoked, err := r.store.RevokeByToken(ctx, pair.Refresh, c.ID); err != nil || !revoked {
		t.Fatalf("own client = %v, %v", revoked, err)
	}
	if !revGrantRevoked(t, r, pair.GrantID) {
		t.Error("grant not revoked")
	}
}
