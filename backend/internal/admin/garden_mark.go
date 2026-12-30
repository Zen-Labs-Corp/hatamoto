package admin

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/overview"
)

var (
	msgDashUnavailable    = i18n.AM("admin.dashboard.unavailable", "Overview is not available on this server.")
	msgDashMarkDenied     = i18n.AM("admin.dashboard.mark_denied", "You may not change the Overview.")
	msgDashUnknownAction  = i18n.AM("admin.dashboard.unknown_action", "unknown action")
	msgDashItemGone       = i18n.AM("admin.dashboard.item_gone", "That item is no longer there.")
	msgDashNotForItem     = i18n.AM("admin.dashboard.not_for_item", "not available for this item")
	msgDashMarkSaveFailed = i18n.AM("admin.dashboard.mark_save_failed", "That change could not be saved.")
)

// gardenMarkPath is the one endpoint behind the tick, reopen, dismiss and turn-off buttons
// (and snooze, kept for pages opened before dismiss and turn-off replaced it).
const gardenMarkPath = "/overview/mark"

// mountGarden registers the mark route on the signed-in group: editors tick
// their own items too, so it is not owner-only. What a viewer may mark is
// decided below by re-deriving the item for them.
func (a *Admin) mountGarden(authed *httpx.Group) {
	authed.HandleFunc("POST "+gardenMarkPath, a.handleGardenMark)
}

// gardenKeyPrefix is the part of an item key that names its source
// ("health:", "forms:"); "" when the key has none.
func gardenKeyPrefix(key string) string {
	if i := strings.IndexByte(key, ':'); i > 0 {
		return key[:i+1]
	}
	return ""
}

// handleGardenMark ticks (done), reopens, snoozes, dismisses (90 days) or turns
// off one Overview item for the
// signed-in user. The client names only the key: the server re-runs the one
// source that owns it for this viewer and stores the fingerprint it computed,
// so a key the viewer cannot see, or a stale one, stores nothing. It is a
// per-user preference like a read marker and is not audited.
func (a *Admin) handleGardenMark(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if a.deps.Overview == nil {
		a.unavailableT(w, r, msgDashUnavailable)
		return
	}
	if !a.can(ctx, authz.ActionDashboardRead) {
		a.errorT(w, r, http.StatusForbidden, msgErrNotAllowed, msgDashMarkDenied)
		return
	}
	key, do := r.PostFormValue("key"), r.PostFormValue("do")
	if do != "done" && do != "reopen" && do != "snooze" && do != "dismiss" && do != "off" {
		a.httpErrorT(w, r, http.StatusBadRequest, msgDashUnknownAction)
		return
	}
	u := userFrom(ctx)
	if u == nil {
		a.errorT(w, r, http.StatusForbidden, msgErrNotAllowed, msgDashMarkDenied)
		return
	}
	uid, err := uuid.Parse(u.ID)
	if err != nil {
		a.errorT(w, r, http.StatusForbidden, msgErrNotAllowed, msgDashMarkDenied)
		return
	}
	back := a.adminPath + "/"
	prefix := gardenKeyPrefix(key)
	var item *gardenItem
	if prefix != "" {
		ctx, cancel := context.WithTimeout(ctx, dashTimeout)
		items := a.gardenItems(withAdminHost(ctx, r), a.viewerOf(ctx), prefix).Items
		cancel()
		for i := range items {
			if items[i].Key == key {
				item = &items[i]
				break
			}
		}
	}
	gone := func() {
		a.flashT(w, r, "error", msgDashItemGone)
		http.Redirect(w, r, back, http.StatusSeeOther)
	}
	if item == nil {
		gone()
		return
	}
	switch {
	case do == "done" && item.Auto, do == "snooze" && !item.Auto:
		// A health item clears itself and a ticked item is not snoozed.
		a.httpErrorT(w, r, http.StatusBadRequest, msgDashNotForItem)
		return
	case do == "reopen":
		err = a.deps.Overview.Delete(ctx, uid, key)
	default:
		now := analyticsNow().UTC()
		m := overview.Mark{UserID: uid, Key: key, Fingerprint: item.Fingerprint, State: overview.StateDone, At: now}
		switch do {
		case "snooze":
			m.State = overview.StateSnoozed
		case "dismiss":
			m.State, m.Until, m.Title = overview.StateDismissed, now.Add(gardenDismissFor), item.Title
		case "off":
			m.State, m.Title = overview.StateOff, item.Title
		}
		err = a.deps.Overview.Put(ctx, m)
	}
	if err != nil {
		a.logger().Error("admin: overview mark failed", "key", item.Key, "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgDashMarkSaveFailed)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
