package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/user"
)

const consentPath = "/oauth/consent"

// ConsentPath is the consent page under the admin address; the public authorize page links to it.
const ConsentPath = consentPath

// MCPConsentStore is the part of mcpoauth.Store the consent page uses.
type MCPConsentStore interface {
	GetPending(ctx context.Context, id string) (mcpoauth.Pending, error)
	ConsumePending(ctx context.Context, id string) (mcpoauth.Pending, error)
	GetClient(ctx context.Context, id uuid.UUID) (mcpoauth.Client, error)
	IssueCode(ctx context.Context, in mcpoauth.CodeInput) (string, error)
}

// consentData is the consent page.
type consentData struct {
	Req, ClientName, ReturnsTo, PersonName, RoleLabel string
	Requested                                         []string // from the request, only scopes a preset knows
	Presets                                           []ui.RadioCardItem
	Refused                                           bool // the person may not connect MCP clients (apikey.creator.act)
}

func (a *Admin) mountMCPConsent(account *httpx.Group) {
	account.HandleFunc("GET "+consentPath, a.handleConsent)
	account.HandleFunc("POST "+consentPath, a.handleConsentPost)
}

// consentOn reports whether the consent page is served: store wired, public address set and
// the sign-in switch on.
func (a *Admin) consentOn(ctx context.Context) bool {
	d := a.deps
	return d.MCPConsent != nil && d.MCPIssuer != "" && d.MCPSignIn != nil && d.MCPSignIn.Enabled(ctx)
}

func (a *Admin) consentNotFound(w http.ResponseWriter, r *http.Request) {
	a.Error(w, r, http.StatusNotFound, "Page not found", "That address does not exist in the admin.")
}

// loadConsent reads (or, with consume, spends) the pending request and its client, and checks
// that the stored redirect is still registered and the resource is this site's. On any failure
// it renders an error page, never a redirect, and reports false.
func (a *Admin) loadConsent(w http.ResponseWriter, r *http.Request, req string, consume bool) (mcpoauth.Pending, mcpoauth.Client, bool) {
	ctx := r.Context()
	back, label := a.adminPath+"/", "Back to the admin"
	fail := func(status int, heading, msg string) (mcpoauth.Pending, mcpoauth.Client, bool) {
		a.ErrorBack(w, r, status, heading, msg, back, label)
		return mcpoauth.Pending{}, mcpoauth.Client{}, false
	}
	get := a.deps.MCPConsent.GetPending
	if consume {
		get = a.deps.MCPConsent.ConsumePending
	}
	p, err := get(ctx, req)
	if errors.Is(err, mcpoauth.ErrNotFound) {
		return fail(http.StatusBadRequest, "Request expired", "This sign-in request has expired or was already used. Start again from your MCP client.")
	}
	if err != nil {
		a.logger().Error("mcp consent load request", "err", err)
		return fail(http.StatusInternalServerError, "Something went wrong", "The sign-in request could not be read.")
	}
	c, err := a.deps.MCPConsent.GetClient(ctx, p.ClientID)
	if errors.Is(err, mcpoauth.ErrNotFound) {
		return fail(http.StatusBadRequest, "App not found", "This app is no longer registered.")
	}
	if err != nil {
		a.logger().Error("mcp consent load client", "err", err)
		return fail(http.StatusInternalServerError, "Something went wrong", "The sign-in request could not be read.")
	}
	if !mcpoauth.MatchRedirect(c.RedirectURIs, p.RedirectURI) || p.Resource != mcpoauth.Resource(a.deps.MCPIssuer) ||
		mcpoauth.RedirectOrigin(p.RedirectURI) == "" {
		return fail(http.StatusBadRequest, "Request not valid", "This sign-in request does not match the app's registration. Start again from your MCP client.")
	}
	return p, c, true
}

func (a *Admin) handleConsent(w http.ResponseWriter, r *http.Request) {
	if !a.consentOn(r.Context()) {
		a.consentNotFound(w, r)
		return
	}
	req := r.URL.Query().Get("req")
	p, c, ok := a.loadConsent(w, r, req, false)
	if !ok {
		return
	}
	cu := userFrom(r.Context())
	d := consentData{
		Req: req, ClientName: c.Name, ReturnsTo: mcpoauth.RedirectOrigin(p.RedirectURI),
		PersonName: personName(cu), RoleLabel: user.Role(cu.Role).Label(),
		Refused: !a.can(r.Context(), authz.ActionAPIKeyCreatorAct),
	}
	for _, s := range strings.Fields(p.Scope) {
		if mcpoauth.AllowedScope(s) && !slices.Contains(d.Requested, s) {
			d.Requested = append(d.Requested, s)
		}
	}
	if !d.Refused {
		d.Presets = []ui.RadioCardItem{
			consentPreset("read", "Read only", "Look at content, media, SEO and comments. It cannot change anything.", mcpoauth.PresetRead, cu.Role, true),
			consentPreset("readwrite", "Read and edit", a.readWriteText(r.Context(), d.RoleLabel), mcpoauth.PresetReadWrite, cu.Role, false),
		}
	}
	v := a.NewView(w, r, "Connect "+c.Name)
	v.Data = d
	a.Render(w, r, http.StatusOK, "oauth/consent", v)
}

// personName is the name shown for the signed-in person: the name, or the email when none is set.
func personName(u *CurrentUser) string {
	if u.Name != "" {
		return u.Name
	}
	return u.Email
}

// readWriteText is the "Read and edit" card text for the signed-in person. A person who may
// not decide reviews gets a sign-in connection that cannot publish, unpublish or change live
// content directly (ADR 0021 decision 1), so the card says so. Asked as the person; a deny or
// an error gives the limited text.
func (a *Admin) readWriteText(ctx context.Context, roleLabel string) string {
	const trust = "Choose it only for an app you trust: its changes are made and logged as you"
	switch {
	case a.can(ctx, authz.ActionEntityReviewDecide):
		return "Everything in Read only, and it may create and change content, media, menus, redirects, terms, SEO and comments. " + trust + ", and publishing follows your role and the site's review rule."
	case a.can(ctx, authz.ActionEntityCreate):
		return "With the " + roleLabel + " role, this app can create drafts and change your own content. Its changes are made and logged as you. It cannot publish or unpublish. Changes to live content wait for review, and without a review step they are refused."
	default:
		return "With the " + roleLabel + " role, this app cannot create or change anything, so this choice gives it no more than Read only."
	}
}

// consentPreset is one radio card: the preset's description and, when the person's role clamps
// it, the scopes the role leaves out.
func consentPreset(value, title, desc string, preset []auth.APIKeyScope, role string, checked bool) ui.RadioCardItem {
	kept := mcpoauth.LiveScopes(scopeStrings(preset), role)
	var left []string
	for _, s := range preset {
		if !slices.Contains(kept, s) {
			left = append(left, string(s))
		}
	}
	if len(left) > 0 {
		desc += " Your role leaves out: " + strings.Join(left, ", ") + "."
	}
	return ui.RadioCardItem{Value: value, Title: title, Description: desc, Checked: checked}
}

func scopeStrings(in []auth.APIKeyScope) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = string(s)
	}
	return out
}

// consentReturn is the page that hands the person back to the MCP client.
type consentReturn struct {
	ClientName, Target string
	Allowed            bool
}

// sessionUserID parses the session user's id; a code is never issued for an id that is not a uuid.
func sessionUserID(cu *CurrentUser) (uuid.UUID, bool) {
	uid, err := uuid.Parse(cu.ID)
	return uid, err == nil
}

// presetScopes maps a posted preset value to its scopes.
func presetScopes(v string) ([]auth.APIKeyScope, bool) {
	switch v {
	case "read":
		return mcpoauth.PresetRead, true
	case "readwrite":
		return mcpoauth.PresetReadWrite, true
	}
	return nil, false
}

// handleConsentPost spends the pending request and answers the client: a code when the person
// allows, an error otherwise. Only req, decision and preset are read from the form; everything
// else comes from the stored request and the session. The answer is a 200 page (the admin
// content security policy does not allow a form to leave the site, and there is no Location).
func (a *Admin) handleConsentPost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !a.consentOn(ctx) {
		a.consentNotFound(w, r)
		return
	}
	_ = r.ParseForm() // a malformed body leaves the form empty: the request is unknown
	p, c, ok := a.loadConsent(w, r, r.PostFormValue("req"), true)
	if !ok {
		return
	}
	cu := userFrom(ctx)
	params := url.Values{"state": {p.State}, "iss": {a.deps.MCPIssuer}}
	decision := "denied"
	var granted []string
	switch {
	case !a.can(ctx, authz.ActionAPIKeyCreatorAct):
		params.Set("error", "access_denied")
		decision = "refused"
	case r.PostFormValue("decision") != "allow":
		params.Set("error", "access_denied")
	default:
		preset, known := presetScopes(r.PostFormValue("preset"))
		scopes := mcpoauth.LiveScopes(scopeStrings(preset), cu.Role)
		switch {
		case !known:
			params.Set("error", "invalid_request")
		case len(scopes) == 0:
			params.Set("error", "access_denied")
		default:
			uid, ok := sessionUserID(cu)
			if !ok {
				a.logger().Error("mcp consent session user id is not a uuid")
				params.Set("error", "server_error")
				decision = "error"
				break
			}
			granted = scopeStrings(scopes)
			code, err := a.deps.MCPConsent.IssueCode(ctx, mcpoauth.CodeInput{
				ClientID: c.ID, UserID: uid, RedirectURI: p.RedirectURI,
				CodeChallenge: p.CodeChallenge, Resource: p.Resource, Scopes: granted,
			})
			if err != nil {
				a.logger().Error("mcp consent issue code", "err", err)
				params.Set("error", "server_error")
				decision = "error"
				granted = nil
			} else {
				params.Set("code", code)
				decision = "allowed"
			}
		}
	}
	a.audit(r, "mcp_oauth.consent", c.ID.String(), map[string]any{
		"client": c.Name, "client_id": c.ID.String(), "decision": decision, "scopes": granted,
	})
	target, err := mcpoauth.RedirectWith(p.RedirectURI, params)
	if err != nil {
		a.ErrorBack(w, r, http.StatusBadRequest, "Request not valid", "The app's return address cannot be used.", a.adminPath+"/", "Back to the admin")
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	v := a.NewView(w, r, "Returning to "+c.Name)
	v.ContinueTo = target
	v.Data = consentReturn{ClientName: c.Name, Target: target, Allowed: decision == "allowed"}
	a.Render(w, r, http.StatusOK, "oauth/return", v)
}
