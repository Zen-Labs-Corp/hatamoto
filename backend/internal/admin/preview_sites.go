package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/previewsite"
)

const (
	previewSitesRel = "/preview-sites"
	// The token and the password are never recorded.
	auditPreviewSiteCreate = "preview_site.create"
	auditPreviewSiteRevoke = "preview_site.revoke"
)

// PreviewSiteStore is previewsite.Store as the Preview sites page uses it. Nil
// in Deps answers 404 on its pages and hides the top-bar control.
type PreviewSiteStore interface {
	Create(ctx context.Context, in previewsite.CreateInput) (string, *previewsite.Site, error)
	List(ctx context.Context) ([]previewsite.Site, error)
	Revoke(ctx context.Context, id uuid.UUID) (bool, error)
}

// previewSiteLifetimes are the lifetimes on offer, in display order.
var previewSiteLifetimes = []struct{ Value, Label string }{
	{"1d", "1 day"}, {"7d", "7 days"}, {"30d", "30 days"},
}

// previewLifetimeItems are the lifetime radio cards with pick checked.
func previewLifetimeItems(pick string) []ui.RadioCardItem {
	var items []ui.RadioCardItem
	for _, l := range previewSiteLifetimes {
		items = append(items, ui.RadioCardItem{Value: l.Value, Title: l.Label, Checked: l.Value == pick})
	}
	return items
}

// previewSitesData feeds previewsites/list.
type previewSitesData struct {
	StaticHosting bool
	Action        string
	Actions       []ui.Button
	Lifetimes     []ui.RadioCardItem
	// Form values kept for a re-render after an error.
	Name          string
	IncludeDrafts bool
	AllowComments bool
	NameError     string
	Error         string
	Secret        *ui.Secret
	Table         ui.Table
}

// mountPreviewSites adds the Preview sites page. The routes are always
// registered; they answer 404 without a store.
func (a *Admin) mountPreviewSites(authed *httpx.Group) {
	g := authed.Group("", a.RequireCan(authz.ActionPreviewSiteManage))
	g.HandleFunc("GET "+previewSitesRel, a.handlePreviewSites)
	g.HandleFunc("POST "+previewSitesRel, a.handlePreviewSiteCreate)
	g.HandleFunc("POST "+previewSitesRel+"/{id}/revoke", a.handlePreviewSiteRevoke)
	a.mountPreviewPins(g)
}

func (a *Admin) previewSitesHref() string { return a.adminPath + previewSitesRel }

func (a *Admin) handlePreviewSites(w http.ResponseWriter, r *http.Request) {
	if !a.havePreviewSites(w, r) {
		return
	}
	a.renderPreviewSites(w, r, http.StatusOK, previewSitesData{IncludeDrafts: true, AllowComments: true}, "7d")
}

func (a *Admin) handlePreviewSiteCreate(w http.ResponseWriter, r *http.Request) {
	if !a.havePreviewSites(w, r) {
		return
	}
	pick := r.PostFormValue("lifetime")
	if pick == "" {
		pick = previewsite.DefaultLifetime
	}
	d := previewSitesData{Name: r.PostFormValue("name"), IncludeDrafts: r.PostFormValue("include_drafts") == "1", AllowComments: r.PostFormValue("allow_comments") == "1"}
	ttl, ok := previewsite.Lifetimes[pick]
	if !ok {
		d.Error = "Pick how long the link works."
		a.renderPreviewSites(w, r, http.StatusUnprocessableEntity, d, previewsite.DefaultLifetime)
		return
	}
	in := previewsite.CreateInput{Name: d.Name, Password: r.PostFormValue("password"), TTL: ttl, IncludeDrafts: d.IncludeDrafts, CreatedBy: actorID(r)}
	if u := userFrom(r.Context()); u != nil {
		in.CreatedByName = u.Email
		if u.Name != "" {
			in.CreatedByName = u.Name
		}
	}
	tok, site, err := a.deps.PreviewSites.Create(r.Context(), in)
	switch {
	case errors.Is(err, previewsite.ErrName):
		d.Error = "Enter a name of 1 to 120 characters."
		a.renderPreviewSites(w, r, http.StatusUnprocessableEntity, d, pick)
		return
	case errors.Is(err, previewsite.ErrTTL):
		d.Error = "Pick how long the link works."
		a.renderPreviewSites(w, r, http.StatusUnprocessableEntity, d, previewsite.DefaultLifetime)
		return
	case errors.Is(err, previewsite.ErrTooMany):
		d.Error = "Revoke an old preview site first."
		a.renderPreviewSites(w, r, http.StatusUnprocessableEntity, d, pick)
		return
	case err != nil:
		a.serverError(w, r, "The preview site could not be created", err)
		return
	}
	if !d.AllowComments && a.deps.PreviewPins != nil {
		if err := a.deps.PreviewPins.SetAllowComments(r.Context(), site.ID, false); err != nil {
			a.serverError(w, r, "The preview site could not be created", err)
			return
		}
	}
	a.audit(r, auditPreviewSiteCreate, site.ID.String(), map[string]any{
		"name": site.Name, "lifetime": pick, "password": site.HasPassword,
		"include_drafts": site.IncludeDrafts, "comments": d.AllowComments, "token_tail": site.TokenTail,
	})
	loc := a.siteLocation(r.Context())
	a.renderPreviewSites(w, r, http.StatusOK, previewSitesData{IncludeDrafts: true, AllowComments: true, Secret: &ui.Secret{
		Heading:     "Your preview link",
		Note:        "Anyone with the link can see drafts until " + fmtDateTime(site.ExpiresAt.In(loc)) + ".",
		Value:       a.addressOrigin(r) + "/preview/" + tok,
		DismissHref: a.previewSitesHref(),
	}}, previewsite.DefaultLifetime)
}

func (a *Admin) handlePreviewSiteRevoke(w http.ResponseWriter, r *http.Request) {
	if !a.havePreviewSites(w, r) {
		return
	}
	id, ok := uuidParam(r, "id")
	if !ok {
		a.notFound(w, r, "Preview site", a.previewSitesHref(), "Back to preview sites")
		return
	}
	revoked, err := a.deps.PreviewSites.Revoke(r.Context(), id)
	if err != nil {
		a.serverError(w, r, "The preview site could not be revoked", err)
		return
	}
	if revoked {
		a.audit(r, auditPreviewSiteRevoke, id.String(), nil)
		a.SetFlash(w, r, "success", "The preview site no longer works.")
	} else {
		a.SetFlash(w, r, "info", "That preview site had already ended.")
	}
	Redirect(w, r, a.previewSitesHref())
}

// havePreviewSites answers 404 when no store is wired.
func (a *Admin) havePreviewSites(w http.ResponseWriter, r *http.Request) bool {
	if a.deps.PreviewSites != nil {
		return true
	}
	a.notFound(w, r, "Page", a.adminPath+"/", "Back to the dashboard")
	return false
}

func (a *Admin) renderPreviewSites(w http.ResponseWriter, r *http.Request, status int, d previewSitesData, pick string) {
	ctx := r.Context()
	sites, err := a.deps.PreviewSites.List(ctx)
	if err != nil {
		a.serverError(w, r, "The preview sites could not be loaded", err)
		return
	}
	if a.deps.Hosting != nil {
		if hosting, err := a.deps.Hosting.View(ctx); err == nil {
			d.StaticHosting = hosting.Mode == HostingStatic
		}
	}
	d.Action = a.previewSitesHref()
	d.Actions = []ui.Button{{Label: "Share a preview site", Variant: "primary", Icon: "plus", Href: d.Action, Attrs: map[string]string{"data-hm-open": "preview-site-new"}}}
	d.Lifetimes = previewLifetimeItems(pick)
	loc := a.siteLocation(ctx)
	t := ui.Table{
		ID: "preview-sites", Caption: "Preview sites", BaseURL: d.Action, CSRF: csrfToken(ctx),
		Columns: []ui.Col{{Key: "name", Label: "Name"}, {Key: "by", Label: "Created by"}, {Key: "expires", Label: "Expires"}, {Key: "opens", Label: "Opens"}},
		Empty:   ui.Empty{Icon: "link", Title: "No preview sites", Body: "Share a preview site from the top bar."},
	}
	for _, s := range sites {
		by := s.CreatedByName
		if by == "" {
			by = "Unknown user"
		}
		var comments []ui.Action
		if a.deps.PreviewPins != nil {
			comments = []ui.Action{{Label: "Comments", Href: a.previewPinsHref(s.ID)}}
		}
		t.Rows = append(t.Rows, ui.Row{ID: s.ID.String(), Label: s.Name, Cells: []ui.Cell{
			{Text: s.Name}, {Text: by}, {Text: fmtDateTime(s.ExpiresAt.In(loc))}, {Text: strconv.Itoa(s.Opens)},
		}, Actions: append(comments, ui.Action{
			Label: "Revoke", Post: d.Action + "/" + s.ID.String() + "/revoke", Danger: true, Href: d.Action,
			Confirm:      "Revoke " + s.Name + "? Anyone with the link sees \"This preview has ended\".",
			ConfirmLabel: "Revoke",
		})})
	}
	d.Table = t
	v := a.NewView(w, r, "Preview sites")
	v.Data = d
	w.Header().Set("Cache-Control", "no-store")
	a.Render(w, r, status, "previewsites/list", v)
}
