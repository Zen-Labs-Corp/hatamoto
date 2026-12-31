package admin

import (
	"context"
	"net/http"
	"time"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/httpx"
)

const historyRel = "/history"

// HistoryReader is the site history the History page lists; *history.Store
// implements it.
type HistoryReader interface {
	Timeline(ctx context.Context, q history.TimelineQuery) (history.TimelinePage, error)
	Earliest(ctx context.Context) (time.Time, bool, error)
}

// mountHistory adds the owner-only History page and date-to-instant entry. It asks the same
// action as the past-view entry on the public site.
func (a *Admin) mountHistory(authed *httpx.Group) {
	g := authed.Group("", a.RequireCan(authz.ActionAuditRead))
	if a.deps.History != nil {
		g.HandleFunc("GET "+historyRel, a.handleHistory)
	}
	if a.deps.History != nil && a.deps.HistoryRestore != nil {
		g.HandleFunc("GET "+historyRestoreRel, a.handleHistoryRestore)
		g.HandleFunc("POST "+historyRestoreRel, a.handleHistoryRestoreApply)
	}
	if a.deps.AsOfLink != nil {
		g.HandleFunc("GET "+historyRel+"/view", a.handleHistoryView)
	}
}

// viewOnDate turns a day and an optional time (HH:MM) in loc into an instant.
// An empty time means 23:59; a future instant is now. ok is false for a bad
// day or time.
func viewOnDate(day, clock string, loc *time.Location, now time.Time) (time.Time, bool) {
	d, ok := parseDay(day, loc)
	if !ok {
		return time.Time{}, false
	}
	if clock == "" {
		clock = "23:59"
	}
	hm, err := time.Parse("15:04", clock)
	if err != nil {
		return time.Time{}, false
	}
	t := time.Date(d.Year(), d.Month(), d.Day(), hm.Hour(), hm.Minute(), 0, 0, loc)
	if t.After(now) {
		t = now
	}
	return t, true
}

func (a *Admin) handleHistoryView(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	t, ok := viewOnDate(q.Get("date"), q.Get("time"), a.siteLocation(r.Context()), time.Now())
	if !ok {
		a.Error(w, r, http.StatusBadRequest, "Pick a date", "Choose a day, and a time if you like, to see the site as it was.")
		return
	}
	http.Redirect(w, r, a.deps.AsOfLink(t, "/"), http.StatusSeeOther)
}
