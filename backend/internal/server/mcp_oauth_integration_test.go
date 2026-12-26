//go:build integration

package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
)

// The HTTP token flow against Postgres: register, exchange a code, use the access token on
// /mcp, refresh with a grace replay, lose and regain the right to connect, reuse after the
// grace window, then revoke. Production code has no code issuer yet (the consent step),
// so the test mints codes through the store.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run MCPOAuthTokenFlowIntegration
func TestMCPOAuthTokenFlowIntegration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; needs a migrated Postgres")
	}
	const origin = "https://oauth-it.example.test"
	const redirect = "https://client.example/cb"
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "oauth-it")
	t.Setenv("HATAMOTO_SITE_NAME", "OAuth IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "OAuth IT")
	t.Setenv("PUBLIC_BASE_URL", origin)
	t.Setenv("ENVIRONMENT", "development")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := database.New(ctx, cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Pool().Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := db.Pool().QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}

	sfx := uuid.NewString()[:6]
	userID := uuid.New()
	exec(`INSERT INTO hatamoto_users (id,email,name,password_hash,role) VALUES ($1,$2,$3,'x','editor')`,
		userID, "oauth-"+sfx+"@example.test", "Dana Editor "+sfx)
	var clientID uuid.UUID
	var grants []uuid.UUID
	t.Cleanup(func() {
		c := context.Background()
		for _, g := range grants {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_admin_audit WHERE action LIKE 'mcp_oauth.%' AND target=$1`, g.String())
		}
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_users WHERE id=$1`, userID)
		if clientID != uuid.Nil {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_mcp_oauth_clients WHERE id=$1`, clientID)
		}
	})

	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.mcpOAuthOn = func(context.Context) bool { return true }
	ts := httptest.NewServer(srv.router)
	t.Cleanup(ts.Close)

	postForm := func(path string, v url.Values) (int, map[string]any) {
		t.Helper()
		resp, err := http.Post(ts.URL+path, "application/x-www-form-urlencoded", strings.NewReader(v.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		out := map[string]any{}
		if len(raw) > 0 {
			if err := jsonx.Unmarshal(raw, &out); err != nil {
				t.Fatalf("%s body %q: %v", path, raw, err)
			}
		}
		return resp.StatusCode, out
	}
	token := func(v url.Values) (int, map[string]any) { t.Helper(); return postForm("/oauth/token", v) }
	wantError := func(status int, body map[string]any, wantStatus int, code string) {
		t.Helper()
		if status != wantStatus || body["error"] != code {
			t.Fatalf("got %d %v, want %d %s", status, body, wantStatus, code)
		}
	}
	mcpStatus := func(access string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+access)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	// Register over HTTP.
	resp, err := http.Post(ts.URL+"/oauth/register", "application/json",
		strings.NewReader(`{"client_name":"Example MCP client","redirect_uris":["`+redirect+`"]}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var reg map[string]any
	if err := jsonx.Unmarshal(raw, &reg); err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: %d %s %v", resp.StatusCode, raw, err)
	}
	clientID, err = uuid.Parse(reg["client_id"].(string))
	if err != nil {
		t.Fatal(err)
	}

	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	scopes := make([]string, len(mcpoauth.PresetReadWrite))
	for i, s := range mcpoauth.PresetReadWrite {
		scopes[i] = string(s)
	}
	newCode := func() string {
		t.Helper()
		code, err := srv.mcpOAuth.IssueCode(ctx, mcpoauth.CodeInput{
			ClientID: clientID, UserID: userID, RedirectURI: redirect, CodeChallenge: challenge,
			Resource: origin + "/mcp", Scopes: scopes,
		})
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	codeForm := func(code string) url.Values {
		return url.Values{
			"grant_type": {"authorization_code"}, "client_id": {clientID.String()}, "code": {code},
			"redirect_uri": {redirect}, "code_verifier": {verifier}, "resource": {origin + "/mcp"},
		}
	}
	refreshForm := func(refresh string) url.Values {
		return url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID.String()}, "refresh_token": {refresh}}
	}
	grantOf := func(access string) uuid.UUID {
		t.Helper()
		var g uuid.UUID
		if err := db.Pool().QueryRow(ctx, `SELECT grant_id FROM hatamoto_mcp_oauth_tokens WHERE token_hash=$1`,
			sha256Of(access)).Scan(&g); err != nil {
			t.Fatal(err)
		}
		grants = append(grants, g)
		return g
	}

	// A wrong verifier, a missing resource and an unregistered redirect all refuse.
	bad := codeForm(newCode())
	bad.Set("code_verifier", strings.Repeat("w", 43))
	status, body := token(bad)
	wantError(status, body, 400, "invalid_grant")
	noRes := codeForm(newCode())
	noRes.Del("resource")
	status, body = token(noRes)
	wantError(status, body, 400, "invalid_request")
	badRedirect := codeForm(newCode())
	badRedirect.Set("redirect_uri", "https://client.example/other")
	status, body = token(badRedirect)
	wantError(status, body, 400, "invalid_grant")

	// The right request: an editor's scope has no owner-only entry.
	status, body = token(codeForm(newCode()))
	if status != 200 {
		t.Fatalf("exchange: %d %v", status, body)
	}
	access, refresh0 := body["access_token"].(string), body["refresh_token"].(string)
	if !strings.HasPrefix(access, "hmo_") || !strings.HasPrefix(refresh0, "hmr_") || body["token_type"] != "Bearer" {
		t.Fatalf("pair %v", body)
	}
	for _, s := range []string{"read:seo", "write:seo", "write:terms"} {
		if strings.Contains(" "+body["scope"].(string)+" ", " "+s+" ") {
			t.Errorf("an editor got %s: %q", s, body["scope"])
		}
	}
	grant1 := grantOf(access)

	// The access token works on /mcp.
	client := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
	sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer{access}}}, nil)
	if err != nil {
		t.Fatalf("connect with the access token: %v", err)
	}
	t.Cleanup(func() { sess.Close() })
	if _, err := sess.ListTools(ctx, nil); err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "entities_list", Arguments: map[string]any{}}); err != nil || res.IsError {
		t.Fatalf("entities_list: %v %+v", err, res)
	}

	// Refresh, then a replay inside the grace window gets the same pair.
	status, first := token(refreshForm(refresh0))
	if status != 200 || first["access_token"] == access {
		t.Fatalf("refresh: %d %v", status, first)
	}
	status, replay := token(refreshForm(refresh0))
	if status != 200 || replay["access_token"] != first["access_token"] || replay["refresh_token"] != first["refresh_token"] {
		t.Fatalf("grace replay: %d %v", status, replay)
	}
	refresh1 := first["refresh_token"].(string)

	// A person whose access ended is refused and the token is not spent.
	exec(`UPDATE hatamoto_users SET access_ends_at = now() - interval '1 second' WHERE id=$1`, userID)
	status, body = token(refreshForm(refresh1))
	wantError(status, body, 400, "invalid_grant")
	exec(`UPDATE hatamoto_users SET access_ends_at = NULL WHERE id=$1`, userID)
	status, second := token(refreshForm(refresh1))
	if status != 200 {
		t.Fatalf("refresh after the role came back: %d %v", status, second)
	}

	// A replay after the grace window revokes the grant and writes one event.
	exec(`UPDATE hatamoto_mcp_oauth_tokens SET spent_at = now() - interval '31 seconds' WHERE token_hash=$1`, sha256Of(refresh0))
	status, body = token(refreshForm(refresh0))
	wantError(status, body, 400, "invalid_grant")
	if got := mcpStatus(second["access_token"].(string)); got != http.StatusUnauthorized {
		t.Fatalf("/mcp after reuse: %d", got)
	}
	if n := count(`SELECT count(*) FROM hatamoto_admin_audit WHERE action='mcp_oauth.refresh_reuse' AND target=$1`, grant1.String()); n != 1 {
		t.Fatalf("refresh_reuse events: %d", n)
	}

	// A new sign-in gives a new grant; revoking both of its tokens writes one event.
	status, body = token(codeForm(newCode()))
	if status != 200 {
		t.Fatalf("second exchange: %d %v", status, body)
	}
	access2, refresh2 := body["access_token"].(string), body["refresh_token"].(string)
	grant2 := grantOf(access2)
	if grant2 == grant1 {
		t.Fatal("the revoked grant was reused")
	}
	if status, _ := postForm("/oauth/revoke", url.Values{"token": {refresh2}}); status != 200 {
		t.Fatalf("revoke refresh: %d", status)
	}
	if status, _ := postForm("/oauth/revoke", url.Values{"token": {access2}}); status != 200 {
		t.Fatalf("revoke access: %d", status)
	}
	if n := count(`SELECT count(*) FROM hatamoto_admin_audit WHERE action='mcp_oauth.revoke' AND target=$1`, grant2.String()); n != 1 {
		t.Fatalf("revoke events: %d", n)
	}
	if got := mcpStatus(access2); got != http.StatusUnauthorized {
		t.Fatalf("/mcp after revoke: %d", got)
	}
	if n := count(`SELECT count(*) FROM hatamoto_admin_audit WHERE action='mcp_oauth.connect' AND target = ANY($1)`,
		[]string{grant1.String(), grant2.String()}); n != 2 {
		t.Fatalf("connect events: %d", n)
	}
}

// sha256Of is the stored form of a token: the SHA-256 of its plain value.
func sha256Of(plain string) []byte {
	h := sha256.Sum256([]byte(plain))
	return h[:]
}

// Revoking a grant must drop its cached refresh pair: the handler's ForgetGrants is wired to
// the store's OnRevoke in mountMCPOAuth. The revoke is undone in SQL, so the replay of the
// spent refresh token reaches the grace branch (a revoked grant would answer invalid_grant
// from the store alone) and only the tombstone refuses it.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run MCPOAuthRevokeForgetsGraceIntegration
func TestMCPOAuthRevokeForgetsGraceIntegration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; needs a migrated Postgres")
	}
	const origin = "https://oauth-it.example.test"
	const redirect = "https://client.example/cb"
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "oauth-it")
	t.Setenv("HATAMOTO_SITE_NAME", "OAuth IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "OAuth IT")
	t.Setenv("PUBLIC_BASE_URL", origin)
	t.Setenv("ENVIRONMENT", "development")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := database.New(ctx, cfg.Database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Pool().Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	userID := uuid.New()
	exec(`INSERT INTO hatamoto_users (id,email,name,password_hash,role) VALUES ($1,$2,'Dana Editor','x','editor')`,
		userID, "forget-"+uuid.NewString()[:6]+"@example.test")
	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.mcpOAuthOn = func(context.Context) bool { return true }
	ts := httptest.NewServer(srv.router)
	t.Cleanup(ts.Close)

	resp, err := http.Post(ts.URL+"/oauth/register", "application/json",
		strings.NewReader(`{"client_name":"Example MCP client","redirect_uris":["`+redirect+`"]}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var reg map[string]any
	if err := jsonx.Unmarshal(raw, &reg); err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: %d %s %v", resp.StatusCode, raw, err)
	}
	clientID, err := uuid.Parse(reg["client_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_users WHERE id=$1`, userID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_mcp_oauth_clients WHERE id=$1`, clientID)
	})

	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	scopes := make([]string, len(mcpoauth.PresetReadWrite))
	for i, s := range mcpoauth.PresetReadWrite {
		scopes[i] = string(s)
	}
	code, err := srv.mcpOAuth.IssueCode(ctx, mcpoauth.CodeInput{
		ClientID: clientID, UserID: userID, RedirectURI: redirect, CodeChallenge: base64.RawURLEncoding.EncodeToString(sum[:]),
		Resource: origin + "/mcp", Scopes: scopes,
	})
	if err != nil {
		t.Fatal(err)
	}
	token := func(v url.Values) (int, map[string]any) {
		t.Helper()
		resp, err := http.Post(ts.URL+"/oauth/token", "application/x-www-form-urlencoded", strings.NewReader(v.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		out := map[string]any{}
		if len(raw) > 0 {
			if err := jsonx.Unmarshal(raw, &out); err != nil {
				t.Fatalf("token body %q: %v", raw, err)
			}
		}
		return resp.StatusCode, out
	}
	status, body := token(url.Values{
		"grant_type": {"authorization_code"}, "client_id": {clientID.String()}, "code": {code},
		"redirect_uri": {redirect}, "code_verifier": {verifier}, "resource": {origin + "/mcp"},
	})
	if status != 200 {
		t.Fatalf("exchange: %d %v", status, body)
	}
	refresh0 := body["refresh_token"].(string)
	var grantID uuid.UUID
	if err := db.Pool().QueryRow(ctx, `SELECT grant_id FROM hatamoto_mcp_oauth_tokens WHERE token_hash=$1`,
		sha256Of(refresh0)).Scan(&grantID); err != nil {
		t.Fatal(err)
	}
	refresh := func() (int, map[string]any) {
		return token(url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID.String()}, "refresh_token": {refresh0}})
	}
	if status, body := refresh(); status != 200 {
		t.Fatalf("refresh: %d %v", status, body)
	}
	if status, body := refresh(); status != 200 {
		t.Fatalf("grace replay before the revoke: %d %v", status, body)
	}

	if err := srv.mcpOAuth.RevokeOwn(ctx, userID, grantID); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE hatamoto_mcp_oauth_grants SET revoked_at = NULL WHERE id=$1`, grantID)
	exec(`UPDATE hatamoto_mcp_oauth_tokens SET revoked_at = NULL WHERE grant_id=$1`, grantID)
	if status, body := refresh(); status != 400 || body["error"] != "invalid_grant" {
		t.Fatalf("grace replay after the revoke: %d %v, want 400 invalid_grant", status, body)
	}
}
