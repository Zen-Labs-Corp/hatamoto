package admin

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/overview"
)

const profileOverviewRestorePath = "/profile/overview/restore"

// overviewItemsTable lists the viewer's dismissed and turned-off Overview items
// for the profile page; nil hides the card (no store, no Overview access, or
// the marks could not be read).
func (a *Admin) overviewItemsTable(r *http.Request) *ui.Table {
	ctx := r.Context()
	if a.deps.Overview == nil || !a.can(ctx, authz.ActionDashboardRead) {
		return nil
	}
	u := userFrom(ctx)
	if u == nil {
		return nil
	}
	uid, err := uuid.Parse(u.ID)
	if err != nil {
		return nil
	}
	marks, err := a.deps.Overview.Marks(ctx, uid)
	if err != nil {
		a.logger().Error("admin: overview marks read failed", "err", err)
		return nil
	}
	now := analyticsNow()
	var dismissed, off []overview.Mark
	for _, m := range marks {
		switch {
		case m.State == overview.StateDismissed && now.Before(m.Until):
			dismissed = append(dismissed, m)
		case m.State == overview.StateOff:
			off = append(off, m)
		}
	}
	slices.SortFunc(dismissed, func(x, y overview.Mark) int {
		return cmp.Or(x.Until.Compare(y.Until), cmp.Compare(x.Key, y.Key))
	})
	slices.SortFunc(off, func(x, y overview.Mark) int {
		return cmp.Or(y.At.Compare(x.At), cmp.Compare(x.Key, y.Key))
	})
	loc := a.siteLocation(ctx)
	t := &ui.Table{
		ID: "overview-marks", Caption: "Hidden Overview items", CSRF: csrfToken(ctx),
		Columns: []ui.Col{{Key: "item", Label: "Item"}, {Key: "status", Label: "Status"}},
		Empty:   ui.Empty{Compact: true, Title: "Nothing hidden", Body: "Items you dismiss or turn off on the Overview are listed here."},
	}
	add := func(m overview.Mark, status, label string) {
		title := cmp.Or(m.Title, m.Key)
		t.Rows = append(t.Rows, ui.Row{
			ID: fmt.Sprintf("mark-%d", len(t.Rows)), Label: title,
			Cells: []ui.Cell{{Text: title}, {Text: status}},
			Actions: []ui.Action{{Label: label, Post: a.adminPath + profileOverviewRestorePath, Fields: map[string]string{"key": m.Key},
				Button: true, AriaLabel: label + ": " + title}},
		})
	}
	for _, m := range dismissed {
		until := m.Until.In(loc)
		layout := "2 Jan"
		if until.Year() != now.In(loc).Year() {
			layout = "2 Jan 2006"
		}
		add(m, "Dismissed until "+until.Format(layout), "Restore")
	}
	for _, m := range off {
		add(m, "Turned off", "Turn on")
	}
	return t
}

// handleProfileOverviewRestore deletes the caller's own mark for one key. It
// does not re-derive the item, so it also works for an item that is gone.
func (a *Admin) handleProfileOverviewRestore(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if a.deps.Overview == nil {
		a.unavailable(w, r, "Overview")
		return
	}
	u := userFrom(ctx)
	if u == nil || !a.can(ctx, authz.ActionDashboardRead) {
		a.Error(w, r, http.StatusForbidden, "Not allowed", "You may not change the Overview.")
		return
	}
	uid, err := uuid.Parse(u.ID)
	if err != nil {
		a.Error(w, r, http.StatusForbidden, "Not allowed", "You may not change the Overview.")
		return
	}
	key := r.PostFormValue("key")
	if key == "" || len(key) > 200 || strings.TrimSpace(key) == "" {
		http.Error(w, "missing key", http.StatusBadRequest)
		return
	}
	if err := a.deps.Overview.Delete(ctx, uid, key); err != nil {
		a.logger().Error("admin: overview restore failed", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "That change could not be saved.")
		return
	}
	a.SetFlash(w, r, "success", "The item is back on the Overview.")
	http.Redirect(w, r, a.adminPath+"/profile#overview-items", http.StatusSeeOther)
}
