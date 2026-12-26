//go:build integration

package mcpoauth

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// tokMint signs a new person in through the code flow and returns the pair.
func tokMint(t *testing.T, r *rig, u uuid.UUID, c Client) Pair {
	t.Helper()
	code, verifier := codeFlow(t, r, u, c, codeReadScopes())
	pair, err := r.store.ExchangeCode(context.Background(), codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

func tokRotate(c Client, refresh string) RotateInput {
	return RotateInput{Refresh: refresh, ClientID: c.ID, Resource: codeResource}
}

func TestTokenVerifyAccess(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	a, err := r.store.VerifyAccess(ctx, pair.Access)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.Scopes, codeReadScopes()) || a.ClientName != c.Name || a.Person.Name != "Sam Person" ||
		a.Person.Role != "editor" || a.GrantID != pair.GrantID || a.ClientID != c.ID || a.Resource != codeResource {
		t.Errorf("access = %+v", a)
	}
	for name, token := range map[string]string{"refresh": pair.Refresh, "foreign prefix": "nxk_x", "unknown": AccessPrefix + "unknown"} {
		if _, err := r.store.VerifyAccess(ctx, token); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET expires_at = now() - interval '1 second' WHERE token_hash = $1`, hashSecret(pair.Access))
	if _, err := r.store.VerifyAccess(ctx, pair.Access); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("expired: err = %v", err)
	}
	pair = tokMint(t, r, u, c)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_grants SET revoked_at = now() WHERE id = $1`, pair.GrantID)
	if _, err := r.store.VerifyAccess(ctx, pair.Access); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("revoked grant: err = %v", err)
	}
}

func TestTokenLiveRole(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	r.exec(t, `UPDATE hatamoto_users SET role = 'author' WHERE id = $1`, u)
	a, err := r.store.VerifyAccess(ctx, pair.Access)
	if err != nil || a.Person.Role != "author" {
		t.Fatalf("role after change = %q, err = %v", a.Person.Role, err)
	}
	r.exec(t, `UPDATE hatamoto_users SET access_ends_at = now() - interval '1 hour' WHERE id = $1`, u)
	if _, err := r.store.VerifyAccess(ctx, pair.Access); !errors.Is(err, ErrUserGone) {
		t.Errorf("access ended: err = %v, want ErrUserGone", err)
	}
	r.exec(t, `DELETE FROM hatamoto_users WHERE id = $1`, u)
	if _, err := r.store.VerifyAccess(ctx, pair.Access); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("deleted: err = %v, want ErrInvalidToken", err)
	}
	if n := r.count(t, `SELECT (SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1)
		+ (SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE grant_id = $1)`, pair.GrantID); n != 0 {
		t.Errorf("rows left after person delete = %d", n)
	}
}

func TestTokenRotate(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	next, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil)
	if err != nil {
		t.Fatal(err)
	}
	if next.Access == pair.Access || next.Refresh == pair.Refresh || next.GrantID != pair.GrantID ||
		!slices.Equal(next.Scopes, codeReadScopes()) || next.Person.UserID != u {
		t.Errorf("next = %+v", next)
	}
	if _, err := r.store.VerifyAccess(ctx, pair.Access); err != nil {
		t.Errorf("old access after rotate: %v", err)
	}
	if _, err := r.store.VerifyAccess(ctx, next.Access); err != nil {
		t.Errorf("new access: %v", err)
	}
	if n := r.count(t, `SELECT count(DISTINCT family_id) FROM hatamoto_mcp_oauth_tokens WHERE grant_id = $1`, pair.GrantID); n != 1 {
		t.Errorf("families = %d, want 1", n)
	}
	for name, in := range map[string]RotateInput{
		"other client":   {Refresh: next.Refresh, ClientID: uuid.New(), Resource: codeResource},
		"other resource": {Refresh: next.Refresh, ClientID: c.ID, Resource: "https://site.example/other"},
		"access token":   {Refresh: next.Access, ClientID: c.ID, Resource: codeResource},
		"unknown":        {Refresh: RefreshPrefix + "unknown", ClientID: c.ID, Resource: codeResource},
	} {
		if _, err := r.store.Rotate(ctx, in, nil); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE token_hash = $1 AND spent_at IS NULL`, hashSecret(next.Refresh)); n != 1 {
		t.Error("a rejected request spent the refresh token")
	}
}

func TestTokenRefreshGraceAndReuse(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	next, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); !errors.Is(err, ErrRefreshGrace) {
		t.Fatalf("replay inside grace: err = %v, want ErrRefreshGrace", err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND revoked_at IS NULL`, pair.GrantID); n != 1 {
		t.Error("grace replay revoked the grant")
	}
	if _, err := r.store.VerifyAccess(ctx, next.Access); err != nil {
		t.Errorf("new access after grace replay: %v", err)
	}
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET spent_at = now() - interval '31 seconds' WHERE token_hash = $1`, hashSecret(pair.Refresh))
	if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); !errors.Is(err, ErrRefreshReuse) {
		t.Fatalf("replay after grace: err = %v, want ErrRefreshReuse", err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND revoked_at IS NOT NULL AND revoked_by IS NULL`, pair.GrantID); n != 1 {
		t.Error("reuse did not revoke the grant")
	}
	if _, err := r.store.VerifyAccess(ctx, next.Access); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("new access after reuse: err = %v, want ErrInvalidToken", err)
	}
}

func TestTokenRotateConcurrent(t *testing.T) {
	r := newRig(t, Options{})
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.store.Rotate(context.Background(), tokRotate(c, pair.Refresh), nil)
		}()
	}
	wg.Wait()
	var ok, grace int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrRefreshGrace):
			grace++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if ok != 1 || grace != 1 {
		t.Errorf("ok = %d, grace = %d, want 1 and 1", ok, grace)
	}
}

func TestTokenRotateUserGoneSpendsNothing(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	r.exec(t, `UPDATE hatamoto_users SET access_ends_at = now() - interval '1 hour' WHERE id = $1`, u)
	if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); !errors.Is(err, ErrUserGone) {
		t.Fatalf("err = %v, want ErrUserGone", err)
	}
	r.exec(t, `UPDATE hatamoto_users SET access_ends_at = NULL WHERE id = $1`, u)
	errRefused := errors.New("refused")
	if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), func(context.Context, Person) error { return errRefused }); !errors.Is(err, errRefused) {
		t.Fatalf("allow hook: err = %v", err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE grant_id = $1 AND spent_at IS NOT NULL`, pair.GrantID); n != 0 {
		t.Errorf("spent tokens = %d, want 0", n)
	}
	if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); err != nil {
		t.Errorf("rotate after the person is back: %v", err)
	}
}

func TestTokenTouchGrant(t *testing.T) {
	r := newRig(t, Options{})
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND last_used_at IS NULL`, pair.GrantID); n != 1 {
		t.Fatal("last_used_at set before use")
	}
	if err := r.store.TouchGrant(context.Background(), pair.GrantID); err != nil {
		t.Fatal(err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND last_used_at IS NOT NULL`, pair.GrantID); n != 1 {
		t.Error("last_used_at not set")
	}
}

func TestTokenRotateErrorsCarryGrant(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	pair := tokMint(t, r, u, c)
	if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); err != nil {
		t.Fatal(err)
	}
	refrCheck := func(want error) {
		t.Helper()
		_, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil)
		var re *RefreshError
		if !errors.Is(err, want) || !errors.As(err, &re) || re.GrantID != pair.GrantID || re.UserID != u {
			t.Fatalf("err = %v (%+v), want %v with grant %s and person %s", err, re, want, pair.GrantID, u)
		}
	}
	refrCheck(ErrRefreshGrace)
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET spent_at = now() - interval '31 seconds' WHERE token_hash = $1`, hashSecret(pair.Refresh))
	refrCheck(ErrRefreshReuse)
	_, err := r.store.Rotate(ctx, tokRotate(c, RefreshPrefix+"unknown"), nil)
	var re *RefreshError
	if !errors.Is(err, ErrInvalidToken) || errors.As(err, &re) {
		t.Errorf("unknown refresh: err = %v, want plain ErrInvalidToken", err)
	}
}

func TestTokenGraceReplayRechecksPerson(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*rig, uuid.UUID, Client, Pair) {
		r := newRig(t, Options{})
		u, c := r.newUser(t, "owner"), r.newClient(t)
		pair := tokMint(t, r, u, c)
		if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); err != nil {
			t.Fatal(err)
		}
		return r, u, c, pair
	}
	live := func(t *testing.T, r *rig, pair Pair) {
		t.Helper()
		if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND revoked_at IS NULL`, pair.GrantID); n != 1 {
			t.Error("a refused grace replay revoked the grant")
		}
	}
	t.Run("access ended", func(t *testing.T) {
		r, u, c, pair := setup(t)
		r.exec(t, `UPDATE hatamoto_users SET access_ends_at = now() WHERE id = $1`, u)
		if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil); !errors.Is(err, ErrUserGone) {
			t.Fatalf("err = %v, want ErrUserGone", err)
		}
		live(t, r, pair)
	})
	t.Run("allow hook refuses", func(t *testing.T) {
		r, _, c, pair := setup(t)
		refuse := func(context.Context, Person) error { return ErrNotAllowed }
		if _, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), refuse); !errors.Is(err, ErrNotAllowed) {
			t.Fatalf("err = %v, want ErrNotAllowed", err)
		}
		live(t, r, pair)
	})
	t.Run("demoted carries the live role", func(t *testing.T) {
		r, u, c, pair := setup(t)
		r.exec(t, `UPDATE hatamoto_users SET role = 'editor' WHERE id = $1`, u)
		_, err := r.store.Rotate(ctx, tokRotate(c, pair.Refresh), nil)
		var re *RefreshError
		if !errors.As(err, &re) || !errors.Is(err, ErrRefreshGrace) || re.Role != "editor" {
			t.Fatalf("err = %v, want grace with Role editor", err)
		}
		live(t, r, pair)
	})
}
