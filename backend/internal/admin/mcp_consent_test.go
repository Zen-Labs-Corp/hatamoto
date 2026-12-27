package admin

import (
	"bytes"
	"context"
	"errors"
	"html"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/authzstate"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/user"
)

const (
	consentTestIssuer   = "https://site.example"
	consentTestRedirect = "https://client.example/cb"
	consentTestReq      = "req-1"
)

// fakeConsentStore is an MCPConsentStore over maps; it records spent requests and issued codes.
type fakeConsentStore struct {
	pending  map[string]mcpoauth.Pending
	clients  map[uuid.UUID]mcpoauth.Client
	consumed int
	issued   []mcpoauth.CodeInput
	issueErr error
}

func (f *fakeConsentStore) GetPending(_ context.Context, id string) (mcpoauth.Pending, error) {
	p, ok := f.pending[id]
	if !ok {
		return mcpoauth.Pending{}, mcpoauth.ErrNotFound
	}
	return p, nil
}

func (f *fakeConsentStore) ConsumePending(ctx context.Context, id string) (mcpoauth.Pending, error) {
	p, err := f.GetPending(ctx, id)
	if err != nil {
		return p, err
	}
	delete(f.pending, id)
	f.consumed++
	return p, nil
}

func (f *fakeConsentStore) GetClient(_ context.Context, id uuid.UUID) (mcpoauth.Client, error) {
	c, ok := f.clients[id]
	if !ok {
		return mcpoauth.Client{}, mcpoauth.ErrNotFound
	}
	return c, nil
}

func (f *fakeConsentStore) IssueCode(_ context.Context, in mcpoauth.CodeInput) (string, error) {
	if f.issueErr != nil {
		return "", f.issueErr
	}
	f.issued = append(f.issued, in)
	return "code-1", nil
}

// newConsentRig wires the consent page with one client and one pending request (id consentTestReq).
func newConsentRig(t *testing.T) (*perfRig, *fakeConsentStore, mcpoauth.Client) {
	t.Helper()
	c := mcpoauth.Client{ID: uuid.New(), Name: "Example <b>MCP</b> client", RedirectURIs: []string{consentTestRedirect}}
	st := &fakeConsentStore{
		clients: map[uuid.UUID]mcpoauth.Client{c.ID: c},
		pending: map[string]mcpoauth.Pending{consentTestReq: {
			PendingInput: mcpoauth.PendingInput{
				ClientID: c.ID, RedirectURI: consentTestRedirect, State: "a b&c=é",
				CodeChallenge: strings.Repeat("c", 43), Resource: consentTestIssuer + "/mcp",
				Scope: "read:entities write:entities bogus:scope",
			},
			ClientName: c.Name,
		}},
	}
	p := newPerfRig(t, nil)
	p.a.deps.MCPSignIn = &fakeMCPSignIn{on: true}
	p.a.deps.MCPConsent = st
	p.a.deps.MCPIssuer = consentTestIssuer
	return p, st, c
}

const consentURL = "/admin/oauth/consent"

func TestConsentPage(t *testing.T) {
	t.Parallel()

	p, st, _ := newConsentRig(t)
	rec := p.do("GET", consentURL+"?req="+consentTestReq, "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %v", issues)
	}
	for _, want := range []string{
		"Example &lt;b&gt;MCP&lt;/b&gt; client", "https://client.example", `value="read"`, `value="readwrite"`,
		"Read only", "Read and edit", `name="_csrf"`, `name="decision" value="allow"`, `name="decision" value="deny"`,
		"read:entities", "write:entities", "has not verified it",
		"Choose it only for an app you trust", "Your profile &gt; Connected apps",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "bogus:scope") || strings.Contains(body, "Your role leaves out") {
		t.Error("page shows a scope no preset knows, or a left-out note for an owner")
	}
	if !strings.Contains(body, `value="read" checked`) {
		t.Error("Read only is not checked by default")
	}
	if st.consumed != 0 {
		t.Errorf("GET consumed the request %d times", st.consumed)
	}
	sends, radio, button := strings.Index(body, "Allow sends you to"), strings.Index(body, `value="readwrite"`), strings.Index(body, `name="decision" value="deny"`)
	if sends < radio || sends > button || radio < 0 {
		t.Errorf("returns-to line at %d, want after the presets (%d) and before the buttons (%d)", sends, radio, button)
	}
	compareGolden(t, "pages/oauth-consent.html", normalizePage(body))
}

func TestConsentEditorLeftOut(t *testing.T) {
	t.Parallel()

	p, _, _ := newConsentRig(t)
	body := p.do("GET", consentURL+"?req="+consentTestReq, "editor-token", nil, nil).Body.String()
	i := strings.Index(body, "Your role leaves out")
	if i < 0 {
		t.Fatal("no left-out note for an editor")
	}
	for _, want := range []string{"read:seo", "write:seo", "write:terms"} {
		if !strings.Contains(body[i:], want) {
			t.Errorf("left-out note lacks %q", want)
		}
	}
}

func TestConsentOff(t *testing.T) {
	t.Parallel()

	for name, mut := range map[string]func(*perfRig){
		"switch off":  func(p *perfRig) { p.a.deps.MCPSignIn = &fakeMCPSignIn{} },
		"no address":  func(p *perfRig) { p.a.deps.MCPIssuer = "" },
		"no store":    func(p *perfRig) { p.a.deps.MCPConsent = nil },
		"no settings": func(p *perfRig) { p.a.deps.MCPSignIn = nil },
	} {
		t.Run(name, func(t *testing.T) {
			p, _, _ := newConsentRig(t)
			mut(p)
			if rec := p.do("GET", consentURL+"?req="+consentTestReq, "owner-token", nil, nil); rec.Code != http.StatusNotFound {
				t.Errorf("GET = %d, want 404", rec.Code)
			}
		})
	}
}

func TestConsentErrorPages(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		url string
		mut func(*fakeConsentStore, mcpoauth.Client)
	}{
		"no req":      {consentURL, nil},
		"unknown req": {consentURL + "?req=nope", nil},
		"client gone": {consentURL + "?req=" + consentTestReq, func(st *fakeConsentStore, c mcpoauth.Client) { delete(st.clients, c.ID) }},
		"redirect dropped": {consentURL + "?req=" + consentTestReq, func(st *fakeConsentStore, c mcpoauth.Client) {
			c.RedirectURIs = []string{"https://other.example/cb"}
			st.clients[c.ID] = c
		}},
		"resource differs": {consentURL + "?req=" + consentTestReq, func(st *fakeConsentStore, _ mcpoauth.Client) {
			p := st.pending[consentTestReq]
			p.Resource = "https://elsewhere.example/mcp"
			st.pending[consentTestReq] = p
		}},
	} {
		t.Run(name, func(t *testing.T) {
			p, st, c := newConsentRig(t)
			if tc.mut != nil {
				tc.mut(st, c)
			}
			rec := p.do("GET", tc.url, "owner-token", nil, nil)
			if rec.Code < 400 || rec.Header().Get("Location") != "" {
				t.Errorf("GET = %d, Location %q: want an error page without a redirect", rec.Code, rec.Header().Get("Location"))
			}
			if strings.Contains(rec.Body.String(), "client.example/cb") {
				t.Error("error page shows the client redirect")
			}
		})
	}
}

// Not parallel: it installs a process-wide authorizer.
func TestConsentRefusedState(t *testing.T) {
	p, _, _ := newConsentRig(t)
	authzstate.Set(denyAction{authz.ActionAPIKeyCreatorAct})
	t.Cleanup(authzstate.Reset)

	rec := p.do("GET", consentURL+"?req="+consentTestReq, "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Your role cannot connect MCP clients.") || strings.Contains(body, `name="preset"`) || strings.Contains(body, `value="allow"`) {
		t.Errorf("refused state wrong:\n%s", body)
	}
	if !strings.Contains(body, `value="deny"`) {
		t.Error("refused state has no Cancel button")
	}
}

var (
	metaRefreshRx = regexp.MustCompile(`<meta http-equiv="refresh" content="0;url=([^"]*)"`)
	returnHrefRx  = regexp.MustCompile(`<a class="hm-btn hm-btn--primary" href="([^"]*)"`)
)

// consentPost posts the consent form for req with the given decision and preset.
func consentPost(p *perfRig, token string, form url.Values, hdr map[string]string) *httptest.ResponseRecorder {
	return p.do("POST", consentURL, token, form, hdr)
}

// consentTarget returns the client address the return page opens, checking the meta refresh
// and the button agree.
func consentTarget(t *testing.T, body string) *url.URL {
	t.Helper()
	m := metaRefreshRx.FindStringSubmatch(body)
	h := returnHrefRx.FindStringSubmatch(body)
	if m == nil || h == nil {
		t.Fatalf("return page lacks the meta refresh or the button:\n%s", body)
	}
	meta, href := html.UnescapeString(m[1]), html.UnescapeString(h[1])
	if meta != href {
		t.Fatalf("meta refresh %q != button %q", meta, href)
	}
	u, err := url.Parse(meta)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestConsentAllow(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		token     string
		wantSeo   bool
		wantWrite string
	}{{"owner-token", true, "write:entities"}, {"editor-token", false, "write:entities"}} {
		t.Run(tc.token, func(t *testing.T) {
			p, st, c := newConsentRig(t)
			rec := consentPost(p, tc.token, url.Values{"req": {consentTestReq}, "decision": {"allow"}, "preset": {"readwrite"}}, nil)
			if rec.Code != 200 || rec.Header().Get("Location") != "" || rec.Header().Get("Referrer-Policy") != "no-referrer" || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
				t.Fatalf("POST = %d, Location %q, Referrer-Policy %q", rec.Code, rec.Header().Get("Location"), rec.Header().Get("Referrer-Policy"))
			}
			if len(st.issued) != 1 || st.consumed != 1 {
				t.Fatalf("issued %d codes, consumed %d", len(st.issued), st.consumed)
			}
			in := st.issued[0]
			if in.ClientID != c.ID || in.RedirectURI != consentTestRedirect || in.CodeChallenge != strings.Repeat("c", 43) || in.Resource != consentTestIssuer+"/mcp" {
				t.Errorf("code input %+v does not match the stored request", in)
			}
			if in.UserID.String() != userIDOf(p, tc.token) {
				t.Errorf("code user = %s, want the session user", in.UserID)
			}
			if !slices.Contains(in.Scopes, tc.wantWrite) || slices.Contains(in.Scopes, "read:seo") != tc.wantSeo ||
				slices.Contains(in.Scopes, "write:seo") != tc.wantSeo || slices.Contains(in.Scopes, "write:terms") != tc.wantSeo {
				t.Errorf("scopes = %v", in.Scopes)
			}
			want, err := mcpoauth.RedirectWith(consentTestRedirect, url.Values{"code": {"code-1"}, "state": {"a b&c=é"}, "iss": {consentTestIssuer}})
			if err != nil {
				t.Fatal(err)
			}
			u := consentTarget(t, rec.Body.String())
			if u.String() != want {
				t.Errorf("target = %q, want %q", u, want)
			}
			if q := u.Query(); q.Get("state") != "a b&c=é" || q.Get("code") != "code-1" || q.Get("iss") != consentTestIssuer {
				t.Errorf("query = %v", q)
			}
			assertConsentAudit(t, p, "allowed")
		})
	}
}

// userIDOf is the id of the user behind a rig token.
func userIDOf(p *perfRig, token string) string {
	return p.sessions.byToken[token].UserID.String()
}

// assertConsentAudit checks the one consent event and that it holds no code, state or query.
func assertConsentAudit(t *testing.T, p *perfRig, decision string) {
	t.Helper()
	var n int
	for _, e := range p.events {
		if e.Action != "mcp_oauth.consent" {
			continue
		}
		n++
		if e.Detail["decision"] != decision || e.Detail["client"] == "" || e.Detail["client_id"] != e.Target {
			t.Errorf("audit event %+v, want decision %q", e, decision)
		}
		for _, k := range []string{"code", "state", "redirect_uri", "target"} {
			if _, ok := e.Detail[k]; ok {
				t.Errorf("audit detail holds %q", k)
			}
		}
		for k, v := range e.Detail {
			if s, ok := v.(string); ok && (strings.Contains(s, "code-1") || strings.Contains(s, "a b&c=é") || strings.Contains(s, "client.example")) {
				t.Errorf("audit detail %q leaks %q", k, s)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d consent audit events, want 1", n)
	}
}

func TestConsentDecisions(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		form     url.Values
		wantErr  string
		decision string
	}{
		"cancel":         {url.Values{"decision": {"deny"}, "preset": {"read"}}, "access_denied", "denied"},
		"no decision":    {url.Values{"preset": {"read"}}, "access_denied", "denied"},
		"unknown preset": {url.Values{"decision": {"allow"}, "preset": {"admin"}}, "invalid_request", "denied"},
		"no preset":      {url.Values{"decision": {"allow"}}, "invalid_request", "denied"},
	} {
		t.Run(name, func(t *testing.T) {
			p, st, _ := newConsentRig(t)
			tc.form.Set("req", consentTestReq)
			rec := consentPost(p, "owner-token", tc.form, nil)
			if rec.Code != 200 || rec.Header().Get("Location") != "" {
				t.Fatalf("POST = %d", rec.Code)
			}
			q := consentTarget(t, rec.Body.String()).Query()
			if q.Get("error") != tc.wantErr || q.Get("state") != "a b&c=é" || q.Get("iss") != consentTestIssuer || q.Has("code") {
				t.Errorf("query = %v, want error %s", q, tc.wantErr)
			}
			if len(st.issued) != 0 || st.consumed != 1 {
				t.Errorf("issued %d codes, consumed %d", len(st.issued), st.consumed)
			}
			assertConsentAudit(t, p, tc.decision)
		})
	}
}

func TestConsentIgnoresPostedRequestFields(t *testing.T) {
	t.Parallel()

	p, st, _ := newConsentRig(t)
	rec := consentPost(p, "owner-token", url.Values{
		"req": {consentTestReq}, "decision": {"allow"}, "preset": {"read"},
		"redirect_uri": {"https://evil.example/cb"}, "state": {"other"}, "scope": {"write:seo"},
		"client_id": {uuid.NewString()}, "code_challenge": {strings.Repeat("x", 43)},
	}, nil)
	if rec.Code != 200 || len(st.issued) != 1 {
		t.Fatalf("POST = %d, issued %d", rec.Code, len(st.issued))
	}
	in := st.issued[0]
	if in.RedirectURI != consentTestRedirect || in.CodeChallenge != strings.Repeat("c", 43) || slices.Contains(in.Scopes, "write:seo") || slices.Contains(in.Scopes, "write:entities") {
		t.Errorf("code input %+v used a posted field", in)
	}
	if u := consentTarget(t, rec.Body.String()); u.Host != "client.example" || u.Query().Get("state") != "a b&c=é" {
		t.Errorf("target = %s", u)
	}
}

// Not parallel: it installs a process-wide authorizer.
func TestConsentPostRefused(t *testing.T) {
	p, st, _ := newConsentRig(t)
	authzstate.Set(denyAction{authz.ActionAPIKeyCreatorAct})
	t.Cleanup(authzstate.Reset)

	rec := consentPost(p, "owner-token", url.Values{"req": {consentTestReq}, "decision": {"allow"}, "preset": {"readwrite"}}, nil)
	if rec.Code != 200 {
		t.Fatalf("POST = %d", rec.Code)
	}
	if q := consentTarget(t, rec.Body.String()).Query(); q.Get("error") != "access_denied" || q.Has("code") {
		t.Errorf("query = %v", q)
	}
	if len(st.issued) != 0 {
		t.Error("a refused person got a code")
	}
	assertConsentAudit(t, p, "refused")
}

func TestConsentSecondPostIsExpired(t *testing.T) {
	t.Parallel()

	p, st, _ := newConsentRig(t)
	form := url.Values{"req": {consentTestReq}, "decision": {"allow"}, "preset": {"read"}}
	if rec := consentPost(p, "owner-token", form, nil); rec.Code != 200 {
		t.Fatalf("first POST = %d", rec.Code)
	}
	rec := consentPost(p, "owner-token", form, nil)
	if rec.Code < 400 || rec.Header().Get("Location") != "" || metaRefreshRx.MatchString(rec.Body.String()) {
		t.Errorf("second POST = %d, want an error page without a redirect", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "expired or was already used") || len(st.issued) != 1 {
		t.Errorf("second POST body or issued codes wrong (issued %d)", len(st.issued))
	}
}

func TestConsentPostNeedsCSRF(t *testing.T) {
	t.Parallel()

	p, st, _ := newConsentRig(t)
	rec := consentPost(p, "owner-token", url.Values{"req": {consentTestReq}, "decision": {"allow"}, "preset": {"read"}}, map[string]string{"X-CSRF-Token": ""})
	if rec.Code != http.StatusForbidden {
		t.Errorf("POST without a token = %d, want 403", rec.Code)
	}
	if st.consumed != 0 || len(st.issued) != 0 {
		t.Errorf("consumed %d, issued %d without a token", st.consumed, len(st.issued))
	}
}

func TestConsentIssueCodeError(t *testing.T) {
	t.Parallel()

	p, st, _ := newConsentRig(t)
	var logs bytes.Buffer
	p.a.deps.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	st.issueErr = errors.New("store down")
	rec := consentPost(p, "owner-token", url.Values{"req": {consentTestReq}, "decision": {"allow"}, "preset": {"read"}}, nil)
	if rec.Code != 200 {
		t.Fatalf("POST = %d", rec.Code)
	}
	if q := consentTarget(t, rec.Body.String()).Query(); q.Get("error") != "server_error" || q.Has("code") {
		t.Errorf("query = %v", q)
	}
	if !strings.Contains(logs.String(), "store down") || strings.Contains(logs.String(), "a b&c=é") || strings.Contains(logs.String(), "client.example") {
		t.Errorf("log = %q", logs.String())
	}
	assertConsentAudit(t, p, "error")
}

func TestConsentPostOff(t *testing.T) {
	t.Parallel()

	p, st, _ := newConsentRig(t)
	p.a.deps.MCPSignIn = &fakeMCPSignIn{}
	rec := consentPost(p, "owner-token", url.Values{"req": {consentTestReq}, "decision": {"allow"}, "preset": {"read"}}, nil)
	if rec.Code != http.StatusNotFound || st.consumed != 0 {
		t.Errorf("POST = %d, consumed %d, want 404 and 0", rec.Code, st.consumed)
	}
}

func TestConsentRefusesStoredRedirectWithoutOrigin(t *testing.T) {
	t.Parallel()

	const bad = "https://my_app.example/cb"
	p, st, c := newConsentRig(t)
	c.RedirectURIs = []string{bad}
	st.clients[c.ID] = c
	pend := st.pending[consentTestReq]
	pend.RedirectURI = bad
	st.pending[consentTestReq] = pend

	rec := p.do("GET", consentURL+"?req="+consentTestReq, "owner-token", nil, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Request not valid") {
		t.Fatalf("GET = %d, want the Request not valid page", rec.Code)
	}
	rec = consentPost(p, "owner-token", url.Values{"req": {consentTestReq}, "decision": {"allow"}, "preset": {"read"}}, nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Request not valid") {
		t.Fatalf("POST = %d, want the Request not valid page", rec.Code)
	}
	if len(st.issued) != 0 {
		t.Errorf("issued %d codes for a redirect with no origin", len(st.issued))
	}
	for _, e := range p.events {
		if e.Action == "mcp_oauth.consent" {
			t.Errorf("audited %+v for a request that was refused", e)
		}
	}
}

func TestSessionUserID(t *testing.T) {
	t.Parallel()

	id := uuid.New()
	if got, ok := sessionUserID(&CurrentUser{ID: id.String()}); !ok || got != id {
		t.Errorf("sessionUserID(uuid) = %v, %v", got, ok)
	}
	if _, ok := sessionUserID(&CurrentUser{ID: "not-a-uuid"}); ok {
		t.Error("sessionUserID accepted an id that is not a uuid")
	}
}

const (
	consentOwnerText = "Choose it only for an app you trust: its changes are made and logged as you, and publishing follows your role and the site's review rule."
	consentLimited   = "role, this app can create drafts and change your own content. Its changes are made and logged as you. It cannot publish or unpublish. Changes to live content wait for review, and without a review step they are refused."
	consentReadOnly  = "With the Read-only role, this app cannot create or change anything, so this choice gives it no more than Read only."
)

// The "Read and edit" card says what the signed-in role can do: roles that decide reviews keep
// the publishing line, the others read that the connection cannot publish or unpublish.
func TestMCPConsentRoleCopy(t *testing.T) {
	t.Parallel()

	droppedPowers := []string{"menus", "redirects", "terms, SEO", "may create and change"}
	decide := tcWant{want: []string{consentOwnerText}, bad: []string{"It cannot publish", consentReadOnly}}
	cases := []struct {
		role user.Role
		tcWant
	}{
		{user.RoleOwner, decide},
		{user.RoleEditor, decide},
		{user.RoleReviewer, decide},
		{user.RoleAuthor, tcWant{[]string{"With the Author " + consentLimited}, append([]string{consentOwnerText, consentReadOnly}, droppedPowers...)}},
		{user.RoleContributor, tcWant{[]string{"With the Contributor " + consentLimited}, append([]string{consentOwnerText, consentReadOnly}, droppedPowers...)}},
		{user.RoleReadOnly, tcWant{[]string{consentReadOnly}, []string{"create drafts", consentOwnerText}}},
	}
	p, _, _ := newConsentRig(t)
	users := p.a.deps.Users.(fakeUsers)
	ids := make([]uuid.UUID, len(cases))
	for i, tc := range cases {
		u := &user.User{ID: uuid.New(), Email: string(tc.role) + "@example.com", Role: tc.role}
		users[u.ID] = u
		ids[i] = u.ID
	}
	for i, tc := range cases {
		t.Run(string(tc.role), func(t *testing.T) {
			rec := p.do("GET", consentURL+"?req="+consentTestReq, p.freshToken(ids[i]), nil, nil)
			if rec.Code != 200 {
				t.Fatalf("GET = %d", rec.Code)
			}
			body := rec.Body.String()
			for _, w := range tc.want {
				if !strings.Contains(body, html.EscapeString(w)) {
					t.Errorf("page lacks %q", w)
				}
			}
			for _, b := range tc.bad {
				if strings.Contains(body, html.EscapeString(b)) {
					t.Errorf("page has %q", b)
				}
			}
			if vs := a11y.Check(body, a11y.Options{Page: true}); len(vs) > 0 {
				t.Errorf("a11y: %v", vs)
			}
		})
	}
}

// tcWant is the text a consent page must and must not carry.
type tcWant struct{ want, bad []string }

// When the decide question is denied, even the owner reads the limited text.
// Not parallel: it installs a process-wide authorizer.
func TestMCPConsentRoleCopyFailsClosed(t *testing.T) {
	p, _, _ := newConsentRig(t)
	authzstate.Set(denyAction{authz.ActionEntityReviewDecide})
	t.Cleanup(authzstate.Reset)

	rec := p.do("GET", consentURL+"?req="+consentTestReq, "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, html.EscapeString("With the Owner "+consentLimited)) || strings.Contains(body, html.EscapeString(consentOwnerText)) {
		t.Errorf("denied decide did not give the limited text:\n%s", body)
	}
}
