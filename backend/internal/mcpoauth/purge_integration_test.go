//go:build integration

package mcpoauth

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestPurgeHorizons(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u := r.newUser(t, "editor")
	cl := r.newClient(t)

	// Pending: expired goes, still valid stays.
	for _, offset := range []string{"- interval '1 second'", "+ interval '1 minute'"} {
		id, err := r.store.CreatePending(ctx, PendingInput{ClientID: cl.ID, RedirectURI: codeRedirect, State: "s",
			CodeChallenge: "0123456789012345678901234567890123456789012", Resource: codeResource})
		if err != nil {
			t.Fatal(err)
		}
		r.exec(t, `UPDATE hatamoto_mcp_oauth_pending SET expires_at = now() `+offset+` WHERE id_hash = $1`, hashSecret(id))
	}
	// Codes: 24 hours after expiry goes, 23 hours stays.
	for _, ago := range []string{"24 hours 1 minute", "23 hours"} {
		code, _ := codeFlow(t, r, u, cl, codeReadScopes())
		r.exec(t, `UPDATE hatamoto_mcp_oauth_codes SET expires_at = now() - $2::interval WHERE code_hash = $1`, hashSecret(code), ago)
	}
	// Grants: live stays; revoked and ended go. Access: one expired goes.
	live := tokMint(t, r, u, r.newClient(t))
	revoked := tokMint(t, r, u, r.newClient(t))
	ended := tokMint(t, r, u, r.newClient(t))
	r.exec(t, `UPDATE hatamoto_mcp_oauth_grants SET revoked_at = now() WHERE id = $1`, revoked.GrantID)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET expires_at = now() - interval '1 second' WHERE grant_id = $1 AND kind = 'refresh'`, ended.GrantID)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET expires_at = now() - interval '1 second' WHERE token_hash = $1`, hashSecret(live.Access))
	// Clients: never granted past a day goes, inside stays; idle past 30 days goes, inside stays.
	for _, ago := range []string{"25 hours", "23 hours"} {
		c := r.newClient(t)
		r.exec(t, `UPDATE hatamoto_mcp_oauth_clients SET created_at = now() - $2::interval WHERE id = $1`, c.ID, ago)
	}
	for _, ago := range []string{"31 days", "29 days"} {
		c := r.newClient(t)
		r.exec(t, `UPDATE hatamoto_mcp_oauth_clients SET last_granted_at = now() - interval '60 days', last_active_at = now() - $2::interval WHERE id = $1`, c.ID, ago)
	}

	st, err := r.store.Purge(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// RefreshTokens: the refresh token of the ended grant is past its expiry.
	if want := (PurgeStats{Pending: 1, Codes: 1, AccessTokens: 1, RefreshTokens: 1, Grants: 2, Clients: 2}); st != want {
		t.Errorf("stats = %+v, want %+v", st, want)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1`, live.GrantID); n != 1 {
		t.Error("live grant purged")
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_pending`); n != 1 {
		t.Errorf("pending left = %d, want 1", n)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE grant_id IN ($1, $2)`, revoked.GrantID, ended.GrantID); n != 0 {
		t.Errorf("tokens of purged grants left = %d", n)
	}
	// 1 granted live client + 2 clients of purged grants (bumped) + cl + two kept clients.
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_clients`); n != 6 {
		t.Errorf("clients left = %d, want 6", n)
	}
	st, err = r.store.Purge(ctx)
	if err != nil || st != (PurgeStats{}) {
		t.Errorf("second purge = %+v, %v, want nothing", st, err)
	}
}

func TestPurgeKeepsLiveGrantAndSpentRefresh(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	first := tokMint(t, r, u, c)
	if _, err := r.store.Rotate(ctx, tokRotate(c, first.Refresh), nil); err != nil {
		t.Fatal(err)
	}
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET expires_at = now() - interval '1 second' WHERE token_hash = $1`, hashSecret(first.Access))
	st, err := r.store.Purge(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.AccessTokens != 1 || st.Grants != 0 {
		t.Errorf("stats = %+v", st)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE grant_id = $1 AND kind = 'refresh'`, first.GrantID); n != 2 {
		t.Errorf("refresh rows = %d, want the spent and the live one", n)
	}
}

func TestPurgeExpiredSpentRefreshOfLiveGrant(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	first := tokMint(t, r, u, c)
	second, err := r.store.Rotate(ctx, tokRotate(c, first.Refresh), nil)
	if err != nil {
		t.Fatal(err)
	}
	third, err := r.store.Rotate(ctx, tokRotate(c, second.Refresh), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET expires_at = now() - interval '1 second' WHERE token_hash = $1`, hashSecret(first.Refresh))
	st, err := r.store.Purge(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.RefreshTokens != 1 || st.Grants != 0 {
		t.Errorf("stats = %+v, want one refresh token and no grant", st)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND revoked_at IS NULL`, first.GrantID); n != 1 {
		t.Error("grant is no longer live")
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE token_hash = $1`, hashSecret(second.Refresh)); n != 1 {
		t.Error("unexpired spent refresh row was purged")
	}
	if _, err := r.store.Rotate(ctx, tokRotate(c, third.Refresh), nil); err != nil {
		t.Errorf("live refresh no longer rotates: %v", err)
	}
}

func TestPurgeClientIdleThirtyDays(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_grants SET revoked_at = now() WHERE id = $1`, pair.GrantID)
	if st, err := r.store.Purge(ctx); err != nil || st.Grants != 1 || st.Clients != 0 {
		t.Fatalf("purge = %+v, %v", st, err)
	}
	r.exec(t, `UPDATE hatamoto_mcp_oauth_clients SET last_active_at = now() - interval '29 days' WHERE id = $1`, c.ID)
	if st, err := r.store.Purge(ctx); err != nil || st.Clients != 0 {
		t.Fatalf("at 29 days = %+v, %v", st, err)
	}
	r.exec(t, `UPDATE hatamoto_mcp_oauth_clients SET last_active_at = now() - interval '31 days' WHERE id = $1`, c.ID)
	if st, err := r.store.Purge(ctx); err != nil || st.Clients != 1 {
		t.Fatalf("at 31 days = %+v, %v", st, err)
	}
	if _, err := r.store.GetClient(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("client still there: %v", err)
	}
}

func TestPersonDeleteCascades(t *testing.T) {
	r := newRig(t, Options{})
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	codeFlow(t, r, u, c, codeReadScopes())
	r.exec(t, `DELETE FROM hatamoto_users WHERE id = $1`, u)
	if n := r.count(t, `SELECT (SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE user_id = $1)
		+ (SELECT count(*) FROM hatamoto_mcp_oauth_codes WHERE user_id = $1)
		+ (SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE grant_id = $2)`, u, pair.GrantID); n != 0 {
		t.Errorf("rows left after person delete = %d", n)
	}
	if _, err := r.store.GetClient(context.Background(), c.ID); err != nil {
		t.Errorf("client removed with the person: %v", err)
	}
}

func TestRevokedTokenFailsVerify(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	if _, revoked, err := r.store.RevokeByToken(ctx, pair.Refresh, uuid.Nil); err != nil || !revoked {
		t.Fatalf("RevokeByToken = %v, %v", revoked, err)
	}
	if _, err := r.store.VerifyAccess(ctx, pair.Access); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("VerifyAccess: err = %v, want ErrInvalidToken", err)
	}
	if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Rotate: err = %v, want ErrInvalidToken", err)
	}
}
