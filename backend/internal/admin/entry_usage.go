package admin

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/refindex"
)

// Admin text of the usage sentences in confirmations and the kinds the Used in
// card names. {places} is a counted phrase (usage_places).
var (
	msgEntitiesUsedIn         = i18n.AP("admin.entities.used_in", "“{name}” is used in {n} places.", "one", "“{name}” is used in {n} place.")
	msgEntitiesUsedInList     = i18n.AP("admin.entities.used_in_list", "“{name}” is used in {n} places: {list}.", "one", "“{name}” is used in {n} place: {list}.")
	msgEntitiesUsedTotal      = i18n.AP("admin.entities.used_total", "Used in {n} places.", "one", "Used in {n} place.")
	msgEntitiesUsedTotalList  = i18n.AP("admin.entities.used_total_list", "Used in {n} places: {list}.", "one", "Used in {n} place: {list}.")
	msgEntitiesUsageListMore  = i18n.AP("admin.entities.usage_list_more", "{list} and {n} more", "one", "{list} and {n} more")
	msgEntitiesUsageListLast  = i18n.AM("admin.entities.usage_list_last", "{list} and {last}")
	msgEntitiesBulkUsage      = i18n.AP("admin.entities.bulk_usage", "{n} of the selected entries are used in {places}.", "one", "{n} of the selected entry is used in {places}.")
	msgEntitiesUsagePlaces    = i18n.AP("admin.entities.usage_places", "{n} places", "one", "{n} place")
	msgEntitiesUsageKindPage  = i18n.AM("admin.entities.usage_kind_page", "Page")
	msgEntitiesUsageKindMenu  = i18n.AM("admin.entities.usage_kind_menu", "Menu")
	msgEntitiesUsageKindTheme = i18n.AM("admin.entities.usage_kind_theme", "Theme")
	msgEntitiesUsageThemeSet  = i18n.AM("admin.entities.usage_theme_settings", "Theme “{name}” settings")
)

// Template-only text of the Used in card and its save dialog (partials/usage-card.html).
// English never reaches the "one" form of usage_shows_these(_every): one page takes the "this" ids.
var (
	_ = i18n.AP("admin.entities.usage_card_title", "Used in {n} places", "one", "Used in {n} place")
	_ = i18n.AP("admin.entities.usage_show_all", "Show all {n}", "one", "Show all {n}")
	_ = i18n.AP("admin.entities.usage_capped", "The first {n} are listed.", "one", "The first {n} are listed.")
	_ = i18n.AM("admin.entities.usage_save_title", "Save “{name}”?")
	_ = i18n.AM("admin.entities.usage_shows_every", "This change shows on every page:")
	_ = i18n.AM("admin.entities.usage_shows_this", "This change shows on this page:")
	_ = i18n.AP("admin.entities.usage_shows_these", "This change shows on these {n} pages:", "one", "This change shows on {n} page:")
	_ = i18n.AM("admin.entities.usage_shows_this_every", "This change shows on this page, and on every page through the places marked “Every page”:")
	_ = i18n.AP("admin.entities.usage_shows_these_every", "This change shows on these {n} pages, and on every page through the places marked “Every page”:", "one", "This change shows on {n} page, and on every page through the places marked “Every page”:")
	_ = i18n.AM("admin.entities.usage_every_page", "Every page")
	_ = i18n.AM("admin.entities.usage_unpublish_these", "Unpublishing removes it from these pages.")
)

const (
	// usageVisible rows show in the card before "Show all".
	usageVisible = 5
	// usageCap bounds the uses listed (the total is always exact).
	usageCap = 100
	// usageListed bounds the uses named in a list-row confirmation.
	usageListed = 5
)

// usageRow is one place an entry is used.
type usageRow struct {
	Kind   string // "Page", "Menu" or "Theme"
	Name   string
	Detail string
	Href   string
	Draft  bool
}

// usagePanel is the Used in card of the entry editors and the data of the
// save and delete confirmations.
type usagePanel struct {
	CardID, DialogID, EntryName string
	Total                       int
	Rows, More                  []usageRow
	// Listed is the uses in Rows and More; Capped is set when the total is larger.
	Listed int
	Capped bool
	// LivePaths are the distinct public paths of the published pages that use the entry.
	LivePaths []string
	// EveryPage names the menus and theme settings that put the entry on every page.
	EveryPage []string
	// PageCount is the distinct pages a save changes (LivePaths); the every-page
	// uses are listed apart and never counted.
	PageCount int
	// Live is set when the entry is published now.
	Live bool
}

// usagePanel builds the card for e, or nil when no index is wired, nothing uses
// the entry, or the lookup fails (a failed lookup hides the card, not the editor).
func (a *Admin) usagePanel(r *http.Request, e *entity.Entity, cardID string) *usagePanel {
	c := a.deps.Content
	if c.EntryRefs == nil || e == nil {
		return nil
	}
	uses, total, err := c.EntryRefs.Uses(r.Context(), e.ID, usageCap)
	if err != nil {
		a.logger().Warn("entry usage lookup failed", "entity", e.ID, "err", err)
		return nil
	}
	if total == 0 {
		return nil
	}
	l := a.requestLocalizer(r)
	p := &usagePanel{
		CardID: cardID, DialogID: cardID + "-save", EntryName: e.Name,
		Total: total, Listed: len(uses), Capped: total > len(uses), Live: e.Status == entity.StatusPublished,
	}
	seenPath, seenEvery := map[string]bool{}, map[string]bool{}
	for i, u := range uses {
		row := a.usageRow(l, u)
		if i < usageVisible {
			p.Rows = append(p.Rows, row)
		} else {
			p.More = append(p.More, row)
		}
		switch u.Kind {
		case refindex.KindMenuItem, refindex.KindThemeSetting:
			label := row.Name
			if u.Kind == refindex.KindThemeSetting {
				label = l.T(msgEntitiesUsageThemeSet, i18n.A("name", u.Name))
			}
			if !seenEvery[label] {
				seenEvery[label] = true
				p.EveryPage = append(p.EveryPage, label)
			}
		case refindex.KindEntity, refindex.KindEmbed:
			if row.Draft || u.EntityID == nil || c.Entities == nil || c.PublicPath == nil {
				continue
			}
			user, err := c.Entities.GetEntity(r.Context(), *u.EntityID)
			if err != nil {
				continue
			}
			if path := c.PublicPath(r.Context(), user); path != "" && !seenPath[path] {
				seenPath[path] = true
				p.LivePaths = append(p.LivePaths, path)
			}
		}
	}
	p.PageCount = len(p.LivePaths)
	return p
}

// NeedsConfirm is set when a save changes a live page or every page.
func (p *usagePanel) NeedsConfirm() bool { return p.PageCount > 0 || len(p.EveryPage) > 0 }

func (a *Admin) usageRow(l i18n.Localizer, u refindex.UseView) usageRow {
	switch u.Kind {
	case refindex.KindMenuItem:
		return usageRow{Kind: l.T(msgEntitiesUsageKindMenu), Name: u.Name, Detail: u.Detail, Href: a.adminPath + "/theme/menus/" + url.PathEscape(u.UserID)}
	case refindex.KindThemeSetting:
		return usageRow{Kind: l.T(msgEntitiesUsageKindTheme), Name: u.Name, Detail: u.Detail, Href: a.adminPath + "/theme/themes/" + url.PathEscape(u.UserID) + "/settings"}
	}
	return usageRow{
		Kind: l.T(msgEntitiesUsageKindPage), Name: u.Name, Detail: u.Detail, Draft: u.Status != string(entity.StatusPublished),
		Href: a.adminPath + "/entities/" + url.PathEscape(u.UserID),
	}
}

// usageList joins the shown uses: "a, b and 2 more" when more are not shown,
// "a and b" for two, the item itself for one.
func usageList(l i18n.Localizer, items []string, more int) string {
	switch {
	case more > 0:
		return l.Plural(msgEntitiesUsageListMore, more, i18n.A("list", strings.Join(items, ", ")))
	case len(items) > 1:
		return l.T(msgEntitiesUsageListLast, i18n.A("list", strings.Join(items[:len(items)-1], ", ")), i18n.A("last", items[len(items)-1]))
	case len(items) == 1:
		return items[0]
	}
	return ""
}

// usageText is the one-sentence form for confirmations:
// "Used in 3 places: /contact, /hours and 1 more."
func usageText(l i18n.Localizer, p *usagePanel) string {
	if p == nil || p.Total == 0 {
		return ""
	}
	items := append(append([]string{}, p.LivePaths...), p.EveryPage...)
	if len(items) == 0 {
		return l.Plural(msgEntitiesUsedTotal, p.Total)
	}
	shown := items[:min(len(items), 2)]
	more := max(p.Total-len(shown), 0)
	return l.Plural(msgEntitiesUsedTotalList, p.Total, i18n.A("list", usageList(l, shown, more)))
}

// entryRefCounts is the use count of each id, in one query; empty when no
// index is wired or the lookup fails (a warning, never an error page).
func (a *Admin) entryRefCounts(ctx context.Context, ids []uuid.UUID) map[uuid.UUID]int {
	if a.deps.Content.EntryRefs == nil || len(ids) == 0 {
		return nil
	}
	m, err := a.deps.Content.EntryRefs.CountByTargets(ctx, ids)
	if err != nil {
		a.logger().Warn("entry usage counts failed", "err", err)
		return nil
	}
	return m
}

// usedIn is "“Name” is used in 3 places." for the row confirmations.
func usedIn(l i18n.Localizer, name string, n int) string {
	return l.Plural(msgEntitiesUsedIn, n, i18n.A("name", name))
}

// usedInList is usedIn followed by the uses themselves ("Page Contact, Menu Main
// and 2 more"), for the list-row confirmation. Without a lookup it is usedIn alone.
func (a *Admin) usedInList(ctx context.Context, l i18n.Localizer, id uuid.UUID, name string, n int) string {
	head := usedIn(l, name, n)
	if a.deps.Content.EntryRefs == nil {
		return head
	}
	uses, total, err := a.deps.Content.EntryRefs.Uses(ctx, id, usageListed)
	if err != nil || len(uses) == 0 {
		return head
	}
	items := make([]string, len(uses))
	for i, u := range uses {
		items[i] = a.usageRow(l, u).Kind + " " + u.Name
		if u.Kind == refindex.KindMenuItem && u.Detail != "" {
			items[i] += " (" + u.Detail + ")"
		}
	}
	return l.Plural(msgEntitiesUsedInList, n, i18n.A("name", name), i18n.A("list", usageList(l, items, total-len(items))))
}

// withUsage puts the usage sentence of p before msg; msg alone when p is nil.
func withUsage(l i18n.Localizer, p *usagePanel, msg string) string {
	if t := usageText(l, p); t != "" {
		return t + " " + msg
	}
	return msg
}

// bulkUsageLine is "K of the selected entries are used in N places." for the
// bulk confirmations; empty when none is used.
func bulkUsageLine(l i18n.Localizer, counts map[uuid.UUID]int) string {
	k, n := len(counts), 0
	for _, c := range counts {
		n += c
	}
	if k == 0 {
		return ""
	}
	return l.Plural(msgEntitiesBulkUsage, k, i18n.A("places", l.Plural(msgEntitiesUsagePlaces, n)))
}
