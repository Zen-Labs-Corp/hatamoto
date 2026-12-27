//go:build integration

package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/user"
)

var (
	flowHrefRx = regexp.MustCompile(`<a href="([^"]+)">Continue to sign in</a>`)
	flowCSRFRx = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)
	flowMetaRx = regexp.MustCompile(`<meta http-equiv="refresh" content="0;url=([^"]+)"`)
	flowDiscRx = regexp.MustCompile(`data-hm-post="(/admin/profile/connected-apps/[0-9a-f-]{36}/disconnect)"`)
)

// The whole browser flow over real HTTP against Postgres: register, authorize, the admin
// password sign-in with next, consent, the return page's target, token, /mcp, refresh,
// revoke and a 401 afterwards.
//
//	DATABASE_URL=... go test -tags integration ./internal/server -run MCPOAuthBrowserFlowIntegration
func TestMCPOAuthBrowserFlowIntegration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; needs a migrated Postgres")
	}
	const origin = "https://oauth-it.example.test"
	const redirect = "https://client.example/cb"
	const state = "s t&ü"
	t.Setenv("JWT_SECRET", strings.Repeat("j", 40))
	t.Setenv("HATAMOTO_CANONICAL_SLUG", "oauth-it")
	t.Setenv("HATAMOTO_SITE_NAME", "OAuth IT")
	t.Setenv("SMTP_FROM", "it@example.test")
	t.Setenv("SMTP_FROM_NAME", "OAuth IT")
	t.Setenv("PUBLIC_BASE_URL", origin)
	t.Setenv("ENVIRONMENT", "development")
	t.Setenv("HATAMOTO_DEVELOPER_REGISTRY_URL", "off")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Admin.Resolved = "/admin"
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
	exec(`INSERT INTO hatamoto_site_config (company_name) VALUES ('OAuth IT') ON CONFLICT (id) DO NOTHING`)
	var wasOn bool
	if err := db.Pool().QueryRow(ctx, `SELECT mcp_oauth_enabled FROM hatamoto_site_config WHERE id = TRUE`).Scan(&wasOn); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE hatamoto_site_config SET mcp_oauth_enabled = TRUE WHERE id = TRUE`)

	email := "flow-" + uuid.NewString()[:6] + "@example.test"
	const password = "correct horse battery staple 9"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	userID := uuid.New()
	exec(`INSERT INTO hatamoto_users (id,email,name,password_hash,role) VALUES ($1,$2,'Dana Editor',$3,'editor')`, userID, email, hash)
	var clientID uuid.UUID
	t.Cleanup(func() {
		c := context.Background()
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_admin_audit WHERE action LIKE 'mcp_oauth.%' AND actor_id=$1`, userID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_sessions WHERE user_id=$1`, userID)
		_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_users WHERE id=$1`, userID)
		if clientID != uuid.Nil {
			_, _ = db.Pool().Exec(c, `DELETE FROM hatamoto_mcp_oauth_clients WHERE id=$1`, clientID)
		}
		_, _ = db.Pool().Exec(c, `UPDATE hatamoto_site_config SET mcp_oauth_enabled = $1 WHERE id = TRUE`, wasOn)
	})

	srv := New(cfg, db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if srv.renderErr != nil {
		t.Fatal(srv.renderErr)
	}
	completeProfile(t, srv, &user.User{ID: userID, Email: email}) // the admin sends a person with no profile to finish it first
	ts := httptest.NewServer(srv.router)
	t.Cleanup(ts.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, path, ctype, body string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if method == http.MethodGet {
			navigation(req) // a browser navigates to the admin; the admin answers 404 to anything else
		} else {
			req.Header.Set("Origin", ts.URL)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	const form = "application/x-www-form-urlencoded"
	postForm := func(path string, v url.Values) (*http.Response, string) {
		t.Helper()
		return do("POST", path, form, v.Encode())
	}
	// grab never prints a match: it may be a code, a state or a request id.
	grab := func(rx *regexp.Regexp, body, what string) string {
		t.Helper()
		m := rx.FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("no %s in a %d-byte body", what, len(body))
		}
		return html.UnescapeString(m[1])
	}

	// 1 Register.
	resp, body := do("POST", "/oauth/register", "application/json",
		`{"client_name":"Example MCP client","redirect_uris":["`+redirect+`"]}`)
	var reg map[string]any
	if err := jsonx.Unmarshal([]byte(body), &reg); err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: %d (%d bytes) %v", resp.StatusCode, len(body), err)
	}
	clientID, err = uuid.Parse(reg["client_id"].(string))
	if err != nil {
		t.Fatal(err)
	}

	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	authorizePath := func() string {
		return "/oauth/authorize?" + url.Values{
			"client_id": {clientID.String()}, "redirect_uri": {redirect}, "response_type": {"code"},
			"code_challenge": {challenge}, "code_challenge_method": {"S256"},
			"resource": {origin + "/mcp"}, "state": {state}, "scope": {"read:entities"},
		}.Encode()
	}

	// 2 Authorize: a neutral 200 page that never redirects and shows nothing of the request.
	resp, body = do("GET", authorizePath(), "", "")
	if resp.StatusCode != 200 || resp.Header.Get("Location") != "" {
		t.Fatalf("authorize = %d, Location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if strings.Contains(body, "Example MCP client") || strings.Contains(body, "client.example") {
		t.Error("the authorize page shows a value of the request")
	}
	href := grab(flowHrefRx, body, "sign-in link")
	if !strings.HasPrefix(href, "/admin/login?next=") {
		t.Fatalf("sign-in link has the wrong shape (%d bytes)", len(href))
	}
	next, err := url.Parse(href)
	if err != nil {
		t.Fatal(err)
	}
	nextPath := next.Query().Get("next")
	if !strings.HasPrefix(nextPath, "/admin/oauth/consent?req=") {
		t.Fatalf("next has the wrong shape (%d bytes)", len(nextPath))
	}

	// 3, 4 Sign in with a password; the login skips to next.
	resp, body = do("GET", href, "", "")
	if resp.StatusCode != 200 {
		t.Fatalf("login page = %d", resp.StatusCode)
	}
	csrf := grab(flowCSRFRx, body, "csrf token")
	resp, _ = postForm("/admin/login", url.Values{"email": {email}, "password": {password}, "next": {nextPath}, "_csrf": {csrf}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != nextPath {
		t.Fatalf("sign-in = %d, Location is next: %v", resp.StatusCode, resp.Header.Get("Location") == nextPath)
	}

	// 5 Consent page.
	resp, body = do("GET", nextPath, "", "")
	if resp.StatusCode != 200 || !strings.Contains(body, "Example MCP client") || !strings.Contains(body, "has not verified it") {
		t.Fatalf("consent = %d (%d bytes), Location %q", resp.StatusCode, len(body), strings.SplitN(resp.Header.Get("Location"), "?", 2)[0])
	}
	csrf = grab(flowCSRFRx, body, "csrf token")
	req := next.Query().Get("next")
	req = req[strings.Index(req, "req=")+len("req="):]

	// 6 Allow.
	resp, body = postForm("/admin/oauth/consent", url.Values{"req": {req}, "decision": {"allow"}, "preset": {"readwrite"}, "_csrf": {csrf}})
	if resp.StatusCode != 200 || resp.Header.Get("Location") != "" {
		t.Fatalf("allow = %d, Location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	target, err := url.Parse(grab(flowMetaRx, body, "meta refresh"))
	if err != nil {
		t.Fatal(err)
	}
	q := target.Query()
	if target.Scheme+"://"+target.Host+target.Path != redirect || q.Get("state") != state || q.Get("iss") != origin || q.Get("code") == "" {
		t.Fatalf("return target is wrong (state ok %v, iss ok %v, code %d bytes)", q.Get("state") == state, q.Get("iss") == origin, len(q.Get("code")))
	}
	code := q.Get("code")

	// 7 Token.
	tokenJSON := func(v url.Values) (int, map[string]any) {
		t.Helper()
		r, b := postForm("/oauth/token", v)
		out := map[string]any{}
		if err := jsonx.Unmarshal([]byte(b), &out); err != nil {
			t.Fatalf("token body (%d bytes): %v", len(b), err)
		}
		return r.StatusCode, out
	}
	status, tok := tokenJSON(url.Values{
		"grant_type": {"authorization_code"}, "client_id": {clientID.String()}, "code": {code},
		"redirect_uri": {redirect}, "code_verifier": {verifier}, "resource": {origin + "/mcp"},
	})
	if status != 200 {
		t.Fatalf("exchange = %d, error %v", status, tok["error"])
	}
	access, refresh := tok["access_token"].(string), tok["refresh_token"].(string)
	scope, _ := tok["scope"].(string)
	if !strings.HasPrefix(access, "hmo_") || !strings.HasPrefix(refresh, "hmr_") {
		t.Fatal("the pair has the wrong shape")
	}
	for _, s := range []string{"read:seo", "write:seo", "write:terms"} {
		if strings.Contains(" "+scope+" ", " "+s+" ") {
			t.Errorf("an editor got %s", s)
		}
	}

	// 8 /mcp with the access token.
	callTool := func(access string) error {
		t.Helper()
		client := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "1"}, nil)
		sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer{access}}}, nil)
		if err != nil {
			return err
		}
		defer sess.Close()
		res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "entities_list", Arguments: map[string]any{}})
		if err != nil {
			return err
		}
		if res.IsError {
			t.Fatal("entities_list answered an error")
		}
		return nil
	}
	if err := callTool(access); err != nil {
		t.Fatalf("tools/call with the access token: %v", err)
	}

	// 9 Refresh.
	status, next2 := tokenJSON(url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID.String()}, "refresh_token": {refresh}})
	if status != 200 || next2["access_token"] == access {
		t.Fatalf("refresh = %d", status)
	}
	access2, refresh2 := next2["access_token"].(string), next2["refresh_token"].(string)
	if err := callTool(access2); err != nil {
		t.Fatalf("tools/call after refresh: %v", err)
	}

	// 10, 11 Revoke, then /mcp refuses the new access token.
	if resp, _ := postForm("/oauth/revoke", url.Values{"client_id": {clientID.String()}, "token": {refresh2}}); resp.StatusCode != 200 {
		t.Fatalf("revoke = %d", resp.StatusCode)
	}
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{}`))
	req2.Header.Set("Authorization", "Bearer "+access2)
	r2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("/mcp after revoke = %d, want 401", r2.StatusCode)
	}

	// 12 Signed in already: the sign-in link goes straight to the consent page.
	_, body = do("GET", authorizePath(), "", "")
	href = grab(flowHrefRx, body, "sign-in link")
	resp, _ = do("GET", href, "", "")
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(resp.Header.Get("Location"), "/admin/oauth/consent?req=") {
		t.Fatalf("signed-in sign-in link = %d", resp.StatusCode)
	}

	// 13 Connect again from the consent page the sign-in link led to.
	consentPath := resp.Header.Get("Location")
	_, body = do("GET", consentPath, "", "")
	csrf = grab(flowCSRFRx, body, "csrf token")
	req = consentPath[strings.Index(consentPath, "req=")+len("req="):]
	_, body = postForm("/admin/oauth/consent", url.Values{"req": {req}, "decision": {"allow"}, "preset": {"readwrite"}, "_csrf": {csrf}})
	target, err = url.Parse(grab(flowMetaRx, body, "meta refresh"))
	if err != nil {
		t.Fatal(err)
	}
	status, tok3 := tokenJSON(url.Values{
		"grant_type": {"authorization_code"}, "client_id": {clientID.String()}, "code": {target.Query().Get("code")},
		"redirect_uri": {redirect}, "code_verifier": {verifier}, "resource": {origin + "/mcp"},
	})
	if status != 200 {
		t.Fatalf("second exchange = %d, error %v", status, tok3["error"])
	}
	access3, refresh3 := tok3["access_token"].(string), tok3["refresh_token"].(string)
	if err := callTool(access3); err != nil {
		t.Fatalf("tools/call with the second connection: %v", err)
	}

	// 14 Your profile lists it, with a Disconnect button.
	resp, body = do("GET", "/admin/profile", "", "")
	if resp.StatusCode != 200 || !strings.Contains(body, `id="connected-apps"`) || !strings.Contains(body, "Example MCP client") {
		t.Fatalf("profile = %d without the connected app", resp.StatusCode)
	}
	disconnect := grab(flowDiscRx, body, "disconnect action")
	csrf = grab(flowCSRFRx, body, "csrf token")

	// 15 Disconnect.
	resp, _ = postForm(disconnect, url.Values{"_csrf": {csrf}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/profile#connected-apps" {
		t.Fatalf("disconnect = %d, Location %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	// 16 The access token gets 401, the refresh token invalid_grant, and the list is empty.
	req3, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{}`))
	req3.Header.Set("Authorization", "Bearer "+access3)
	r3, err := http.DefaultClient.Do(req3)
	if err != nil {
		t.Fatal(err)
	}
	r3.Body.Close()
	if r3.StatusCode != http.StatusUnauthorized {
		t.Fatalf("/mcp after disconnect = %d, want 401", r3.StatusCode)
	}
	status, tokErr := tokenJSON(url.Values{"grant_type": {"refresh_token"}, "client_id": {clientID.String()}, "refresh_token": {refresh3}})
	if status != 400 || tokErr["error"] != "invalid_grant" {
		t.Fatalf("refresh after disconnect = %d, error %v", status, tokErr["error"])
	}
	_, body = do("GET", "/admin/profile", "", "")
	if !strings.Contains(body, "No apps are connected") {
		t.Error("the profile still lists the disconnected app")
	}
}
