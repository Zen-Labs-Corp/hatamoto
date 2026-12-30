package admin

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// Versions tab text. The Go-read ids are here; ids only a template reads are in text_versions.go.
var (
	msgVersionsLoadFail       = i18n.AM("admin.versions.load_fail", "The versions could not be loaded.")
	msgVersionsBackDetails    = i18n.AM("admin.versions.back_details", "Back to details")
	msgVersionsBackEditor     = i18n.AM("admin.versions.back_editor", "Back to editor")
	msgVersionsTitle          = i18n.AM("admin.versions.title", "Versions of {name}")
	msgVersionsColVersion     = i18n.AM("admin.versions.col_version", "Version")
	msgVersionsColSaved       = i18n.AM("admin.versions.col_saved", "Saved")
	msgVersionsColSummary     = i18n.AM("admin.versions.col_summary", "Summary")
	msgVersionsEmptyTitle     = i18n.AM("admin.versions.empty_title", "No earlier versions")
	msgVersionsEmptyBody      = i18n.AM("admin.versions.empty_body", "A version is kept each time the content changes.")
	msgVersionsCurrent        = i18n.AM("admin.versions.current", "Current")
	msgVersionsLiveContent    = i18n.AM("admin.versions.live_content", "Live content")
	msgVersionsCreated        = i18n.AM("admin.versions.created", "Created")
	msgVersionsEarlier        = i18n.AM("admin.versions.earlier", "Earlier")
	msgVersionsLive           = i18n.AM("admin.versions.live", "Live")
	msgVersionsCompareCurrent = i18n.AM("admin.versions.compare_current", "Compare with current")
	msgVersionsRestore        = i18n.AM("admin.versions.restore", "Restore")
	msgVersionsRestoreVersion = i18n.AM("admin.versions.restore_version", "Restore version")
	msgVersionsRestoreConfirm = i18n.AM("admin.versions.restore_confirm", "The content becomes version {version} again. The current content is kept as a new version, so nothing is lost.")
	msgVersionsTracker        = i18n.AM("admin.versions.tracker", "Versions, oldest first")
	msgVersionsTip            = i18n.AM("admin.versions.tip", "v{version}, {date}")
	msgVersionsTipSummary     = i18n.AM("admin.versions.tip_summary", "v{version}, {date}: {summary}")
	msgVersionsTipCurrent     = i18n.AM("admin.versions.tip_current", "v{version}, {date}: current")
	msgVersionsLabel          = i18n.AM("admin.versions.label", "v{version}")
	msgVersionsLabelCurrent   = i18n.AM("admin.versions.label_current", "v{version} (current)")
	msgVersionsRowCurrent     = i18n.AM("admin.versions.row_current", "current version")
	msgVersionsRowVersion     = i18n.AM("admin.versions.row_version", "version {version}")
	msgVersionsRuleKeep       = i18n.AP("admin.versions.rule_keep", "Keeps the last {n} draft versions of each item.", "one", "Keeps the last {n} draft versions of each item.")
	msgVersionsRuleForever    = i18n.AM("admin.versions.rule_forever", "Versions that were live are kept forever.")
	msgVersionsRuleYears      = i18n.AP("admin.versions.rule_years", "Versions that were live are kept for {n} years.", "one", "Versions that were live are kept for {n} year.")

	// Compare screen and version view.
	msgVersionsNotFound    = i18n.AM("admin.versions.not_found", "Version not found")
	msgVersionsGoneOne     = i18n.AM("admin.versions.gone_one", "One of those versions no longer exists.")
	msgVersionsGone        = i18n.AM("admin.versions.gone", "That version no longer exists.")
	msgVersionsBack        = i18n.AM("admin.versions.back", "Back to versions")
	msgVersionsRestoreThis = i18n.AM("admin.versions.restore_this", "Restore this version")
	msgVersionsCompareHead = i18n.AM("admin.versions.compare_title", "Compare {from} and {to}")
	msgVersionsNotExist    = i18n.AM("admin.versions.not_exist", "That version does not exist.")
	msgVersionsViewTitle   = i18n.AM("admin.versions.version_title", "Version {label} of {name}")
	msgVersionsCompare     = i18n.AM("admin.versions.compare", "Compare")

	// Restore flows.
	msgVersionsRestoreQ        = i18n.AM("admin.versions.restore_q", "Restore version {version} of “{name}”?")
	msgVersionsRestoreBody     = i18n.AM("admin.versions.restore_body", "The content becomes this version again. The current content is kept as a new version, so nothing is lost.")
	msgVersionsRestoreConflict = i18n.AM("admin.versions.restore_conflict", "This entry was changed while you were restoring, so nothing was restored. Check the current version and restore again.")
	msgVersionsRestoreUnfit    = i18n.AM("admin.versions.restore_unfit", "That version no longer fits this entity type's fields, so it cannot be restored.")
	msgVersionsRestoreLayout   = i18n.AM("admin.versions.restore_layout", "That version's page layout is invalid, so it cannot be restored.")
	msgVersionsRestoreFail     = i18n.AM("admin.versions.restore_fail", "The version could not be restored.")
	msgVersionsRestored        = i18n.AM("admin.versions.restored", "Restored version {version}.")
)

type versionsData struct {
	Name, ID string
	Tabs     []ui.Tab
	Table    ui.Table
	Actions  []ui.Button
	History  ui.Tracker
	Compare  struct {
		Options  []ui.Option
		Options2 []ui.Option
	}
	Count int
	// Rule states what the daily prune keeps; SettingsHref is set for owners,
	// who can change it.
	Rule, SettingsHref string
}

const versionLimit = 100

func (a *Admin) handleVersions(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	c := a.deps.Content
	vs, err := c.Entities.ListVersions(r.Context(), e.ID, versionLimit)
	if err != nil {
		a.serverErrorT(w, r, msgVersionsLoadFail, err)
		return
	}
	loc := a.siteLocation(r.Context())
	id := e.ID.String()
	keep := entity.VersionKeepDefault
	var years *int
	if a.deps.VersionRetention != nil {
		if n, err := a.deps.VersionRetention.Keep(r.Context()); err == nil {
			keep = n
		}
		if y, err := a.deps.VersionRetention.HistoryYears(r.Context()); err == nil {
			years = y
		}
	}
	names := map[uuid.UUID]string{}
	who := func(u *uuid.UUID) string {
		if u == nil {
			return "—"
		}
		if n, ok := names[*u]; ok {
			return n
		}
		n := l.T(msgHistoryUnknownUsr)
		if a.deps.Users != nil {
			if usr, err := a.deps.Users.GetByID(r.Context(), *u); err == nil {
				n = displayName(usr)
			}
		}
		names[*u] = n
		return n
	}
	back := ui.Button{Label: l.T(msgVersionsBackDetails), Href: a.adminPath + "/entities/" + id}
	if usesVisualEditor(sc, e) {
		back = ui.Button{Label: l.T(msgVersionsBackEditor), Href: a.adminPath + "/entities/" + id + "/edit"}
	}
	d := versionsData{Name: e.Name, ID: id, Tabs: a.entityTabsFor(r.Context(), e, "versions"), Count: len(vs), Actions: []ui.Button{back},
		Rule: versionsRule(l, keep, years)}
	if a.can(r.Context(), authz.ActionSettingsManage) && a.deps.VersionRetention != nil {
		d.SettingsHref = a.adminPath + versionRetentionPath
	}
	t := ui.Table{
		ID: "versions", Caption: l.T(msgVersionsTitle, i18n.A("name", e.Name)), BaseURL: a.adminPath + "/entities/" + id + "/versions", CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "version", Label: l.T(msgVersionsColVersion)}, {Key: "saved", Label: l.T(msgVersionsColSaved)}, {Key: "by", Label: l.T(msgHistoryColBy)}, {Key: "summary", Label: l.T(msgVersionsColSummary)}},
		Empty:   ui.Empty{Icon: "file-text", Title: l.T(msgVersionsEmptyTitle), Body: l.T(msgVersionsEmptyBody)},
	}
	t.Rows = append(t.Rows, ui.Row{ID: "current", Label: l.T(msgVersionsRowCurrent), Cells: []ui.Cell{
		{Text: versionLabel(l, e.Version, false), Tag: &ui.Badge{Label: l.T(msgVersionsCurrent), Kind: "success"}}, {Text: fmtDateTime(e.UpdatedAt.In(loc))}, {Text: who(e.UpdatedBy)}, {Text: l.T(msgVersionsLiveContent)},
	}})
	d.Compare.Options = append(d.Compare.Options, ui.Option{Value: "0", Label: versionLabel(l, e.Version, true)})
	d.Compare.Options2 = append(d.Compare.Options2, ui.Option{Value: "0", Label: versionLabel(l, e.Version, true)})
	for i, v := range vs {
		vn := strconv.Itoa(v.Version)
		summary := ""
		if v.ChangeSummary != nil {
			summary = *v.ChangeSummary
		}
		if v.Version == 1 {
			summary = l.T(msgVersionsCreated) // the snapshot of the content as first saved
		}
		tag := &ui.Badge{Label: l.T(msgVersionsEarlier), Kind: "neutral"}
		if v.LiveAt != nil && time.Since(*v.LiveAt) < entity.VersionLiveWindow {
			tag = &ui.Badge{Label: l.T(msgVersionsLive), Kind: "success"}
		}
		t.Rows = append(t.Rows, ui.Row{ID: "v" + vn, Label: l.T(msgVersionsRowVersion, i18n.A("version", vn)), Cells: []ui.Cell{
			{Text: versionLabel(l, v.Version, false), Tag: tag}, {Text: fmtDateTime(v.CreatedAt.In(loc))}, {Text: who(v.ChangedBy)}, {Text: summary},
		}, Actions: []ui.Action{
			{Label: l.T(msgCommonView), Href: a.adminPath + "/entities/" + id + "/versions/" + vn},
			{Label: l.T(msgVersionsCompareCurrent), Href: a.adminPath + "/entities/" + id + "/versions/compare?from=" + vn + "&to=0"},
			{Label: l.T(msgVersionsRestore), Href: a.adminPath + "/entities/" + id + "/versions/" + vn + "/restore", Post: a.adminPath + "/entities/" + id + "/versions/" + vn + "/restore",
				Confirm: restoreConfirm(l, v.Version), ConfirmLabel: l.T(msgVersionsRestoreVersion)},
		}})
		sel := i == 0
		d.Compare.Options = append(d.Compare.Options, ui.Option{Value: vn, Label: versionLabel(l, v.Version, false), Selected: sel})
		d.Compare.Options2 = append(d.Compare.Options2, ui.Option{Value: vn, Label: versionLabel(l, v.Version, false)})
	}
	d.Table = t
	d.History = versionHistory(l, e, vs, loc)
	v := a.NewView(w, r, l.T(msgVersionsTitle, i18n.A("name", e.Name)))
	v.Data = d
	v.Crumbs = a.entityCrumbs(l, e.Name, id, Crumb{Label: l.T(msgEntitiesTabVersions)})
	a.Render(w, r, http.StatusOK, "entities/versions", v)
}

func restoreConfirm(l i18n.Localizer, n int) string {
	return l.T(msgVersionsRestoreConfirm, i18n.A("version", strconv.Itoa(n)))
}

// versionLabel is "v3", or "v3 (current)" for the live content.
func versionLabel(l i18n.Localizer, n int, current bool) string {
	if current {
		return l.T(msgVersionsLabelCurrent, i18n.A("version", strconv.Itoa(n)))
	}
	return l.T(msgVersionsLabel, i18n.A("version", strconv.Itoa(n)))
}

// restoreButton is a page header action that asks (the same words as the row menu) before it restores.
func (a *Admin) restoreButton(l i18n.Localizer, id string, n int, label string) ui.Button {
	href := a.adminPath + "/entities/" + id + "/versions/" + strconv.Itoa(n) + "/restore"
	return ui.Button{Label: label, Href: href, Attrs: map[string]string{
		"data-hm-confirm": restoreConfirm(l, n), "data-hm-confirm-label": l.T(msgVersionsRestoreVersion), "data-hm-post": href,
	}}
}

// versionHistory is the tracker strip above the table: one block per version, oldest on the
// left, the current content last.
func versionHistory(l i18n.Localizer, e *entity.Entity, vs []*entity.EntityVersion, loc *time.Location) ui.Tracker {
	t := ui.Tracker{Label: l.T(msgVersionsTracker), Legend: []ui.TrackerKey{{Kind: "success", Label: l.T(msgVersionsCurrent)}, {Kind: "info", Label: l.T(msgVersionsEarlier)}}}
	for i := len(vs) - 1; i >= 0; i-- {
		v := vs[i]
		tip := l.T(msgVersionsTip, i18n.A("version", strconv.Itoa(v.Version)), i18n.A("date", fmtDate(v.CreatedAt.In(loc))))
		if v.ChangeSummary != nil && *v.ChangeSummary != "" {
			tip = l.T(msgVersionsTipSummary, i18n.A("version", strconv.Itoa(v.Version)), i18n.A("date", fmtDate(v.CreatedAt.In(loc))), i18n.A("summary", *v.ChangeSummary))
		}
		t.Blocks = append(t.Blocks, ui.TrackerBlock{Kind: "info", Tip: tip})
	}
	t.Blocks = append(t.Blocks, ui.TrackerBlock{Kind: "success", Tip: l.T(msgVersionsTipCurrent, i18n.A("version", strconv.Itoa(e.Version)), i18n.A("date", fmtDate(e.UpdatedAt.In(loc))))})
	return t
}

// diffRow is one changed attribute in a version comparison.
type diffRow struct {
	Path, Kind, Left, Right string // Kind: changed | added | removed
}

// OpID and BadgeKind are the Change column's Badge, the same words and tones as the layout table.
func (d diffRow) OpID() string      { return opID(d.Kind) }
func (d diffRow) BadgeKind() string { return opBadge(d.Kind) }

type compareData struct {
	Name, ID, FromLabel, ToLabel string
	Tabs                         []ui.Tab
	Rows                         []diffRow
	Same                         int
	Identical                    bool
	Layout                       *layoutView // builder pages: the per-node table
	Actions                      []ui.Button
}

// flatten turns a decoded JSON value into dotted-path leaves ("faqs.0.q").
func flatten(prefix string, v any, out map[string]string) {
	switch x := v.(type) {
	case map[string]any:
		if len(x) == 0 && prefix != "" {
			out[prefix] = "{}"
		}
		for k, c := range x {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			flatten(p, c, out)
		}
	case []any:
		if len(x) == 0 {
			out[prefix] = "[]"
		}
		for i, c := range x {
			flatten(prefix+"."+strconv.Itoa(i), c, out)
		}
	case string:
		out[prefix] = x
	case nil:
		out[prefix] = "null"
	default:
		b, _ := jsonx.Marshal(x)
		out[prefix] = string(b)
	}
}

// diffAttributes compares two attribute documents leaf by leaf; changed rows
// are returned in path order, same counts the untouched leaves.
func diffAttributes(left, right jsontext.Value) (rows []diffRow, same int) {
	var l, r any
	_ = jsonx.Unmarshal(left, &l, jsonx.Stored)
	_ = jsonx.Unmarshal(right, &r, jsonx.Stored)
	lf, rf := map[string]string{}, map[string]string{}
	flatten("", l, lf)
	flatten("", r, rf)
	seen := map[string]bool{}
	var paths []string
	for p := range lf {
		seen[p] = true
		paths = append(paths, p)
	}
	for p := range rf {
		if !seen[p] {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	for _, p := range paths {
		lv, lok := lf[p]
		rv, rok := rf[p]
		switch {
		case lok && rok && lv == rv:
			same++
		case lok && rok:
			rows = append(rows, diffRow{p, "changed", clipValue(lv), clipValue(rv)})
		case lok:
			rows = append(rows, diffRow{p, "removed", clipValue(lv), ""})
		default:
			rows = append(rows, diffRow{p, "added", "", clipValue(rv)})
		}
	}
	return rows, same
}

func clipValue(s string) string {
	r := []rune(s)
	if len(r) > 600 {
		return string(r[:600]) + "…"
	}
	return s
}

// versionAttrs returns the attributes of version n (0 is the current one).
func (a *Admin) versionAttrs(r *http.Request, e *entity.Entity, n int) (jsontext.Value, string, bool) {
	l := a.requestLocalizer(r)
	if n == 0 || n == e.Version {
		return e.Attributes, versionLabel(l, e.Version, true), true
	}
	v, err := a.deps.Content.Entities.GetVersion(r.Context(), e.ID, n)
	if err != nil {
		return nil, "", false
	}
	return v.Attributes, versionLabel(l, n, false), true
}

func (a *Admin) handleVersionCompare(w http.ResponseWriter, r *http.Request) {
	e, _, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	from, _ := strconv.Atoi(r.URL.Query().Get("from"))
	to, _ := strconv.Atoi(r.URL.Query().Get("to"))
	la, ll, ok1 := a.versionAttrs(r, e, from)
	ra, rl, ok2 := a.versionAttrs(r, e, to)
	id := e.ID.String()
	l := a.requestLocalizer(r)
	if !ok1 || !ok2 {
		a.errorBackT(w, r, http.StatusNotFound, msgVersionsNotFound, msgVersionsGoneOne, a.adminPath+"/entities/"+id+"/versions", msgVersionsBack)
		return
	}
	rows, same := diffAttributes(la, ra)
	layout := a.layoutView(r, e, la, ra, from, to)
	if layout != nil && layout.Diffed {
		rows = dropPrefixes(rows, "page_doc", "page_sections")
	}
	actions := []ui.Button{{Label: l.T(msgVersionsBack), Href: a.adminPath + "/entities/" + id + "/versions"}}
	if from > 0 && from != e.Version { // restoring the current content is a no-op
		actions = append(actions, a.restoreButton(l, id, from, l.T(msgVersionsRestoreThis)))
	}
	v := a.NewView(w, r, l.T(msgVersionsCompareHead, i18n.A("from", ll), i18n.A("to", rl)))
	v.Data = compareData{Name: e.Name, ID: id, FromLabel: ll, ToLabel: rl, Tabs: a.entityTabsFor(r.Context(), e, "versions"), Rows: rows, Same: same, Identical: len(rows) == 0 && (layout == nil || len(layout.Rows) == 0), Layout: layout, Actions: actions}
	v.Crumbs = a.entityCrumbs(l, e.Name, id, Crumb{Label: l.T(msgEntitiesTabVersions), Href: a.adminPath + "/entities/" + id + "/versions"}, Crumb{Label: l.T(msgVersionsCompare)})
	a.Render(w, r, http.StatusOK, "entities/compare", v)
}

func (a *Admin) versionTarget(w http.ResponseWriter, r *http.Request) (*entity.Entity, int, bool) {
	e, _, ok := a.loadEntity(w, r)
	if !ok {
		return nil, 0, false
	}
	n, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || n < 1 {
		a.errorBackT(w, r, http.StatusNotFound, msgVersionsNotFound, msgVersionsNotExist, a.adminPath+"/entities/"+e.ID.String()+"/versions", msgVersionsBack)
		return nil, 0, false
	}
	return e, n, true
}

func (a *Admin) handleVersionRestoreConfirm(w http.ResponseWriter, r *http.Request) {
	e, n, ok := a.versionTarget(w, r)
	if !ok {
		return
	}
	id := e.ID.String()
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{
		Title: l.T(msgVersionsRestoreQ, i18n.A("version", strconv.Itoa(n)), i18n.A("name", e.Name)), Message: l.T(msgVersionsRestoreBody),
		Post: a.adminPath + "/entities/" + id + "/versions/" + strconv.Itoa(n) + "/restore", Label: l.T(msgVersionsRestoreVersion), Back: a.adminPath + "/entities/" + id + "/versions",
	})
}

func (a *Admin) handleVersionRestore(w http.ResponseWriter, r *http.Request) {
	e, n, ok := a.versionTarget(w, r)
	if !ok {
		return
	}
	id := e.ID.String()
	restored, err := a.deps.Content.Entities.RestoreVersion(r.Context(), e.ID, actorID(r), n)
	if err != nil {
		if a.sentForReview(w, r, e, err) { // staged: nothing was restored, so nothing is audited
			return
		}
		if a.refuseNotAllowed(w, r, err) {
			return
		}
		switch {
		case isReviewRefusal(err):
			a.SetFlash(w, r, "error", sentence(entityErrorText(a.requestLocalizer(r), err)))
			Redirect(w, r, a.adminPath+"/entities/"+id+"/versions")
		case errors.Is(err, entity.ErrVersionConflict):
			a.flashT(w, r, "error", msgVersionsRestoreConflict)
			Redirect(w, r, a.adminPath+"/entities/"+id+"/versions")
		case errors.Is(err, entity.ErrVersionNotFound):
			a.errorBackT(w, r, http.StatusNotFound, msgVersionsNotFound, msgVersionsGone, a.adminPath+"/entities/"+id+"/versions", msgVersionsBack)
		case errors.Is(err, entity.ErrValidationFailed) || errors.Is(err, entity.ErrRestoreInvalid):
			a.flashT(w, r, "error", msgVersionsRestoreUnfit)
			Redirect(w, r, a.adminPath+"/entities/"+id+"/versions")
		case errors.Is(err, entity.ErrInvalidDoc):
			a.flashT(w, r, "error", msgVersionsRestoreLayout)
			Redirect(w, r, a.adminPath+"/entities/"+id+"/versions")
		default:
			a.serverErrorT(w, r, msgVersionsRestoreFail, err)
		}
		return
	}
	detail := map[string]any{"version": n}
	if restored.TookOwnership {
		detail["took_ownership"] = true
	}
	a.auditEntity(r, auditEntityRestoreVersion, e.ID, e, detail)
	a.flashT(w, r, "success", msgVersionsRestored, i18n.A("version", strconv.Itoa(n)))
	Redirect(w, r, a.adminPath+"/entities/"+id)
}

type versionViewData struct {
	Name, ID, Label string
	N               int
	Tabs            []ui.Tab
	Fields          []diffRow // Left holds the value
	Actions         []ui.Button
}

// handleVersionView shows one version's content read-only.
func (a *Admin) handleVersionView(w http.ResponseWriter, r *http.Request) {
	e, n, ok := a.versionTarget(w, r)
	if !ok {
		return
	}
	attrs, label, found := a.versionAttrs(r, e, n)
	id := e.ID.String()
	l := a.requestLocalizer(r)
	if !found {
		a.errorBackT(w, r, http.StatusNotFound, msgVersionsNotFound, msgVersionsGone, a.adminPath+"/entities/"+id+"/versions", msgVersionsBack)
		return
	}
	var doc any
	_ = jsonx.Unmarshal(attrs, &doc, jsonx.StoredLoose)
	flat := map[string]string{}
	flatten("", doc, flat)
	d := versionViewData{Name: e.Name, ID: id, Label: label, N: n, Tabs: a.entityTabsFor(r.Context(), e, "versions"), Actions: []ui.Button{
		{Label: l.T(msgVersionsBack), Href: a.adminPath + "/entities/" + id + "/versions"},
		{Label: l.T(msgVersionsCompareCurrent), Href: a.adminPath + fmt.Sprintf("/entities/%s/versions/compare?from=%d&to=0", id, n)},
	}}
	paths := make([]string, 0, len(flat))
	for p := range flat {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		d.Fields = append(d.Fields, diffRow{Path: p, Left: clipValue(flat[p])})
	}
	v := a.NewView(w, r, l.T(msgVersionsViewTitle, i18n.A("label", label), i18n.A("name", e.Name)))
	v.Data = d
	v.Crumbs = a.entityCrumbs(l, e.Name, id, Crumb{Label: l.T(msgEntitiesTabVersions), Href: a.adminPath + "/entities/" + id + "/versions"}, Crumb{Label: label})
	a.Render(w, r, http.StatusOK, "entities/version", v)
}

// entityCrumbs is the top bar trail of an entity sub-page: Content, the
// entity itself, then tail.
func (a *Admin) entityCrumbs(l i18n.Localizer, name, id string, tail ...Crumb) []Crumb {
	return append([]Crumb{{Label: l.T(msgNavContent), Href: a.adminPath + "/entities"}, {Label: name, Href: a.adminPath + "/entities/" + id}}, tail...)
}

// versionsRule states what the daily prune keeps: the last keep versions of an
// item, and every version that was live for as long as published history is kept.
func versionsRule(l i18n.Localizer, keep int, years *int) string {
	live := l.T(msgVersionsRuleForever)
	if years != nil {
		live = l.Plural(msgVersionsRuleYears, *years)
	}
	return l.Plural(msgVersionsRuleKeep, keep) + " " + live
}
