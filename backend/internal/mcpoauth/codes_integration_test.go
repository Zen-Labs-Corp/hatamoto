//go:build integration

package mcpoauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

const codeRedirect = "https://client.example/cb"
const codeResource = "https://site.example/mcp"

// codeFlow issues a code for u and c and returns it with the matching verifier.
func codeFlow(t *testing.T, r *rig, u uuid.UUID, c Client, scopes []string) (code, verifier string) {
	t.Helper()
	verifier = strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	code, err := r.store.IssueCode(context.Background(), CodeInput{
		ClientID: c.ID, UserID: u, RedirectURI: codeRedirect, Resource: codeResource, Scopes: scopes,
		CodeChallenge: base64.RawURLEncoding.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatal(err)
	}
	return code, verifier
}

func codeExchange(c Client, code, verifier string) ExchangeInput {
	return ExchangeInput{Code: code, ClientID: c.ID, RedirectURI: codeRedirect, Verifier: verifier, Resource: codeResource}
}

func codeReadScopes() []string {
	out := make([]string, len(PresetRead))
	for i, s := range PresetRead {
		out[i] = string(s)
	}
	return out
}

func codeReadWriteScopes() []string {
	out := make([]string, len(PresetReadWrite))
	for i, s := range PresetReadWrite {
		out[i] = string(s)
	}
	return out
}

func TestCodeExchangeIssuesPair(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	code, verifier := codeFlow(t, r, u, c, codeReadScopes())
	pair, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pair.Access, AccessPrefix) || !strings.HasPrefix(pair.Refresh, RefreshPrefix) {
		t.Errorf("prefixes: %q %q", pair.Access, pair.Refresh)
	}
	if !slices.Equal(pair.Scopes, codeReadScopes()) || pair.Person.UserID != u || pair.Person.Role != "editor" || pair.Person.Name != "Sam Person" {
		t.Errorf("pair = %+v", pair)
	}
	if !pair.AccessExpires.Before(pair.RefreshExpires) {
		t.Errorf("expiry order: %v %v", pair.AccessExpires, pair.RefreshExpires)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE id = $1 AND user_id = $2 AND client_id = $3 AND revoked_at IS NULL`, pair.GrantID, u, c.ID); n != 1 {
		t.Errorf("grant rows = %d", n)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_clients WHERE id = $1 AND last_granted_at IS NOT NULL AND last_active_at IS NOT NULL`, c.ID); n != 1 {
		t.Error("client last_granted_at not set")
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE grant_id = $1`, pair.GrantID); n != 2 {
		t.Errorf("token rows = %d", n)
	}
	for _, plain := range []string{pair.Access, pair.Refresh, code} {
		if n := r.count(t, `SELECT (SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE token_hash = convert_to($1, 'UTF8'))
			+ (SELECT count(*) FROM hatamoto_mcp_oauth_codes WHERE code_hash = convert_to($1, 'UTF8'))`, plain); n != 0 {
			t.Error("plain secret stored")
		}
	}
}

func TestCodeSingleUseReuseRevokesFamily(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	code, verifier := codeFlow(t, r, u, c, codeReadScopes())
	pair, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil); !errors.Is(err, ErrCodeReused) {
		t.Fatalf("second exchange: err = %v, want ErrCodeReused", err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE grant_id = $1 AND revoked_at IS NOT NULL`, pair.GrantID); n != 2 {
		t.Errorf("revoked tokens = %d, want 2", n)
	}
}

func TestCodeRejects(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	other := r.newClient(t)
	for name, mut := range map[string]func(in *ExchangeInput, code string){
		"wrong verifier": func(in *ExchangeInput, _ string) { in.Verifier = strings.Repeat("w", 43) },
		"wrong redirect": func(in *ExchangeInput, _ string) { in.RedirectURI = "https://client.example/other" },
		"wrong client":   func(in *ExchangeInput, _ string) { in.ClientID = other.ID },
		"wrong resource": func(in *ExchangeInput, _ string) { in.Resource = "https://site.example/other" },
		"expired": func(_ *ExchangeInput, code string) {
			r.exec(t, `UPDATE hatamoto_mcp_oauth_codes SET expires_at = now() - interval '1 second' WHERE code_hash = $1`, hashSecret(code))
		},
		"unknown code": func(in *ExchangeInput, _ string) { in.Code = "nope" },
	} {
		t.Run(name, func(t *testing.T) {
			code, verifier := codeFlow(t, r, u, c, codeReadScopes())
			in := codeExchange(c, code, verifier)
			mut(&in, code)
			if _, err := r.store.ExchangeCode(ctx, in, nil); !errors.Is(err, ErrCodeInvalid) {
				t.Fatalf("err = %v, want ErrCodeInvalid", err)
			}
			if name == "unknown code" {
				return
			}
			if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_codes WHERE code_hash = $1 AND used_at IS NOT NULL`, hashSecret(code)); n != 1 {
				t.Error("code not consumed after a failed check")
			}
			if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE user_id = $1`, u); n != 0 {
				t.Error("grant created by a rejected exchange")
			}
		})
	}
}

func TestCodeScopesOutsidePresets(t *testing.T) {
	r := newRig(t, Options{})
	u, c := r.newUser(t, "editor"), r.newClient(t)
	for _, scopes := range [][]string{{"*"}, {"write:settings"}, nil, {"read:entities", "read:entities"}} {
		_, err := r.store.IssueCode(context.Background(), CodeInput{
			ClientID: c.ID, UserID: u, RedirectURI: codeRedirect, Resource: codeResource,
			CodeChallenge: strings.Repeat("c", 43), Scopes: scopes,
		})
		if !errors.Is(err, ErrScope) {
			t.Errorf("scopes %v: err = %v, want ErrScope", scopes, err)
		}
	}
}

func TestCodeUserGoneAndAllowHook(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	c := r.newClient(t)

	gone := r.newUser(t, "editor")
	code, verifier := codeFlow(t, r, gone, c, codeReadScopes())
	r.exec(t, `UPDATE hatamoto_users SET access_ends_at = now() - interval '1 hour' WHERE id = $1`, gone)
	if _, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil); !errors.Is(err, ErrUserGone) {
		t.Errorf("access ended: err = %v, want ErrUserGone", err)
	}

	refused := r.newUser(t, "editor")
	errRefused := errors.New("refused")
	code, verifier = codeFlow(t, r, refused, c, codeReadScopes())
	_, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), func(context.Context, Person) error { return errRefused })
	if !errors.Is(err, errRefused) {
		t.Errorf("allow hook: err = %v, want its error", err)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE user_id IN ($1, $2)`, gone, refused); n != 0 {
		t.Errorf("grants = %d, want 0", n)
	}
}

func TestCodeSecondConsentReplacesScopes(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	code, verifier := codeFlow(t, r, u, c, codeReadScopes())
	first, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	code, verifier = codeFlow(t, r, u, c, codeReadWriteScopes())
	second, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.GrantID != first.GrantID {
		t.Errorf("grant id changed: %v -> %v", first.GrantID, second.GrantID)
	}
	var scopes []string
	if err := r.db.Pool().QueryRow(ctx, `SELECT scopes FROM hatamoto_mcp_oauth_grants WHERE id = $1`, first.GrantID).Scan(&scopes); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(scopes, codeReadWriteScopes()) {
		t.Errorf("scopes = %v", scopes)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE family_id = (SELECT id FROM hatamoto_mcp_oauth_codes WHERE code_hash = $1) AND revoked_at IS NULL`, hashSecret(code)); n != 2 {
		t.Errorf("live new tokens = %d, want 2", n)
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_tokens WHERE grant_id = $1 AND revoked_at IS NOT NULL`, first.GrantID); n != 2 {
		t.Errorf("revoked old tokens = %d, want 2", n)
	}
}

func TestCodeAfterRevokeCreatesNewGrant(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	code, verifier := codeFlow(t, r, u, c, codeReadScopes())
	first, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.exec(t, `UPDATE hatamoto_mcp_oauth_grants SET revoked_at = now() WHERE id = $1`, first.GrantID)
	code, verifier = codeFlow(t, r, u, c, codeReadScopes())
	second, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.GrantID == first.GrantID {
		t.Error("a revoked grant was revived")
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE revoked_at IS NULL AND id = $1`, first.GrantID); n != 0 {
		t.Error("old grant live again")
	}
}

func TestCodeConcurrentFirstExchangesShareOneGrant(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		u, c := r.newUser(t, "editor"), r.newClient(t)
		codeA, verA := codeFlow(t, r, u, c, codeReadScopes())
		codeB, verB := codeFlow(t, r, u, c, codeReadScopes())
		start := make(chan struct{})
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for j, in := range []ExchangeInput{codeExchange(c, codeA, verA), codeExchange(c, codeB, verB)} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[j] = r.store.ExchangeCode(ctx, in, nil)
			}()
		}
		close(start)
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("iteration %d: exchange failed: %v", i, err)
			}
		}
		if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE user_id = $1 AND client_id = $2 AND revoked_at IS NULL`, u, c.ID); n != 1 {
			t.Fatalf("iteration %d: live grants = %d, want 1", i, n)
		}
	}
}

func TestCodeStaleGrantIsReplacedNotRevived(t *testing.T) {
	r := newRig(t, Options{})
	ctx := context.Background()
	u, c := r.newUser(t, "editor"), r.newClient(t)
	code, verifier := codeFlow(t, r, u, c, codeReadScopes())
	first, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.exec(t, `UPDATE hatamoto_mcp_oauth_tokens SET expires_at = now() - interval '1 second' WHERE grant_id = $1 AND kind = 'refresh'`, first.GrantID)
	code, verifier = codeFlow(t, r, u, c, codeReadScopes())
	second, err := r.store.ExchangeCode(ctx, codeExchange(c, code, verifier), nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.GrantID == first.GrantID {
		t.Fatal("the stale grant was revived")
	}
	if !revGrantRevoked(t, r, first.GrantID) {
		t.Error("stale grant not revoked")
	}
	if n := r.count(t, `SELECT count(*) FROM hatamoto_mcp_oauth_grants WHERE user_id = $1 AND client_id = $2 AND revoked_at IS NULL`, u, c.ID); n != 1 {
		t.Errorf("live grants = %d, want 1", n)
	}
}
