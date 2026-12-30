package admin

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/previewlink"
)

// Audit actions for shared draft preview links. The token is never recorded.
const (
	auditPreviewLinkCreate = "entity.preview_link_create"
	auditPreviewLinkRevoke = "entity.preview_link_revoke"
)

// PreviewLinkStore is previewlink.Store as the share page uses it. Nil in
// ContentDeps hides the page and every link to it.
type PreviewLinkStore interface {
	Create(ctx context.Context, entityID uuid.UUID, createdBy *uuid.UUID, name string, ttl time.Duration) (string, *previewlink.Link, error)
	List(ctx context.Context, entityID uuid.UUID) ([]previewlink.Link, error)
	Revoke(ctx context.Context, entityID, linkID uuid.UUID) (bool, error)
	RevokeCreated(ctx context.Context, entityID, createdBy uuid.UUID, name string) (int64, error)
}

// Share preview page text read by Go (the template words live in text_share.go).
var (
	msgShareHours          = i18n.AP("admin.share.hours", "{n} hours", "one", "{n} hour")
	msgShareDays           = i18n.AP("admin.share.days", "{n} days", "one", "{n} day")
	msgShareErrLifetime    = i18n.AM("admin.share.err_lifetime", "Pick how long the link works.")
	msgShareErrTooMany     = i18n.AP("admin.share.err_too_many", "This page already has {n} active links. Revoke one first.", "one", "This page already has {n} active link. Revoke one first.")
	msgShareCreateFail     = i18n.AM("admin.share.create_fail", "The link could not be created.")
	msgShareLinkNotFound   = i18n.AM("admin.share.link_not_found", "Link not found")
	msgShareLinkNotFoundBd = i18n.AM("admin.share.link_not_found_body", "That link does not exist or was deleted.")
	msgShareBack           = i18n.AM("admin.share.back", "Back to sharing")
	msgShareRevokeFail     = i18n.AM("admin.share.revoke_fail", "The link could not be revoked.")
	msgShareRevoked        = i18n.AM("admin.share.revoked", "The link no longer works.")
	msgSharePageNotFoundBd = i18n.AM("admin.share.page_not_found_body", "That page does not exist or was deleted.")
	msgShareLoadFail       = i18n.AM("admin.share.load_fail", "The links could not be loaded.")
	msgShareCaption        = i18n.AM("admin.share.caption", "Active preview links")
	msgShareColLink        = i18n.AM("admin.share.col_link", "Link")
	msgShareColBy          = i18n.AM("admin.share.col_by", "Made by")
	msgShareColUntil       = i18n.AM("admin.share.col_until", "Works until")
	msgShareEmptyTitle     = i18n.AM("admin.share.empty_title", "No active links")
	msgShareEmptyBody      = i18n.AM("admin.share.empty_body", "A link you make shows up here.")
	msgShareRowLabel       = i18n.AM("admin.share.row_label", "link ending {tail}")
	msgShareRevoke         = i18n.AM("admin.share.revoke", "Revoke")
	msgShareRevokeConfirm  = i18n.AM("admin.share.revoke_confirm", "Anyone using this link loses access straight away.")
	msgShareRevokeLink     = i18n.AM("admin.share.revoke_link", "Revoke link")
	msgShareTitle          = i18n.AM("admin.share.title", "Share a preview of {name}")
	msgShareJSONPublished  = i18n.AM("admin.share.json_published", "A published page has no draft preview.")
	msgShareJSONSignIn     = i18n.AM("admin.share.json_sign_in", "Sign in again to preview.")
	msgShareJSONOpenFail   = i18n.AM("admin.share.json_open_fail", "The preview could not be opened.")
	msgShareJSONTooMany    = i18n.AP("admin.share.json_too_many", "This page already has {n} active preview links. Revoke one under More {sep} Share preview.", "one", "This page already has {n} active preview link. Revoke one under More {sep} Share preview.")
)

// shareLifetimes are the lifetimes on offer, in display order. Unit is the
// plural id N is read with.
var shareLifetimes = []struct {
	Value string
	N     int
	Unit  string
	TTL   time.Duration
}{
	{"1h", 1, msgShareHours, time.Hour},
	{"1d", 1, msgShareDays, 24 * time.Hour},
	{"7d", 7, msgShareDays, 7 * 24 * time.Hour},
	{"30d", 30, msgShareDays, 30 * 24 * time.Hour},
}

// shareData feeds entities/share.
type shareData struct {
	Name      string
	Action    string
	Back      string
	Published bool
	PublicURL string
	Lifetimes []ui.RadioCardItem
	Error     string
	// NewLink is the full address of a link just made. It is shown once: only
	// its hash is stored.
	NewLink string
	Table   ui.Table
}

// shareHrefFor is the share page of an entity, "" when sharing is off for it
// (no store, or the entity is published or archived).
func (a *Admin) shareHrefFor(id, status string) string {
	if a.deps.Content.PreviewLinks == nil || status == string(entity.StatusPublished) || status == string(entity.StatusArchived) {
		return ""
	}
	return a.adminPath + "/entities/" + id + "/share"
}

func (a *Admin) handleShare(w http.ResponseWriter, r *http.Request) {
	e, _, ok := a.loadSharable(w, r)
	if !ok {
		return
	}
	a.renderShare(w, r, http.StatusOK, e, "1d", "", "")
}

func (a *Admin) handleShareCreate(w http.ResponseWriter, r *http.Request) {
	e, _, ok := a.loadSharable(w, r)
	if !ok {
		return
	}
	if e.Status == entity.StatusPublished {
		a.renderShare(w, r, http.StatusConflict, e, "1d", "", "")
		return
	}
	pick := r.PostFormValue("lifetime")
	ttl := time.Duration(0)
	for _, l := range shareLifetimes {
		if l.Value == pick {
			ttl = l.TTL
		}
	}
	if ttl == 0 {
		a.renderShare(w, r, http.StatusUnprocessableEntity, e, "1d", a.T(r, msgShareErrLifetime), "")
		return
	}
	name := ""
	if u := userFrom(r.Context()); u != nil {
		name = u.Name
	}
	tok, l, err := a.deps.Content.PreviewLinks.Create(r.Context(), e.ID, actorID(r), name, ttl)
	switch {
	case errors.Is(err, previewlink.ErrTooMany):
		a.renderShare(w, r, http.StatusUnprocessableEntity, e, pick, a.requestLocalizer(r).Plural(msgShareErrTooMany, previewlink.MaxActive), "")
		return
	case err != nil:
		a.serverErrorT(w, r, msgShareCreateFail, err)
		return
	}
	a.auditEntity(r, auditPreviewLinkCreate, e.ID, e, map[string]any{"link_id": l.ID.String(), "lifetime": pick})
	a.renderShare(w, r, http.StatusOK, e, pick, "", a.addressOrigin(r)+"/preview/"+tok)
}

// editorPreviewSuffix names the links the editor's Preview button makes, so they
// stay recognisable (and revocable) on the share page.
const editorPreviewSuffix = " (editor preview)"

// handlePreviewLink mints the editor Preview button's link: one hour, one live
// link per user and entity (the previous one is revoked). JSON: {"url": ...}.
func (a *Admin) handlePreviewLink(w http.ResponseWriter, r *http.Request) {
	e, _, ok := a.loadSharable(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if e.Status == entity.StatusPublished {
		jsonx.WriteJSON(w, http.StatusConflict, map[string]string{"error": a.T(r, msgShareJSONPublished), "code": "published"})
		return
	}
	u, actor := userFrom(r.Context()), actorID(r)
	if u == nil || actor == nil {
		jsonx.WriteJSON(w, http.StatusForbidden, map[string]string{"error": a.T(r, msgShareJSONSignIn)})
		return
	}
	fail := func(err error) {
		a.logger().Error("admin: editor preview link", "err", err)
		jsonx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": a.T(r, msgShareJSONOpenFail)})
	}
	name := u.Name + editorPreviewSuffix
	n, err := a.deps.Content.PreviewLinks.RevokeCreated(r.Context(), e.ID, *actor, name)
	if err != nil {
		fail(err)
		return
	}
	if n > 0 {
		a.auditEntity(r, auditPreviewLinkRevoke, e.ID, e, map[string]any{"source": "editor", "count": n})
	}
	tok, l, err := a.deps.Content.PreviewLinks.Create(r.Context(), e.ID, actor, name, previewlink.Min)
	switch {
	case errors.Is(err, previewlink.ErrTooMany):
		jsonx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": a.requestLocalizer(r).Plural(msgShareJSONTooMany, previewlink.MaxActive, i18n.A("sep", ">")), "code": "too_many"})
		return
	case err != nil:
		fail(err)
		return
	}
	a.auditEntity(r, auditPreviewLinkCreate, e.ID, e, map[string]any{"link_id": l.ID.String(), "lifetime": "1h", "source": "editor"})
	jsonx.WriteJSON(w, http.StatusOK, map[string]string{"url": a.addressOrigin(r) + "/preview/" + tok})
}

func (a *Admin) handleShareRevoke(w http.ResponseWriter, r *http.Request) {
	e, _, ok := a.loadEntity(w, r)
	if !ok || a.deps.Content.PreviewLinks == nil {
		return
	}
	link, good := uuidParam(r, "link")
	if !good {
		a.errorBackT(w, r, http.StatusNotFound, msgShareLinkNotFound, msgShareLinkNotFoundBd, a.adminPath+"/entities/"+e.ID.String()+"/share", msgShareBack)
		return
	}
	revoked, err := a.deps.Content.PreviewLinks.Revoke(r.Context(), e.ID, link)
	if err != nil {
		a.serverErrorT(w, r, msgShareRevokeFail, err)
		return
	}
	if revoked {
		a.auditEntity(r, auditPreviewLinkRevoke, e.ID, e, map[string]any{"link_id": link.String()})
		a.flashT(w, r, "success", msgShareRevoked)
	}
	Redirect(w, r, a.adminPath+"/entities/"+e.ID.String()+"/share")
}

// loadSharable is loadEntity for the share routes: 404 when sharing is not wired.
func (a *Admin) loadSharable(w http.ResponseWriter, r *http.Request) (*entity.Entity, *entity.EntitySchema, bool) {
	if a.deps.Content.PreviewLinks == nil {
		a.errorBackT(w, r, http.StatusNotFound, msgErrNotFound, msgSharePageNotFoundBd, a.adminPath+"/entities", msgEntitiesBack)
		return nil, nil, false
	}
	e, schema, ok := a.loadEntity(w, r)
	if ok && e.Status == entity.StatusArchived {
		a.errorBackT(w, r, http.StatusNotFound, msgErrNotFound, msgSharePageNotFoundBd, a.adminPath+"/entities", msgEntitiesBack)
		return nil, nil, false
	}
	return e, schema, ok
}

func (a *Admin) renderShare(w http.ResponseWriter, r *http.Request, status int, e *entity.Entity, pick, errMsg, newLink string) {
	ctx := r.Context()
	id := e.ID.String()
	base := a.adminPath + "/entities/" + id
	d := shareData{Name: e.Name, Action: base + "/share", Back: base, Error: errMsg, NewLink: newLink, Published: e.Status == entity.StatusPublished}
	if d.Published && a.deps.Content.PublicPath != nil {
		d.PublicURL = a.deps.Content.PublicPath(ctx, e)
	}
	tl := a.requestLocalizer(r)
	for _, l := range shareLifetimes {
		d.Lifetimes = append(d.Lifetimes, ui.RadioCardItem{Value: l.Value, Title: tl.Plural(l.Unit, l.N), Checked: l.Value == pick})
	}
	links, err := a.deps.Content.PreviewLinks.List(ctx, e.ID)
	if err != nil {
		a.serverErrorT(w, r, msgShareLoadFail, err)
		return
	}
	loc := a.siteLocation(ctx)
	t := ui.Table{
		ID: "preview-links", Caption: tl.T(msgShareCaption), BaseURL: base + "/share", CSRF: csrfToken(ctx),
		Columns: []ui.Col{{Key: "link", Label: tl.T(msgShareColLink)}, {Key: "by", Label: tl.T(msgShareColBy)}, {Key: "expires", Label: tl.T(msgShareColUntil)}},
		Empty:   ui.Empty{Icon: "link", Title: tl.T(msgShareEmptyTitle), Body: tl.T(msgShareEmptyBody)},
	}
	for _, l := range links {
		by := l.CreatedByName
		if by == "" {
			by = tl.T(msgHistoryUnknownUsr)
		}
		t.Rows = append(t.Rows, ui.Row{ID: l.ID.String(), Label: tl.T(msgShareRowLabel, i18n.A("tail", l.Tail)), Cells: []ui.Cell{
			{Text: "…" + l.Tail}, {Text: by}, {Text: fmtDateTime(l.ExpiresAt.In(loc))},
		}, Actions: []ui.Action{{Label: tl.T(msgShareRevoke), Post: base + "/share/" + l.ID.String() + "/revoke", Danger: true,
			Confirm: tl.T(msgShareRevokeConfirm), ConfirmLabel: tl.T(msgShareRevokeLink), Href: base + "/share"}}})
	}
	d.Table = t
	v := a.NewView(w, r, tl.T(msgShareTitle, i18n.A("name", e.Name)))
	v.Data = d
	v.Crumbs = a.entityCrumbs(tl, e.Name, id, Crumb{Label: tl.T(msgEntitiesSharePreview)})
	w.Header().Set("Cache-Control", "no-store")
	a.Render(w, r, status, "entities/share", v)
}
