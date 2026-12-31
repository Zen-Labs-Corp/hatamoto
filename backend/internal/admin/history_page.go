package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/historyrestore"
	"hatamoto.dev/core/internal/i18n"
)

const (
	historyPage = "history/index"
	historyPer  = 50
)

var (
	msgCommonAllKinds = i18n.AM("admin.common.all_kinds", "All kinds")
	msgCommonKind     = i18n.AM("admin.common.kind", "Kind")

	msgHistoryLoad          = i18n.AM("admin.history.load", "The history could not be loaded.")
	msgHistoryGroupContent  = i18n.AM("admin.history.group_content", "Content")
	msgHistoryGroupMenus    = i18n.AM("admin.history.group_menus", "Menus")
	msgHistoryGroupTerms    = i18n.AM("admin.history.group_terms", "Terms")
	msgHistoryGroupRedirect = i18n.AM("admin.history.group_redirects", "Redirects")
	msgHistoryGroupSettings = i18n.AM("admin.history.group_settings", "Site settings")
	msgHistoryGroupTheme    = i18n.AM("admin.history.group_theme", "Theme")
	msgHistoryGroupModels   = i18n.AM("admin.history.group_models", "Content models")
	msgHistoryGroupMedia    = i18n.AM("admin.history.group_media", "Media")

	msgHistoryKindEntry         = i18n.AM("admin.history.kind_entry", "Entry")
	msgHistoryKindMenu          = i18n.AM("admin.history.kind_menu", "Menu")
	msgHistoryKindMenuItem      = i18n.AM("admin.history.kind_menu_item", "Menu item")
	msgHistoryKindTerm          = i18n.AM("admin.history.kind_term", "Term")
	msgHistoryKindRedirect      = i18n.AM("admin.history.kind_redirect", "Redirect")
	msgHistoryKindSettings      = i18n.AM("admin.history.kind_settings", "Site settings")
	msgHistoryKindThemeSettings = i18n.AM("admin.history.kind_theme_settings", "Theme settings")
	msgHistoryKindTheme         = i18n.AM("admin.history.kind_theme", "Theme")
	msgHistoryKindModel         = i18n.AM("admin.history.kind_model", "Content model")
	msgHistoryKindMedia         = i18n.AM("admin.history.kind_media", "Media")

	msgHistoryEntryPublished      = i18n.AM("admin.history.entry_published", `Entry "{name}" published`)
	msgHistoryEntryUpdated        = i18n.AM("admin.history.entry_updated", `Entry "{name}" updated`)
	msgHistoryEntryUnpublished    = i18n.AM("admin.history.entry_unpublished", `Entry "{name}" unpublished`)
	msgHistoryEntryPublishedPlain = i18n.AM("admin.history.entry_published_plain", "Entry published")
	msgHistoryEntryUpdatedPlain   = i18n.AM("admin.history.entry_updated_plain", "Entry updated")
	msgHistoryEntryUnpubPlain     = i18n.AM("admin.history.entry_unpublished_plain", "Entry unpublished")
	msgHistoryThingAdded          = i18n.AM("admin.history.thing_added", `{kind} "{name}" added`)
	msgHistoryThingChanged        = i18n.AM("admin.history.thing_changed", `{kind} "{name}" changed`)
	msgHistoryThingRemoved        = i18n.AM("admin.history.thing_removed", `{kind} "{name}" removed`)
	msgHistoryThingAddedPlain     = i18n.AM("admin.history.thing_added_plain", "{kind} added")
	msgHistoryThingChangedPlain   = i18n.AM("admin.history.thing_changed_plain", "{kind} changed")
	msgHistoryThingRemovedPlain   = i18n.AM("admin.history.thing_removed_plain", "{kind} removed")
	msgHistoryThingOther          = i18n.AM("admin.history.thing_other", `{kind} "{name}" {verb}`)
	msgHistoryThingOtherPlain     = i18n.AM("admin.history.thing_other_plain", "{kind} {verb}")
	msgHistoryAndMore             = i18n.AP("admin.history.and_more", "{change} and {n} more", "one", "{change} and {n} more")

	msgHistoryChipFrom    = i18n.AM("admin.history.chip_from", "From {date}")
	msgHistoryChipTo      = i18n.AM("admin.history.chip_to", "To {date}")
	msgHistoryChipObject  = i18n.AM("admin.history.chip_object", "Only this object")
	msgHistoryRestore     = i18n.AM("admin.history.restore", "Restore this state")
	msgHistoryRestoreAria = i18n.AM("admin.history.restore_aria", "Restore {change} as of {when}")
	msgHistoryEmpty       = i18n.AM("admin.history.empty", "No changes yet")
	msgHistoryEmptyBody   = i18n.AM("admin.history.empty_body", "Published changes to content, menus, settings and more appear here.")
	msgHistoryNoMatch     = i18n.AM("admin.history.no_match", "No matching changes")
	msgHistoryNoMatchBod  = i18n.AM("admin.history.no_match_body", "Try another kind or a wider date range.")
	msgHistoryNotRecord   = i18n.AM("admin.history.not_recorded", "Not recorded")
	msgHistoryUnknownUsr  = i18n.AM("admin.history.unknown_user", "Unknown user")
	msgHistoryFrom        = i18n.AM("admin.history.from", "From")
	msgHistoryTo          = i18n.AM("admin.history.to", "To")
	msgHistoryColWhen     = i18n.AM("admin.history.col_when", "When")
	msgHistoryColChange   = i18n.AM("admin.history.col_change", "Change")
	msgHistoryColBy       = i18n.AM("admin.history.col_by", "By")
	msgHistoryRowLabel    = i18n.AM("admin.history.row_label", "{change} at {when}")
	msgHistoryViewHere    = i18n.AM("admin.history.view_here", "View site here")
	msgHistoryViewAria    = i18n.AM("admin.history.view_here_aria", "View site here, {when} (opens in a new tab)")
)

// historyKinds are the kind filter's groups, in the order shown (Label is a catalog id).
var historyKinds = []struct {
	Value, Label string
	Kinds        []history.Kind
}{
	{"content", msgHistoryGroupContent, []history.Kind{history.KindEntityPublished}},
	{"menus", msgHistoryGroupMenus, []history.Kind{history.KindMenu, history.KindMenuItem}},
	{"terms", msgHistoryGroupTerms, []history.Kind{history.KindTerm}},
	{"redirects", msgHistoryGroupRedirect, []history.Kind{history.KindRedirect}},
	{"settings", msgHistoryGroupSettings, []history.Kind{history.KindSiteConfig}},
	{"theme", msgHistoryGroupTheme, []history.Kind{history.KindThemeSettings, history.KindThemeActive}},
	{"models", msgHistoryGroupModels, []history.Kind{history.KindEntitySchema}},
	{"media", msgHistoryGroupMedia, []history.Kind{history.KindMediaMeta}},
}

// historyKindLabels maps a kind to the catalog id of its noun.
var historyKindLabels = map[history.Kind]string{
	history.KindEntityPublished: msgHistoryKindEntry,
	history.KindMenu:            msgHistoryKindMenu,
	history.KindMenuItem:        msgHistoryKindMenuItem,
	history.KindTerm:            msgHistoryKindTerm,
	history.KindRedirect:        msgHistoryKindRedirect,
	history.KindSiteConfig:      msgHistoryKindSettings,
	history.KindThemeSettings:   msgHistoryKindThemeSettings,
	history.KindThemeActive:     msgHistoryKindTheme,
	history.KindEntitySchema:    msgHistoryKindModel,
	history.KindMediaMeta:       msgHistoryKindMedia,
}

// historySentence picks the whole-sentence id of a change: entries read
// published/updated/unpublished, other kinds added/changed/removed.
func historySentence(c history.Change) string {
	named := c.Label != ""
	pick := func(withName, plain string) string {
		if named {
			return withName
		}
		return plain
	}
	if c.Kind == history.KindEntityPublished {
		switch c.Verb {
		case history.VerbAdded:
			return pick(msgHistoryEntryPublished, msgHistoryEntryPublishedPlain)
		case history.VerbChanged:
			return pick(msgHistoryEntryUpdated, msgHistoryEntryUpdatedPlain)
		case history.VerbRemoved:
			return pick(msgHistoryEntryUnpublished, msgHistoryEntryUnpubPlain)
		}
	} else {
		switch c.Verb {
		case history.VerbAdded:
			return pick(msgHistoryThingAdded, msgHistoryThingAddedPlain)
		case history.VerbChanged:
			return pick(msgHistoryThingChanged, msgHistoryThingChangedPlain)
		case history.VerbRemoved:
			return pick(msgHistoryThingRemoved, msgHistoryThingRemovedPlain)
		}
	}
	return pick(msgHistoryThingOther, msgHistoryThingOtherPlain)
}

// historyChangeText is the Change cell: the kind, the quoted name and what happened.
func historyChangeText(l i18n.Localizer, c history.Change) string {
	kind := string(c.Kind)
	if id := historyKindLabels[c.Kind]; id != "" {
		kind = l.T(id)
	}
	s := l.T(historySentence(c), i18n.A("kind", kind), i18n.A("name", c.Label), i18n.A("verb", string(c.Verb)))
	if c.Count > 1 {
		s = l.Plural(msgHistoryAndMore, c.Count-1, i18n.A("change", s))
	}
	return s
}

func (a *Admin) handleHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	qv := r.URL.Query()
	loc := a.siteLocation(ctx)
	now := time.Now()

	kind := qv.Get("kind")
	var kinds []history.Kind
	kindOpts := []ui.Option{{Value: "", Selected: kind == ""}}
	known := false
	for _, k := range historyKinds {
		sel := k.Value == kind
		if sel {
			kinds, known = k.Kinds, true
		}
		kindOpts = append(kindOpts, ui.Option{Value: k.Value, Selected: sel})
	}
	if !known {
		kind = ""
		kindOpts[0].Selected = true
	}

	fromDay, toDay := auditDayValue(qv.Get("from"), loc, now), auditDayValue(qv.Get("to"), loc, now)
	if fromDay != "" && toDay != "" && fromDay > toDay {
		fromDay, toDay = toDay, fromDay
	}
	object := qv.Get("object")
	tq := history.TimelineQuery{Kinds: kinds, Object: object, Before: history.DecodeCursor(qv.Get("before")), Limit: historyPer}
	if t, ok := parseDay(fromDay, loc); ok {
		tq.From = t
	}
	if t, ok := parseDay(toDay, loc); ok {
		tq.To = t.AddDate(0, 0, 1)
	}
	page, err := a.deps.History.Timeline(ctx, tq)
	if err != nil {
		a.logger().Error("history timeline failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgHistoryLoad)
		return
	}
	v := a.newViewT(w, r, msgNavHistory)
	l := v.localizer()
	kindOpts[0].Label = l.T(msgCommonAllKinds)
	for i, k := range historyKinds {
		kindOpts[i+1].Label = l.T(k.Label)
	}

	params := url.Values{}
	for k, v := range map[string]string{"kind": kind, "from": fromDay, "to": toDay, "object": object} {
		if v != "" {
			params.Set(k, v)
		}
	}
	href := func(drop ...string) string {
		p := url.Values{}
		for k, v := range params {
			p[k] = v
		}
		for _, k := range drop {
			p.Del(k)
		}
		if len(p) == 0 {
			return a.adminPath + historyRel
		}
		return a.adminPath + historyRel + "?" + p.Encode()
	}
	var chips []ui.Chip
	if object != "" {
		chips = append(chips, ui.Chip{Label: l.T(msgHistoryChipObject), RemoveHref: href("object")})
	}
	if t, ok := parseDay(fromDay, loc); ok {
		chips = append(chips, ui.Chip{Label: l.T(msgHistoryChipFrom, i18n.A("date", fmtDate(t))), RemoveHref: href("from")})
	}
	if t, ok := parseDay(toDay, loc); ok {
		chips = append(chips, ui.Chip{Label: l.T(msgHistoryChipTo, i18n.A("date", fmtDate(t))), RemoveHref: href("to")})
	}
	empty := ui.Empty{Icon: "clock", Title: l.T(msgHistoryEmpty), Body: l.T(msgHistoryEmptyBody)}
	if len(params) > 0 {
		empty = ui.Empty{Icon: "search", Title: l.T(msgHistoryNoMatch), Body: l.T(msgHistoryNoMatchBod)}
	}

	names := map[string]string{}
	who := func(c history.Change) string {
		if c.Actor == nil {
			return l.T(msgHistoryNotRecord)
		}
		id := c.Actor.String()
		if n, ok := names[id]; ok {
			return n
		}
		n := l.T(msgHistoryUnknownUsr)
		if a.deps.Users != nil {
			if u, err := a.deps.Users.GetByID(ctx, *c.Actor); err == nil {
				n = displayName(u)
			}
		}
		names[id] = n
		return n
	}

	t := ui.Table{
		ID: "history", Caption: l.T(msgNavHistory), BaseURL: a.adminPath + historyRel, CSRF: csrfToken(ctx),
		PrimaryFilters: []ui.Filter{{Name: "kind", Label: l.T(msgCommonKind), Options: kindOpts}},
		PopoverFilters: []ui.Filter{
			{Name: "from", Label: l.T(msgHistoryFrom), Input: "date", Value: fromDay},
			{Name: "to", Label: l.T(msgHistoryTo), Input: "date", Value: toDay},
		},
		Chips: chips, ClearHref: href("kind", "from", "to", "object"),
		OOB:     "#history-older",
		Columns: []ui.Col{{Key: "when", Label: l.T(msgHistoryColWhen)}, {Key: "change", Label: l.T(msgHistoryColChange)}, {Key: "by", Label: l.T(msgHistoryColBy)}},
		Empty:   empty,
	}
	nextMemo := map[string]string{}
	for i, c := range page.Changes {
		when := fmtDateTime(c.At.In(loc))
		text := historyChangeText(l, c)
		row := ui.Row{ID: fmt.Sprintf("c%d", i), Label: l.T(msgHistoryRowLabel, i18n.A("change", text), i18n.A("when", when)), Cells: []ui.Cell{
			{Text: when, Nowrap: true}, {Text: text, Clip: true}, {Text: who(c)},
		}}
		if a.deps.AsOfLink != nil {
			if next := a.historyNext(ctx, c, nextMemo); next != "" {
				row.Actions = []ui.Action{{Label: l.T(msgHistoryViewHere), Href: a.deps.AsOfLink(c.At, next), Button: true, NewTab: true, AriaLabel: l.T(msgHistoryViewAria, i18n.A("when", when))}}
			}
		}
		if act, ok := a.restoreAction(ctx, l, c, when, text); ok {
			row.Actions = append(row.Actions, act)
		}
		t.Rows = append(t.Rows, row)
	}

	older, startsOn, newest := "", "", ""
	if tq.Before != nil {
		newest = href()
	}
	if page.Next != nil {
		p := url.Values{}
		for k, v := range params {
			p[k] = v
		}
		p.Set("before", page.Next.Encode())
		older = a.adminPath + historyRel + "?" + p.Encode()
	} else if first, ok, err := a.deps.History.Earliest(ctx); err == nil && ok {
		startsOn = fmtDate(first.In(loc))
	}

	v.Data = struct {
		Table    ui.Table
		Older    string
		Newest   string
		StartsOn string
	}{t, older, newest, startsOn}
	a.Render(w, r, http.StatusOK, historyPage, v)
}

// historyNext is the public path the "View site here" button opens: a
// published entry's own page, or "" when the change has none (removals,
// entries no longer published, other kinds, or an entry that cannot be
// resolved). memo keeps it to one lookup per object per request.
func (a *Admin) historyNext(ctx context.Context, c history.Change, memo map[string]string) string {
	if c.Kind != history.KindEntityPublished || c.Verb == history.VerbRemoved ||
		a.deps.Content.Entities == nil || a.deps.Content.PublicPath == nil {
		return ""
	}
	if p, ok := memo[c.ObjectID]; ok {
		return p
	}
	p := ""
	if id, err := uuid.Parse(c.ObjectID); err == nil {
		if e, err := a.deps.Content.Entities.GetEntity(ctx, id); err == nil && e.Status == entity.StatusPublished {
			if u := a.deps.Content.PublicPath(ctx, e); strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") {
				p = u
			}
		}
	}
	memo[c.ObjectID] = p
	return p
}

// restoreAction is the "Restore this state" button of a row; ok is false when the row offers none:
// no restore service, a kind that has its own tools, the removal of a standalone object (a menu item's
// removal restores its menu) or a role that may not change that kind.
func (a *Admin) restoreAction(ctx context.Context, l i18n.Localizer, c history.Change, when, text string) (ui.Action, bool) {
	if a.deps.HistoryRestore == nil || !historyrestore.Restorable(c.Kind) {
		return ui.Action{}, false
	}
	kind, object := c.Kind, c.ObjectID
	if c.Kind == history.KindMenuItem {
		if c.Parent == "" {
			return ui.Action{}, false
		}
		kind, object = history.KindMenu, c.Parent
	} else if c.Verb == history.VerbRemoved || c.Mixed {
		// A folded row of several objects carries only the newest; restoring it would claim more than it does.
		return ui.Action{}, false
	}
	if act, _ := kindAction(kind); !a.can(ctx, act) {
		return ui.Action{}, false
	}
	return ui.Action{Label: l.T(msgHistoryRestore), Href: a.restoreHref(kind, object, c.At), Button: true,
		AriaLabel: l.T(msgHistoryRestoreAria, i18n.A("change", text), i18n.A("when", when))}, true
}
