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
)

const (
	historyPage = "history/index"
	historyPer  = 50
)

// historyKinds are the kind filter's groups, in the order shown.
var historyKinds = []struct {
	Value, Label string
	Kinds        []history.Kind
}{
	{"content", "Content", []history.Kind{history.KindEntityPublished}},
	{"menus", "Menus", []history.Kind{history.KindMenu, history.KindMenuItem}},
	{"terms", "Terms", []history.Kind{history.KindTerm}},
	{"redirects", "Redirects", []history.Kind{history.KindRedirect}},
	{"settings", "Site settings", []history.Kind{history.KindSiteConfig}},
	{"theme", "Theme", []history.Kind{history.KindThemeSettings, history.KindThemeActive}},
	{"models", "Content models", []history.Kind{history.KindEntitySchema}},
	{"media", "Media", []history.Kind{history.KindMediaMeta}},
}

var historyKindLabels = map[history.Kind]string{
	history.KindEntityPublished: "Entry",
	history.KindMenu:            "Menu",
	history.KindMenuItem:        "Menu item",
	history.KindTerm:            "Term",
	history.KindRedirect:        "Redirect",
	history.KindSiteConfig:      "Site settings",
	history.KindThemeSettings:   "Theme settings",
	history.KindThemeActive:     "Theme",
	history.KindEntitySchema:    "Content model",
	history.KindMediaMeta:       "Media",
}

// historyChangeText is the Change cell: the kind, the quoted name and what happened.
func historyChangeText(c history.Change) string {
	kind := historyKindLabels[c.Kind]
	if kind == "" {
		kind = string(c.Kind)
	}
	verb := string(c.Verb)
	if c.Kind == history.KindEntityPublished {
		verb = map[history.Verb]string{history.VerbAdded: "published", history.VerbChanged: "updated", history.VerbRemoved: "unpublished"}[c.Verb]
	}
	s := kind
	if c.Label != "" {
		s += ` "` + c.Label + `"`
	}
	s += " " + verb
	if c.Count > 1 {
		s += fmt.Sprintf(" and %d more", c.Count-1)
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
	kindOpts := []ui.Option{{Value: "", Label: "All kinds", Selected: kind == ""}}
	known := false
	for _, k := range historyKinds {
		sel := k.Value == kind
		if sel {
			kinds, known = k.Kinds, true
		}
		kindOpts = append(kindOpts, ui.Option{Value: k.Value, Label: k.Label, Selected: sel})
	}
	if !known {
		kind = ""
		kindOpts[0].Selected = true
	}

	fromDay, toDay := auditDayValue(qv.Get("from"), loc, now), auditDayValue(qv.Get("to"), loc, now)
	if fromDay != "" && toDay != "" && fromDay > toDay {
		fromDay, toDay = toDay, fromDay
	}
	tq := history.TimelineQuery{Kinds: kinds, Before: history.DecodeCursor(qv.Get("before")), Limit: historyPer}
	if t, ok := parseDay(fromDay, loc); ok {
		tq.From = t
	}
	if t, ok := parseDay(toDay, loc); ok {
		tq.To = t.AddDate(0, 0, 1)
	}
	page, err := a.deps.History.Timeline(ctx, tq)
	if err != nil {
		a.logger().Error("history timeline failed", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "The history could not be loaded.")
		return
	}

	params := url.Values{}
	for k, v := range map[string]string{"kind": kind, "from": fromDay, "to": toDay} {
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
	if t, ok := parseDay(fromDay, loc); ok {
		chips = append(chips, ui.Chip{Label: "From " + fmtDate(t), RemoveHref: href("from")})
	}
	if t, ok := parseDay(toDay, loc); ok {
		chips = append(chips, ui.Chip{Label: "To " + fmtDate(t), RemoveHref: href("to")})
	}
	empty := ui.Empty{Icon: "clock", Title: "No changes yet", Body: "Published changes to content, menus, settings and more appear here."}
	if len(params) > 0 {
		empty = ui.Empty{Icon: "search", Title: "No matching changes", Body: "Try another kind or a wider date range."}
	}

	names := map[string]string{}
	who := func(c history.Change) string {
		if c.Actor == nil {
			return "Not recorded"
		}
		id := c.Actor.String()
		if n, ok := names[id]; ok {
			return n
		}
		n := "Unknown user"
		if a.deps.Users != nil {
			if u, err := a.deps.Users.GetByID(ctx, *c.Actor); err == nil {
				n = displayName(u)
			}
		}
		names[id] = n
		return n
	}

	t := ui.Table{
		ID: "history", Caption: "History", BaseURL: a.adminPath + historyRel, CSRF: csrfToken(ctx),
		PrimaryFilters: []ui.Filter{{Name: "kind", Label: "Kind", Options: kindOpts}},
		PopoverFilters: []ui.Filter{
			{Name: "from", Label: "From", Input: "date", Value: fromDay},
			{Name: "to", Label: "To", Input: "date", Value: toDay},
		},
		Chips: chips, ClearHref: href("kind", "from", "to"),
		OOB:     "#history-older",
		Columns: []ui.Col{{Key: "when", Label: "When"}, {Key: "change", Label: "Change"}, {Key: "by", Label: "By"}},
		Empty:   empty,
	}
	nextMemo := map[string]string{}
	for i, c := range page.Changes {
		when := fmtDateTime(c.At.In(loc))
		text := historyChangeText(c)
		row := ui.Row{ID: fmt.Sprintf("c%d", i), Label: text + " at " + when, Cells: []ui.Cell{
			{Text: when, Nowrap: true}, {Text: text, Clip: true}, {Text: who(c)},
		}}
		if a.deps.AsOfLink != nil {
			if next := a.historyNext(ctx, c, nextMemo); next != "" {
				row.Actions = []ui.Action{{Label: "View site here", Href: a.deps.AsOfLink(c.At, next), Button: true, NewTab: true, AriaLabel: "View site here, " + when + " (opens in a new tab)"}}
			}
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

	v := a.NewView(w, r, "History")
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
