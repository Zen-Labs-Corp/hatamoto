package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/previewpin"
)

const (
	auditPreviewPinResolve = "preview_pin.resolve"
	auditPreviewPinReopen  = "preview_pin.reopen"

	previewPinExcerptRunes = 140
	previewPinStatusOpen   = "open"
	previewPinStatusDone   = "resolved"
)

// PreviewPinStore is previewpin.Store as the comments page uses it. Nil in
// Deps answers 404 on the page and hides the Comments row action.
type PreviewPinStore interface {
	List(ctx context.Context, siteID uuid.UUID, resolved bool) ([]previewpin.Pin, error)
	Counts(ctx context.Context, siteID uuid.UUID) (open, resolved int, err error)
	Resolve(ctx context.Context, siteID, pinID, by uuid.UUID) (bool, error)
	Reopen(ctx context.Context, siteID, pinID uuid.UUID) (bool, error)
	Site(ctx context.Context, siteID uuid.UUID) (name string, active bool, expires time.Time, err error)
	SetAllowComments(ctx context.Context, siteID uuid.UUID, on bool) error
}

// mountPreviewPins registers the comments page inside the preview-site group,
// which already requires the preview-site permission.
func (a *Admin) mountPreviewPins(g *httpx.Group) {
	g.HandleFunc("GET "+previewSitesRel+"/{id}/comments", a.handlePreviewPins)
	g.HandleFunc("POST "+previewSitesRel+"/{id}/comments/{pin}/resolve", a.handlePreviewPinResolve)
	g.HandleFunc("POST "+previewSitesRel+"/{id}/comments/{pin}/reopen", a.handlePreviewPinReopen)
}

// previewPinsData feeds previewsites/comments.
type previewPinsData struct {
	Description string
	Status      string
	Table       ui.Table
	Results     ui.Table
}

func (a *Admin) previewPinsHref(site uuid.UUID) string {
	return a.previewSitesHref() + "/" + site.String() + "/comments"
}

func (a *Admin) handlePreviewPins(w http.ResponseWriter, r *http.Request) {
	site, ok := uuidParam(r, "id")
	if !ok || a.deps.PreviewPins == nil {
		a.notFound(w, r, "Page", a.previewSitesHref(), "Back to preview sites")
		return
	}
	ctx := r.Context()
	name, _, _, err := a.deps.PreviewPins.Site(ctx, site)
	if errors.Is(err, previewpin.ErrNotFound) {
		a.notFound(w, r, "Preview site", a.previewSitesHref(), "Back to preview sites")
		return
	}
	if err != nil {
		a.serverError(w, r, "The comments could not be loaded", err)
		return
	}
	status := previewPinStatusOpen
	if r.URL.Query().Get("status") == previewPinStatusDone {
		status = previewPinStatusDone
	}
	nOpen, nDone, err := a.deps.PreviewPins.Counts(ctx, site)
	if err != nil {
		a.serverError(w, r, "The comments could not be loaded", err)
		return
	}
	pins, err := a.deps.PreviewPins.List(ctx, site, status == previewPinStatusDone)
	if err != nil {
		a.serverError(w, r, "The comments could not be loaded", err)
		return
	}

	base := a.previewPinsHref(site)
	seg := &ui.Segmented{Mode: "radio", Label: "Show", Name: "status", Items: []ui.SegmentedItem{
		{Label: "Open", Value: previewPinStatusOpen, Pressed: status == previewPinStatusOpen, Count: strconv.Itoa(nOpen), CountID: "preview-pins-seg-open-n"},
		{Label: "Resolved", Value: previewPinStatusDone, Pressed: status == previewPinStatusDone, Count: strconv.Itoa(nDone), CountID: "preview-pins-seg-resolved-n"},
	}}
	empty := ui.Empty{Icon: "inbox", Title: "No open comments", Body: "Comments your visitors pin on the preview show here."}
	if status == previewPinStatusDone {
		empty = ui.Empty{Icon: "inbox", Title: "No resolved comments", Body: "Resolved comments show here."}
	}
	t := ui.Table{
		ID: "preview-pins", Caption: "Comments on " + name, BaseURL: base, CSRF: csrfToken(ctx), Wrap: true,
		Columns: []ui.Col{
			{Key: "seq", Label: "#"}, {Key: "page", Label: "Page"}, {Key: "comment", Label: "Comment", Role: "title"},
			{Key: "by", Label: "By"}, {Key: "when", Label: "When"},
		},
		Segmented: seg, ListBar: true, Live: true, Target: "preview-pins-results", Empty: empty,
	}
	loc := a.siteLocation(ctx)
	now := time.Now()
	for _, p := range pins {
		action := ui.Action{Label: "Resolve", Post: base + "/" + p.ID.String() + "/resolve", Fields: map[string]string{"status": status}}
		if status == previewPinStatusDone {
			action = ui.Action{Label: "Reopen", Post: base + "/" + p.ID.String() + "/reopen", Fields: map[string]string{"status": status}}
		}
		t.Rows = append(t.Rows, ui.Row{ID: p.ID.String(), Label: "comment " + strconv.Itoa(p.Seq), Cells: []ui.Cell{
			{Text: strconv.Itoa(p.Seq)},
			{Text: p.PagePath},
			{Text: previewPinExcerpt(p.Body)},
			{Text: p.Name},
			{Text: relTime(now, p.CreatedAt), Title: fmtDateTime(p.CreatedAt.In(loc)), Nowrap: true},
		}, Actions: []ui.Action{
			{Label: "Open at pin", Href: "/-/preview/open?pin=" + url.QueryEscape(p.ID.String()), NewTab: true},
			action,
		}})
	}
	d := previewPinsData{Description: strconv.Itoa(nOpen) + " open, " + strconv.Itoa(nDone) + " resolved.", Table: t}
	d.Status = strconv.Itoa(len(pins)) + " " + plural(len(pins), "comment", "comments") + " shown"
	d.Results = t
	d.Results.Segmented = nil

	v := a.NewView(w, r, "Comments on "+name)
	v.Crumbs = crumbList("Preview sites", a.previewSitesHref(), "Comments")
	v.Data = d
	w.Header().Set("Cache-Control", "no-store")
	a.Render(w, r, http.StatusOK, "previewsites/comments", v)
}

func (a *Admin) handlePreviewPinResolve(w http.ResponseWriter, r *http.Request) {
	a.previewPinFlip(w, r, true)
}

func (a *Admin) handlePreviewPinReopen(w http.ResponseWriter, r *http.Request) {
	a.previewPinFlip(w, r, false)
}

// previewPinFlip resolves or reopens one pin and goes back to the list the
// action came from.
func (a *Admin) previewPinFlip(w http.ResponseWriter, r *http.Request, resolve bool) {
	site, ok1 := uuidParam(r, "id")
	pin, ok2 := uuidParam(r, "pin")
	if !ok1 || !ok2 || a.deps.PreviewPins == nil {
		a.notFound(w, r, "Page", a.previewSitesHref(), "Back to preview sites")
		return
	}
	var (
		changed bool
		err     error
		action  = auditPreviewPinReopen
		done    = "The comment is open again."
		already = "That comment was already open."
	)
	if resolve {
		action, done, already = auditPreviewPinResolve, "The comment is resolved.", "That comment was already resolved."
		by := actorID(r)
		if by == nil {
			a.notFound(w, r, "Page", a.previewSitesHref(), "Back to preview sites")
			return
		}
		changed, err = a.deps.PreviewPins.Resolve(r.Context(), site, pin, *by)
	} else {
		changed, err = a.deps.PreviewPins.Reopen(r.Context(), site, pin)
	}
	if err != nil {
		a.serverError(w, r, "The comment could not be changed", err)
		return
	}
	if changed {
		a.audit(r, action, pin.String(), map[string]any{"site_id": site.String()})
		a.SetFlash(w, r, "success", done)
	} else {
		a.SetFlash(w, r, "info", already)
	}
	target := a.previewPinsHref(site)
	if strings.TrimSpace(r.PostFormValue("status")) == previewPinStatusDone {
		target += "?status=" + previewPinStatusDone
	}
	Redirect(w, r, target)
}

// previewPinExcerpt is the first previewPinExcerptRunes characters of a body on one line.
func previewPinExcerpt(body string) string {
	s := strings.Join(strings.Fields(body), " ")
	if rs := []rune(s); len(rs) > previewPinExcerptRunes {
		return string(rs[:previewPinExcerptRunes]) + "…"
	}
	return s
}
