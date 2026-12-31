package admin

import (
	"net/http"
	"strconv"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
)

var (
	msgErrBackAdmin     = i18n.AM("admin.error.back_admin", "Back to the admin")
	msgErrGoSignIn      = i18n.AM("admin.error.go_sign_in", "Go to sign in")
	msgErrTryAgain      = i18n.AM("admin.error.try_again", "Try again")
	msgErrSomething     = i18n.AM("admin.error.something_wrong", "Something went wrong")
	msgErrNotFound      = i18n.AM("admin.error.not_found", "Page not found")
	msgErrNoAddress     = i18n.AM("admin.error.no_address", "That address does not exist in the admin.")
	msgErrNotAllowed    = i18n.AM("admin.error.not_allowed", "Not allowed")
	msgErrRoleDenied    = i18n.AM("admin.error.role_denied", "Your role does not have access to this page.")
	msgErrInternal      = i18n.AM("admin.error.internal", "internal error")
	msgErrNotAvailable  = i18n.AM("admin.error.not_available", "Not available")
	msgErrNotFoundShort = i18n.AM("admin.error.not_found_short", "Not found")
	msgErrBodyTooLarge  = i18n.AM("admin.error.body_too_large", "request body too large")
)

// errorData feeds the full-page error: Code and Icon draw the status on hm/empty, Actions are
// the way back (secondary) and the optional retry (primary).
type errorData struct {
	Heading, Message, Code, Icon string
	Actions                      []ui.Button
}

// errorIcon picks the icon for a status: a missing page, a refused one, anything else.
func errorIcon(status int) string {
	switch status {
	case http.StatusNotFound:
		return "search"
	case http.StatusForbidden:
		return "lock"
	}
	return "alert"
}

// Error answers with an error page, or, for an htmx fragment request, a toast
// plus HX-Reswap: none so the current page stays put.
func (a *Admin) Error(w http.ResponseWriter, r *http.Request, status int, heading, message string) {
	a.ErrorBack(w, r, status, heading, message, a.landing(), "")
}

// errorT is Error with catalog ids, both read in r's admin language.
func (a *Admin) errorT(w http.ResponseWriter, r *http.Request, status int, headingID, messageID string, args ...i18n.Arg) {
	l := a.requestLocalizer(r)
	a.Error(w, r, status, l.T(headingID), l.T(messageID, args...))
}

// httpErrorT is http.Error with a catalog id.
func (a *Admin) httpErrorT(w http.ResponseWriter, r *http.Request, status int, id string) {
	http.Error(w, a.T(r, id), status)
}

// errorBackT is ErrorBack with catalog ids, all read in r's admin language.
func (a *Admin) errorBackT(w http.ResponseWriter, r *http.Request, status int, headingID, messageID, back, backLabelID string, args ...i18n.Arg) {
	l := a.requestLocalizer(r)
	a.ErrorBack(w, r, status, l.T(headingID), l.T(messageID, args...), back, l.T(backLabelID))
}

// ErrorBack is Error with a way back that suits the screen the error is on.
func (a *Admin) ErrorBack(w http.ResponseWriter, r *http.Request, status int, heading, message, back, backLabel string) {
	a.errorPage(w, r, status, heading, message, back, backLabel, "")
}

// errorPage renders the error page; retry, when set, is the address a "Try
// again" button reloads (a screen that may work in a moment).
func (a *Admin) errorPage(w http.ResponseWriter, r *http.Request, status int, heading, message, back, backLabel, retry string) {
	if isFragment(r) {
		w.Header().Set("HX-Reswap", "none")
		Toast(w, "error", fullStop(heading)+" "+fullStop(message))
		w.WriteHeader(status)
		return
	}
	v := a.NewView(w, r, heading)
	page := "errors/error"
	if v.User == nil {
		page = "errors/bare"
		back, backLabel = a.adminPath+"/login", v.T(msgErrGoSignIn)
	}
	if backLabel == "" {
		backLabel = v.T(msgErrBackAdmin)
	}
	back1 := ui.Button{Label: backLabel, Href: back, Variant: "primary"}
	actions := []ui.Button{back1}
	if retry != "" {
		back1.Variant = ""
		actions = []ui.Button{back1, {Label: v.T(msgErrTryAgain), Href: retry, Variant: "primary"}}
	}
	v.Data = errorData{Heading: heading, Message: message, Code: strconv.Itoa(status), Icon: errorIcon(status), Actions: actions}
	a.Render(w, r, status, page, v)
}
