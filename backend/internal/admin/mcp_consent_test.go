package admin

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/authzstate"
	"hatamoto.dev/core/internal/mcpoauth"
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
		"read:entities", "write:entities",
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
