package admin

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// Admin text of the grouped Branch page.
var (
	msgBranchGroupPages     = i18n.AM("admin.branch.group_pages", "Pages ({n})")
	msgBranchGroupMenus     = i18n.AM("admin.branch.group_menus", "Menus ({n})")
	msgBranchGroupTerms     = i18n.AM("admin.branch.group_terms", "Terms ({n})")
	msgBranchGroupRedirects = i18n.AM("admin.branch.group_redirects", "Redirects ({n})")
	msgBranchGroupMedia     = i18n.AM("admin.branch.group_media", "Media ({n})")
	msgBranchGroupTheme     = i18n.AM("admin.branch.group_theme_settings", "Theme settings ({n})")
	msgBranchGroupSite      = i18n.AM("admin.branch.group_site_settings", "Site settings ({n})")
	msgBranchNoteNewURL     = i18n.AM("admin.branch.note_new_url", "New, URL {path}")
	msgBranchNoteNew        = i18n.AM("admin.branch.note_new", "New")
	msgBranchConfGone       = i18n.AM("admin.branch.conflict_gone", "Deleted on live")
	msgBranchConfURL        = i18n.AM("admin.branch.conflict_url", "URL taken on live")
	msgBranchConfURLAt      = i18n.AM("admin.branch.conflict_url_at", "URL {path} taken on live")
	msgBranchConfType       = i18n.AM("admin.branch.conflict_type", "Content type changed on live")
	msgBranchConfChanged    = i18n.AM("admin.branch.conflict_changed", "Changed on live")
	msgBranchConfSince      = i18n.AM("admin.branch.conflict_since", "Changed on live since {date}")
	msgBranchMergeBlocked   = i18n.AP("admin.branch.merge_blocked", "Resolve {n} conflicts first", "one", "Resolve {n} conflict first")
	msgBranchMergeLabel     = i18n.AM("admin.branch.merge", "Merge into live")
	msgBranchMergeLater     = i18n.AM("admin.branch.merge_later", "Merging comes in the next release")
	msgBranchAlsoPages      = i18n.AP("admin.branch.also_pages", "This change also changes {n} pages.", "one", "This change also changes {n} page.")
	msgBranchAlsoEvery      = i18n.AM("admin.branch.also_every", "It also shows on every page through: {list}.")
	msgBranchUnchanged      = i18n.AP("admin.branch.diff_unchanged", "{n} unchanged fields are not shown.", "one", "{n} unchanged field is not shown.")
	msgBranchSavedBy        = i18n.AM("admin.branch.saved_by", "Saved by {name}, {when}")
	msgBranchSaved          = i18n.AM("admin.branch.saved", "Saved {when}")
	msgBranchTakeConfirm    = i18n.AM("admin.branch.take_live_confirm", "The branch change to {label} is lost. Live stays as it is.")

	// Text only the Branch page templates read.
	_ = i18n.AM("admin.branch.group_empty", "No changes of this type.")
	_ = i18n.AM("admin.branch.no_items", "Nothing has been saved on this branch yet.")
	_ = i18n.AM("admin.branch.col_field", "Field")
	_ = i18n.AM("admin.branch.col_change", "Change")
	_ = i18n.AM("admin.branch.col_live", "Live")
	_ = i18n.AM("admin.branch.col_branch", "Branch")
	_ = i18n.AM("admin.branch.diff_caption", "Differences between live and the branch for {label}")
	_ = i18n.AM("admin.branch.diff_same", "No field differs from live.")
	_ = i18n.AM("admin.branch.menu_live_tree", "Live menu")
	_ = i18n.AM("admin.branch.menu_branch_tree", "Branch menu")
	_ = i18n.AM("admin.branch.also_show_all", "Show all pages")
	_ = i18n.AM("admin.branch.keep_branch", "Keep branch")
	_ = i18n.AM("admin.branch.take_live", "Take live")
	_ = i18n.AM("admin.branch.take_live_label", "Take live")
	_ = i18n.AM("admin.branch.keep_unavailable", "Keep branch is not possible here. Edit the item or take live.")
	_ = i18n.AM("admin.branch.conflict_no_rights", "You may not change this item. Ask someone who can.")
	_ = i18n.AM("admin.branch.edit_item", "Edit")
	_ = i18n.AM("admin.branch.open_item", "Open")
	_ = i18n.AM("admin.branch.conflict_title", "Conflict with live")
	_ = i18n.AM("admin.branch.conflicts_summary", "Conflicts")
)

// branchKindOrder is the order of the groups on the Branch page.
var branchKindOrder = []changeset.Kind{changeset.KindEntity, changeset.KindMenu, changeset.KindTerm, changeset.KindRedirect,
	changeset.KindMedia, changeset.KindThemeSettings, changeset.KindSiteSettings}

// branchGroup is one kind of change on the Branch page.
type branchGroup struct {
	ID, Title string
	Count     int
	Items     []branchItemView
}

// branchItemView is one item: its diff, its conflict and the pages it also changes.
type branchItemView struct {
	ID    int64
	Label string
	Href  string
	Mark  *ui.Badge
	// Saved says who saved the item last and when.
	Saved string
	// Note is the line under the label, for example "New, URL /studio".
	Note string
	// Diff is nil on a closed branch, or when the live side could not be read.
	Diff     *branchDiff
	Conflict *branchConflictView
	Also     *usagePanel
	// AlsoLine is "This change also changes N pages."; AlsoPaths lists the first pages, AlsoMore the rest, and
	// EveryLine names the places that show the entry on every page. All are empty without an Also panel.
	AlsoLine, EveryLine string
	// SameLine says how many fields are equal on both sides and so not shown ("" when none).
	SameLine            string
	AlsoPaths, AlsoMore []string
	// Token is the item token the page showed, posted back by Keep branch and Take live.
	Token string
	// Open starts the item expanded; conflicts do.
	Open bool
}

// branchConflictView is the badge and the actions of a conflicting item.
type branchConflictView struct {
	// Label names the conflict, for example "Changed on live since 3 Dec 2026".
	Label string
	// CanKeep is false when keeping the branch version cannot work: the URL is taken or the live object is gone.
	CanKeep                bool
	KeepAction, TakeAction string
	// LiveToken is the live version the page compared; Keep branch posts it back.
	LiveToken string
	// CanAct is false when the person may not keep or drop the item; the page then shows no actions.
	CanAct bool
	// TakeConfirm is the text Take live asks the person to confirm.
	TakeConfirm string
	// EditHref is the item's editor ("" when there is none); EditSwitch means the session must switch to the branch first.
	EditHref   string
	EditSwitch bool
}

// branchMergeView is the disabled Merge into live button and its reason.
type branchMergeView struct{ Reason string }

// branchMerge is the Merge into live button of an open branch with the given number of conflicts.
func (a *Admin) branchMerge(r *http.Request, conflicts int) *branchMergeView {
	if conflicts > 0 {
		return &branchMergeView{Reason: a.requestLocalizer(r).Plural(msgBranchMergeBlocked, conflicts)}
	}
	return &branchMergeView{Reason: a.T(r, msgBranchMergeLater)}
}

// branchGroupTitle is the heading of the group of kind with n items.
func (a *Admin) branchGroupTitle(r *http.Request, kind changeset.Kind, n int) string {
	msg := msgBranchGroupPages
	switch kind {
	case changeset.KindMenu:
		msg = msgBranchGroupMenus
	case changeset.KindTerm:
		msg = msgBranchGroupTerms
	case changeset.KindRedirect:
		msg = msgBranchGroupRedirects
	case changeset.KindMedia:
		msg = msgBranchGroupMedia
	case changeset.KindThemeSettings:
		msg = msgBranchGroupTheme
	case changeset.KindSiteSettings:
		msg = msgBranchGroupSite
	}
	return a.T(r, msg, i18n.Arg{Name: "n", Value: strconv.Itoa(n)})
}

// branchPage builds the grouped changes of b with their diffs and, for an open branch, their conflicts. It also
// returns the number of items that conflict.
func (a *Admin) branchPage(r *http.Request, b *branch.Branch, items []changeset.BranchItem) (groups []branchGroup, conflicts int, err error) {
	open := b.Status == branch.StatusOpen
	byItem := map[int64]changeset.BranchConflict{}
	if open {
		list, err := a.deps.Branches.Conflicts(r.Context(), b.ID)
		if err != nil {
			return nil, 0, err
		}
		for _, c := range list {
			byItem[c.ItemID] = c
		}
	}
	views := map[changeset.Kind][]branchItemView{}
	for _, it := range items {
		v := a.buildItemView(r, b, it, open)
		if c, ok := byItem[it.ID]; ok {
			v.Conflict, v.Open = a.buildConflictView(r, b, it, c), true
		}
		views[it.Kind] = append(views[it.Kind], v)
	}
	for _, k := range branchKindOrder {
		n := len(views[k])
		groups = append(groups, branchGroup{ID: "branch-" + strings.ReplaceAll(string(k), "_", "-"), Title: a.branchGroupTitle(r, k, n), Count: n, Items: views[k]})
	}
	return groups, len(byItem), nil
}

// buildItemView builds the view of one item. A diff that cannot be read is left out and logged, so one broken item
// does not hide the rest of the page.
func (a *Admin) buildItemView(r *http.Request, b *branch.Branch, it changeset.BranchItem, open bool) branchItemView {
	v := branchItemView{ID: it.ID, Label: a.branchItemLabel(it), Token: it.Token(), Saved: a.savedLine(r, it)}
	mark := "changed"
	switch {
	case it.Op == changeset.OpDelete:
		mark = "deleted"
	case it.TargetID == "":
		mark = "new"
	}
	v.Mark = a.branchBadge(r, mark)
	if it.Op != changeset.OpDelete {
		v.Href = a.itemRoute(it)
	}
	if mark == "new" && it.Kind == changeset.KindEntity {
		v.Note = a.newEntryNote(r, it)
	}
	if !open {
		return v
	}
	d, err := a.branchDiff(r.Context(), it)
	if err != nil {
		a.logger().Warn("failed to compare a branch item with live", "branch", b.ID, "kind", string(it.Kind), "key", it.Key(), "err", err)
	}
	v.Diff = d
	if d != nil && d.Same > 0 && len(d.Rows) > 0 {
		v.SameLine = a.requestLocalizer(r).Plural(msgBranchUnchanged, d.Same)
	}
	if it.Kind == changeset.KindEntity && it.Op != changeset.OpDelete && it.TargetID != "" {
		a.setAlso(r, &v, a.alsoChanges(r, it))
	}
	return v
}

// savedLine says who saved an item last and when ("" when neither is known).
func (a *Admin) savedLine(r *http.Request, it changeset.BranchItem) string {
	if it.SavedAt.IsZero() {
		return ""
	}
	when := i18n.Arg{Name: "when", Value: it.SavedAt.In(a.siteLocation(r.Context())).Format("2 Jan 2006 15:04")}
	if who := a.savedBy(r, it); who != "" {
		return a.T(r, msgBranchSavedBy, i18n.Arg{Name: "name", Value: who}, when)
	}
	return a.T(r, msgBranchSaved, when)
}

// branchItemLabel names the object of an item: its name or slug, the settings key, or else its key.
func (a *Admin) branchItemLabel(it changeset.BranchItem) string {
	if it.Kind == changeset.KindSiteSettings || it.Kind == changeset.KindThemeSettings {
		object, path, err := changeset.ParseSettingTarget(it.TargetID)
		switch {
		case err != nil:
			return it.Key()
		case it.Kind == changeset.KindThemeSettings:
			return object + ": " + path
		}
		return path
	}
	var n itemPayloadName
	_ = jsonx.Unmarshal(it.Payload, &n, jsonx.StoredLoose)
	switch {
	case n.Name != "":
		return n.Name
	case n.Slug != "":
		return n.Slug
	}
	return it.Key()
}

// newEntryNote is the line under an entry new on the branch: its URL when the site can tell it.
func (a *Admin) newEntryNote(r *http.Request, it changeset.BranchItem) string {
	c := a.deps.Content
	id, err := uuid.Parse(strings.TrimPrefix(it.Key(), newKeyPrefix))
	if err == nil && c.Entities != nil && c.PublicPath != nil {
		if e, err := c.Entities.GetEntity(r.Context(), id); err == nil {
			if path := c.PublicPath(r.Context(), e); path != "" {
				return a.T(r, msgBranchNoteNewURL, i18n.Arg{Name: "path", Value: path})
			}
		}
	}
	return a.T(r, msgBranchNoteNew)
}

// alsoChanges is the usage panel of the live entry an item changes: the pages that show it. Nil when the entry or the
// usage index is unavailable.
func (a *Admin) alsoChanges(r *http.Request, it changeset.BranchItem) *usagePanel {
	id, err := uuid.Parse(it.TargetID)
	if err != nil || a.deps.Content.Entities == nil {
		return nil
	}
	lr := r.WithContext(liveCtx(r.Context()))
	e, err := a.deps.Content.Entities.GetEntity(lr.Context(), id)
	if err != nil {
		return nil
	}
	return a.usagePanel(lr, e, "also-"+strconv.FormatInt(it.ID, 10))
}

// setAlso copies the pages of the usage panel into v: the line, the first usageVisible paths and the rest. A nil panel
// or one that changes no page and no every-page place leaves v unchanged.
func (a *Admin) setAlso(r *http.Request, v *branchItemView, p *usagePanel) {
	if p == nil || p.PageCount == 0 && len(p.EveryPage) == 0 {
		return
	}
	v.Also = p
	if p.PageCount > 0 {
		v.AlsoLine = a.requestLocalizer(r).Plural(msgBranchAlsoPages, p.PageCount)
		v.AlsoPaths = p.LivePaths
		if len(p.LivePaths) > usageVisible {
			v.AlsoPaths, v.AlsoMore = p.LivePaths[:usageVisible], p.LivePaths[usageVisible:]
		}
	}
	if len(p.EveryPage) > 0 {
		v.EveryLine = a.T(r, msgBranchAlsoEvery, i18n.Arg{Name: "list", Value: strings.Join(p.EveryPage, ", ")})
	}
}

// buildConflictView builds the conflict badge and actions of it for conflict c.
func (a *Admin) buildConflictView(r *http.Request, b *branch.Branch, it changeset.BranchItem, c changeset.BranchConflict) *branchConflictView {
	has := func(want changeset.ConflictReason) bool {
		for _, got := range c.Reasons {
			if got == want {
				return true
			}
		}
		return false
	}
	base := a.adminPath + "/branches/" + b.ID.String() + "/items/" + strconv.FormatInt(it.ID, 10)
	allowed, _ := a.mayActOnBranchItem(r.Context(), it)
	v := &branchConflictView{CanAct: allowed, CanKeep: !has(changeset.ConflictURLTaken) && !has(changeset.ConflictLiveGone), LiveToken: c.LiveToken, KeepAction: base + "/keep", TakeAction: base + "/take-live",
		TakeConfirm: a.T(r, msgBranchTakeConfirm, i18n.Arg{Name: "label", Value: a.branchItemLabel(it)})}
	switch {
	case has(changeset.ConflictLiveGone):
		v.Label = a.T(r, msgBranchConfGone)
	case has(changeset.ConflictURLTaken):
		v.Label = a.T(r, msgBranchConfURL)
		if path := a.clashPath(r, c.ClashID); path != "" {
			v.Label = a.T(r, msgBranchConfURLAt, i18n.Arg{Name: "path", Value: path})
		}
	case has(changeset.ConflictTypeChanged):
		v.Label = a.T(r, msgBranchConfType)
	case it.BasedAt != nil:
		v.Label = a.T(r, msgBranchConfSince, i18n.Arg{Name: "date", Value: it.BasedAt.In(a.siteLocation(r.Context())).Format("2 Jan 2006")})
	default:
		v.Label = a.T(r, msgBranchConfChanged)
	}
	if !has(changeset.ConflictLiveGone) {
		if v.EditHref = a.itemRoute(it); v.EditHref != "" && it.Kind == changeset.KindEntity {
			v.EditHref += "#branch-live"
		}
		on := branchFrom(r.Context())
		v.EditSwitch = v.EditHref != "" && (on == nil || on.B.ID != b.ID)
	}
	return v
}

// clashPath is the public path of the live entry id, "" when unknown.
func (a *Admin) clashPath(r *http.Request, id string) string {
	c := a.deps.Content
	eid, err := uuid.Parse(id)
	if err != nil || c.Entities == nil || c.PublicPath == nil {
		return ""
	}
	lc := liveCtx(r.Context())
	e, err := c.Entities.GetEntity(lc, eid)
	if err != nil {
		return ""
	}
	return c.PublicPath(lc, e)
}
