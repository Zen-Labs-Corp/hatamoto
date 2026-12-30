package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/refindex"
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
	p := &usagePanel{
		CardID: cardID, DialogID: cardID + "-save", EntryName: e.Name,
		Total: total, Listed: len(uses), Capped: total > len(uses), Live: e.Status == entity.StatusPublished,
	}
	seenPath, seenEvery := map[string]bool{}, map[string]bool{}
	for i, u := range uses {
		row := a.usageRow(u)
		if i < usageVisible {
			p.Rows = append(p.Rows, row)
		} else {
			p.More = append(p.More, row)
		}
		switch u.Kind {
		case refindex.KindMenuItem, refindex.KindThemeSetting:
			label := row.Name
			if u.Kind == refindex.KindThemeSetting {
				label = "Theme “" + u.Name + "” settings"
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

func (a *Admin) usageRow(u refindex.UseView) usageRow {
	switch u.Kind {
	case refindex.KindMenuItem:
		return usageRow{Kind: "Menu", Name: u.Name, Detail: u.Detail, Href: a.adminPath + "/theme/menus/" + url.PathEscape(u.UserID)}
	case refindex.KindThemeSetting:
		return usageRow{Kind: "Theme", Name: u.Name, Detail: u.Detail, Href: a.adminPath + "/theme/themes/" + url.PathEscape(u.UserID) + "/settings"}
	}
	return usageRow{
		Kind: "Page", Name: u.Name, Detail: u.Detail, Draft: u.Status != string(entity.StatusPublished),
		Href: a.adminPath + "/entities/" + url.PathEscape(u.UserID),
	}
}

// usageText is the one-sentence form for confirmations:
// "Used in 3 places: /contact, /hours and 1 more."
func usageText(p *usagePanel) string {
	if p == nil || p.Total == 0 {
		return ""
	}
	out := fmt.Sprintf("Used in %d %s", p.Total, plural(p.Total, "place", "places"))
	items := append(append([]string{}, p.LivePaths...), p.EveryPage...)
	if len(items) == 0 {
		return out + "."
	}
	shown := items[:min(len(items), 2)]
	more := max(p.Total-len(shown), 0)
	list := strings.Join(shown, ", ")
	switch {
	case more > 0:
		return fmt.Sprintf("%s: %s and %d more.", out, list, more)
	case len(shown) == 2:
		list = shown[0] + " and " + shown[1]
	}
	return out + ": " + list + "."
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
func usedIn(name string, n int) string {
	return fmt.Sprintf("“%s” is used in %d %s.", name, n, plural(n, "place", "places"))
}

// usedInList is usedIn followed by the uses themselves ("Page Contact, Menu Main
// and 2 more"), for the list-row confirmation. Without a lookup it is usedIn alone.
func (a *Admin) usedInList(ctx context.Context, id uuid.UUID, name string, n int) string {
	head := usedIn(name, n)
	if a.deps.Content.EntryRefs == nil {
		return head
	}
	uses, total, err := a.deps.Content.EntryRefs.Uses(ctx, id, usageListed)
	if err != nil || len(uses) == 0 {
		return head
	}
	items := make([]string, len(uses))
	for i, u := range uses {
		items[i] = a.usageRow(u).Kind + " " + u.Name
		if u.Kind == refindex.KindMenuItem && u.Detail != "" {
			items[i] += " (" + u.Detail + ")"
		}
	}
	list := strings.Join(items, ", ")
	if more := total - len(items); more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	} else if len(items) > 1 {
		list = strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
	}
	return strings.TrimSuffix(head, ".") + ": " + list + "."
}

// withUsage puts the usage sentence of p before msg; msg alone when p is nil.
func withUsage(p *usagePanel, msg string) string {
	if t := usageText(p); t != "" {
		return t + " " + msg
	}
	return msg
}

// bulkUsageLine is "K of the selected entries are used in N places." for the
// bulk confirmations; empty when none is used.
func bulkUsageLine(counts map[uuid.UUID]int) string {
	k, n := len(counts), 0
	for _, c := range counts {
		n += c
	}
	if k == 0 {
		return ""
	}
	return fmt.Sprintf("%d of the selected %s %s used in %d %s.", k, plural(k, "entry", "entries"), plural(k, "is", "are"), n, plural(n, "place", "places"))
}
