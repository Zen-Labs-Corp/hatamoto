package admin

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/importundo"
)

// AuditImportUndo is the audit action of an import undo.
const AuditImportUndo = "import.undo"

// Undo states of a run the job page shows a card for.
const (
	undoReady   = "ready"
	undoPartial = "partial"
	undoNone    = "none"
	undoBroken  = "broken"
	undoDone    = "undone"
)

// The Undo card of the report page, the undo preview page and the undo replies.
var (
	msgImportUndoThis   = i18n.AM("admin.import.undo_this", "Undo this import")
	msgImportUndoFinish = i18n.AM("admin.import.undo_finish", "Finish undo")
	msgImportUndoNone   = i18n.AM("admin.import.undo_none", "This import ran before undo was available.")
	msgImportUndoBroken = i18n.AM("admin.import.undo_broken", "Undo is not available: this import could not record everything it changed.")
	msgImportUndoDone   = i18n.AM("admin.import.undo_done", "Undone")
	msgImportUndoDoneOn = i18n.AM("admin.import.undo_done_on", "Undone on {date}")

	msgImportUndoKindEntity        = i18n.AM("admin.import.undo_kind_entity", "Pages and posts")
	msgImportUndoKindMedia         = i18n.AM("admin.import.undo_kind_media", "Media files")
	msgImportUndoKindTerm          = i18n.AM("admin.import.undo_kind_term", "Categories and tags")
	msgImportUndoKindMenu          = i18n.AM("admin.import.undo_kind_menu", "Menus")
	msgImportUndoKindRedirect      = i18n.AM("admin.import.undo_kind_redirect", "Redirects")
	msgImportUndoKindSiteSetting   = i18n.AM("admin.import.undo_kind_site_setting", "Site settings")
	msgImportUndoKindThemeSettings = i18n.AM("admin.import.undo_kind_theme_settings", "Theme settings")
	msgImportUndoKindThemeActive   = i18n.AM("admin.import.undo_kind_theme_active", "Active theme")
	msgImportUndoKeep              = i18n.AM("admin.import.undo_keep", "Keep my edit")
	msgImportUndoIt                = i18n.AM("admin.import.undo_it", "Undo it")
	msgImportUndoStatDelete        = i18n.AM("admin.import.undo_stat_delete", "To delete")
	msgImportUndoStatRestore       = i18n.AM("admin.import.undo_stat_restore", "To restore")
	msgImportUndoStatEdited        = i18n.AM("admin.import.undo_stat_edited", "Edited since")
	msgImportUndoBlocked           = i18n.AM("admin.import.undo_blocked", "Cannot be undone")
	msgImportUndoLocationsTitle    = i18n.AM("admin.import.undo_locations_title", "Menu locations given back")
	// The location and the menu are strconv.Quote'd, as %q printed them.
	msgImportUndoLocation = i18n.AM("admin.import.undo_location", "The {location} menu location goes back to the menu {menu}.")
	msgImportUndoStays    = i18n.AM("admin.import.undo_stays", "Items the import found already on the site stay as they are ({n}).")
	msgImportUndoTitle    = i18n.AM("admin.import.undo_title", "Undo import")

	msgImportUndoNothing       = i18n.AM("admin.import.undo_nothing", "Nothing to undo")
	msgImportUndoAlready       = i18n.AM("admin.import.undo_already", "This import was already undone.")
	msgImportUndoBusy          = i18n.AM("admin.import.undo_busy", "An undo of this import is running. Wait for it to finish.")
	msgImportUndoRunning       = i18n.AM("admin.import.undo_running", "The import is still running. Wait for it to finish.")
	msgImportUndoUnavailable   = i18n.AM("admin.import.undo_unavailable", "Undo is not available on this site.")
	msgImportUndoPreviewFail   = i18n.AM("admin.import.undo_preview_fail", "The undo preview could not be built.")
	msgImportBadRequest        = i18n.AM("admin.import.bad_request", "Bad request")
	msgImportFormUnreadable    = i18n.AM("admin.import.form_unreadable", "The form could not be read.")
	msgImportUndoChoose        = i18n.AM("admin.import.undo_choose", "Choose from the list")
	msgImportUndoChoiceUnknown = i18n.AM("admin.import.undo_choice_unknown", "One of the choices is not an item this undo asks about. Open the preview again.")
	msgImportUndoBackPreview   = i18n.AM("admin.import.undo_back_preview", "Back to the preview")
	msgImportUndoFail          = i18n.AM("admin.import.undo_fail", "The import could not be undone.")
	msgImportUndoFlashDone     = i18n.AM("admin.import.undo_flash_done", "Import undone.")
	msgImportUndoFlashPartial  = i18n.AM("admin.import.undo_flash_partial", "Part of the import could not be undone. Open the job to finish.")
)

// importUndoCard is the Undo card of the job page.
type importUndoCard struct {
	// State is the run's undo state.
	State string
	// Href opens the undo preview; empty when no undo is offered.
	Href string
	// Label is the text of the link button.
	Label string
	// Note says why undo is not offered, or when it ran.
	Note string
}

// undoCard builds the card for a finished run, its words in l; the zero card hides it.
func (a *Admin) undoCard(l i18n.Localizer, run *importjob.Run) importUndoCard {
	if a.deps.ImportUndo == nil {
		return importUndoCard{}
	}
	c := importUndoCard{State: run.Undo.State}
	switch run.Undo.State {
	case undoReady:
		c.Href, c.Label = a.runURL(run.ID)+"/undo", l.T(msgImportUndoThis)
	case undoPartial:
		c.Href, c.Label = a.runURL(run.ID)+"/undo", l.T(msgImportUndoFinish)
	case undoNone:
		c.Note = l.T(msgImportUndoNone)
	case undoBroken:
		c.Note = l.T(msgImportUndoBroken)
	case undoDone:
		c.Note = l.T(msgImportUndoDone)
		if run.Undo.At != nil {
			c.Note = l.T(msgImportUndoDoneOn, i18n.A("date", fmtDateTime(run.Undo.At.UTC())))
		}
	default:
		return importUndoCard{}
	}
	return c
}

// undoKindLabel names a ledger kind for the page (catalog ids).
var undoKindLabel = map[string]string{
	"entity": msgImportUndoKindEntity, "media": msgImportUndoKindMedia, "term": msgImportUndoKindTerm, "menu": msgImportUndoKindMenu,
	"redirect": msgImportUndoKindRedirect, "site_setting": msgImportUndoKindSiteSetting, "theme_settings": msgImportUndoKindThemeSettings,
	"theme_active": msgImportUndoKindThemeActive,
}

// undoKind is the name of ledger kind k in l; "" for a kind it does not know.
func undoKind(l i18n.Localizer, k string) string {
	if id := undoKindLabel[k]; id != "" {
		return l.T(id)
	}
	return ""
}

// undoKindOrder is the order the kinds are listed in.
var undoKindOrder = []string{"entity", "media", "term", "menu", "redirect", "site_setting", "theme_settings", "theme_active"}

// undoCountRow is one kind of the counts table.
type undoCountRow struct {
	Kind            string
	Delete, Restore int
}

// undoEditedReason is the reason importundo gives most rows asked about.
const undoEditedReason = "edited since the import"

// undoAsk is a row edited since the import: keep it or undo it.
type undoAsk struct {
	Label, Kind, Reason string
	// ID is the id of the choice group; Options are Keep (the default) and Undo.
	ID      string
	Options []ui.Option
}

// undoField names the choice of the plan row at index i. Each row has its own radio group, so a
// browser keeps one pick per row.
func undoField(i int) string { return "undo-" + strconv.Itoa(i) }

// undoBlocked is a row undo cannot handle.
type undoBlocked struct{ Label, Kind, Reason string }

// importUndoData is the data of the undo preview page.
type importUndoData struct {
	Run       *importjob.Run
	Plan      *importundo.Plan
	Stats     []ui.Stat
	Counts    []undoCountRow
	Ask       []undoAsk
	Blocked   []undoBlocked
	NotUndone []string
	// Locations lists the menu locations the import took that undo gives back.
	Locations      []string
	LocationsTitle string
	Post           string
	Back           string
	Finish         bool
}

// undoRefusal answers the sentinels of Preview and Apply; it reports whether err was one.
func (a *Admin) undoRefusal(w http.ResponseWriter, r *http.Request, id uuid.UUID, err error) bool {
	var msg string
	switch {
	case errors.Is(err, importundo.ErrNoLedger):
		msg = msgImportUndoNone
	case errors.Is(err, importundo.ErrBroken):
		msg = msgImportUndoBroken
	case errors.Is(err, importundo.ErrUndone):
		msg = msgImportUndoAlready
	case errors.Is(err, importundo.ErrBusy):
		msg = msgImportUndoBusy
	case errors.Is(err, importundo.ErrRunning):
		msg = msgImportUndoRunning
	default:
		return false
	}
	a.errorBackT(w, r, http.StatusConflict, msgImportUndoNothing, msg, a.runURL(id), msgImportBackImport)
	return true
}

// undoPlan loads the run and its undo plan; it answers the error page itself.
func (a *Admin) undoPlan(w http.ResponseWriter, r *http.Request) (*importjob.Run, *importundo.Plan, bool) {
	if a.deps.ImportUndo == nil {
		a.errorT(w, r, http.StatusNotFound, msgErrNotFoundShort, msgImportUndoUnavailable)
		return nil, nil, false
	}
	_, run, ok := a.loadRun(w, r)
	if !ok {
		return nil, nil, false
	}
	var user uuid.UUID
	if u := userFrom(r.Context()); u != nil {
		user, _ = uuid.Parse(u.ID)
	}
	plan, err := a.deps.ImportUndo.Preview(r.Context(), run.ID, user, a.can(r.Context(), authz.ActionThemeManage))
	if err != nil {
		if !a.undoRefusal(w, r, run.ID, err) {
			a.serverErrorT(w, r, msgImportUndoPreviewFail, err)
		}
		return nil, nil, false
	}
	return run, plan, true
}

func (a *Admin) handleImportUndoForm(w http.ResponseWriter, r *http.Request) {
	run, plan, ok := a.undoPlan(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	d := importUndoData{Run: run, Plan: plan, Post: a.runURL(run.ID) + "/undo", Back: a.runURL(run.ID), Finish: plan.State == undoPartial}
	var del, restore, ask, blocked int
	for _, k := range undoKindOrder {
		c := plan.Counts[k]
		del, restore = del+c[importundo.Delete], restore+c[importundo.Restore]
		if c[importundo.Delete] > 0 || c[importundo.Restore] > 0 {
			d.Counts = append(d.Counts, undoCountRow{Kind: undoKind(l, k), Delete: c[importundo.Delete], Restore: c[importundo.Restore]})
		}
	}
	stays := 0
	for i, row := range plan.Rows {
		if loc := row.TakenLocation(); loc != "" && row.Do == importundo.Restore {
			d.Locations = append(d.Locations, l.T(msgImportUndoLocation, i18n.A("location", strconv.Quote(loc)), i18n.A("menu", strconv.Quote(row.Label))))
		}
		switch row.Do {
		case importundo.Ask:
			ask++
			if row.Reason == undoEditedReason {
				row.Reason = "" // the card says it once; only other reasons are shown per row
			}
			d.Ask = append(d.Ask, undoAsk{Label: row.Label, Kind: undoKind(l, row.Kind), Reason: row.Reason, ID: undoField(i),
				Options: []ui.Option{{Value: "", Label: l.T(msgImportUndoKeep), Selected: true}, {Value: row.Key(), Label: l.T(msgImportUndoIt)}}})
		case importundo.Blocked:
			blocked++
			d.Blocked = append(d.Blocked, undoBlocked{Label: row.Label, Kind: undoKind(l, row.Kind), Reason: row.Reason})
		case importundo.Stays:
			stays++
		}
	}
	d.Stats = []ui.Stat{{Label: l.T(msgImportUndoStatDelete), Value: fmtNum(int64(del))}, {Label: l.T(msgImportUndoStatRestore), Value: fmtNum(int64(restore))},
		{Label: l.T(msgImportUndoStatEdited), Value: fmtNum(int64(ask))}, {Label: l.T(msgImportUndoBlocked), Value: fmtNum(int64(blocked))}}
	d.LocationsTitle = l.T(msgImportUndoLocationsTitle)
	d.NotUndone = plan.NotUndone
	if stays > 0 {
		d.NotUndone = append(slices.Clone(d.NotUndone), l.T(msgImportUndoStays, i18n.A("n", strconv.Itoa(stays))))
	}
	title := l.T(msgImportUndoTitle)
	if d.Finish {
		title = l.T(msgImportUndoFinish)
	}
	v := a.NewView(w, r, title)
	v.Width = "narrow"
	v.Data = d
	a.Render(w, r, http.StatusOK, "import/undo", v)
}

func (a *Admin) handleImportUndo(w http.ResponseWriter, r *http.Request) {
	run, plan, ok := a.undoPlan(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		a.errorT(w, r, http.StatusBadRequest, msgImportBadRequest, msgImportFormUnreadable)
		return
	}
	var chosen []string
	for i, row := range plan.Rows {
		if row.Do != importundo.Ask {
			continue
		}
		k := r.PostForm.Get(undoField(i))
		if k == "" {
			continue // "Keep my edit"
		}
		chosen = append(chosen, k)
		if k != row.Key() {
			a.errorBackT(w, r, http.StatusUnprocessableEntity, msgImportUndoChoose, msgImportUndoChoiceUnknown, a.runURL(run.ID)+"/undo", msgImportUndoBackPreview)
			return
		}
	}
	var user uuid.UUID
	if u := userFrom(r.Context()); u != nil {
		user, _ = uuid.Parse(u.ID)
	}
	res, err := a.deps.ImportUndo.Apply(r.Context(), importundo.Request{Run: run.ID, User: user, Undo: chosen,
		CanTheme: a.can(r.Context(), authz.ActionThemeManage)})
	if err != nil {
		if !a.undoRefusal(w, r, run.ID, err) {
			a.serverErrorT(w, r, msgImportUndoFail, err)
		}
		return
	}
	a.audit(r, AuditImportUndo, "import_run:"+run.ID.String(), map[string]any{"run": run.ID.String(),
		"deleted": res.Deleted, "restored": res.Restored, "kept": res.Kept, "blocked": res.Blocked, "failed": res.Failed})
	a.invalidate(r.Context())
	if res.State == undoDone {
		a.flashT(w, r, "success", msgImportUndoFlashDone)
	} else {
		a.flashT(w, r, "error", msgImportUndoFlashPartial)
	}
	http.Redirect(w, r, a.runURL(run.ID), http.StatusSeeOther)
}
