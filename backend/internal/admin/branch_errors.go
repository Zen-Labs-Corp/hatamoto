package admin

import (
	"errors"
	"net/http"

	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the branch conflict answer.
var (
	msgBranchStaleTitle = i18n.AM("admin.branch.stale_title", "Someone saved first")
	msgBranchStale      = i18n.AM("admin.branch.stale", "{name} saved this on the branch at {time}. Reload to see their version.")
	msgBranchGoneTitle  = i18n.AM("admin.branch.gone_title", "Branch closed")
	msgBranchGone       = i18n.AM("admin.branch.gone", "This branch was merged or discarded. Switch to Live. Nothing was saved.")
	msgBranchRemoved    = i18n.AM("admin.branch.removed", "This was removed from the branch. Reload to see the current version.")
	msgBranchSomeone    = i18n.AM("admin.branch.someone", "Someone")
)

// branchAnswer is the 409 text for err: the heading and the message, or ok false when err is not a branch refusal.
func (a *Admin) branchAnswer(r *http.Request, err error) (title, message string, ok bool) {
	var stale *changeset.BranchStaleError
	switch {
	case errors.As(err, &stale) && stale.SavedBy == nil && stale.SavedAt.IsZero():
		return a.T(r, msgBranchStaleTitle), a.T(r, msgBranchRemoved), true
	case errors.As(err, &stale):
		name := a.userLabel(r, stale.SavedBy)
		if name == "" {
			name = a.T(r, msgBranchSomeone)
		}
		when := fmtDateTime(stale.SavedAt.In(a.siteLocation(r.Context())))
		return a.T(r, msgBranchStaleTitle), a.T(r, msgBranchStale, i18n.Arg{Name: "name", Value: name}, i18n.Arg{Name: "time", Value: when}), true
	case errors.Is(err, changeset.ErrBranchClosed), errors.Is(err, branch.ErrNotOpen):
		return a.T(r, msgBranchGoneTitle), a.T(r, msgBranchGone), true
	case errors.Is(err, ErrBranchUnsupported):
		return a.T(r, msgBranchLiveOnlyTitle), a.T(r, msgBranchLiveOnly), true
	}
	return "", "", false
}

// branchRefused writes the branch answer for err and reports whether it did: a stale item (409, names who saved
// last), a closed branch (409) or an operation a branch cannot carry (409, "Switch to Live to change this."). A fetch request gets JSON.
func (a *Admin) branchRefused(w http.ResponseWriter, r *http.Request, err error) bool {
	title, message, ok := a.branchAnswer(r, err)
	if !ok {
		return false
	}
	if fetchMode(r) {
		a.writeJSON(w, http.StatusConflict, map[string]string{"code": "conflict", "error": message})
		return true
	}
	a.Error(w, r, http.StatusConflict, title, message)
	return true
}
