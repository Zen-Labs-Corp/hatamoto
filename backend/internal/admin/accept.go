package admin

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/user"
)

var (
	msgAcceptTitle  = i18n.AM("admin.auth.accept_title", "Accept your invitation")
	msgAcceptFailed = i18n.AM("admin.auth.accept_failed", "We could not create your account. Try again.")
	// msgAuthPasswordShort is the admin's own wording of auth.ErrPasswordShort (same English).
	msgAuthPasswordShort = i18n.AM("admin.auth.password_short", "Password must be at least {n} characters.")
	msgCommonName        = i18n.AM("admin.common.name", "Name")
)

// Text read only by the accept template.
var (
	_ = i18n.AM("admin.auth.accept_joining_as", "You are joining as")
	_ = i18n.AM("admin.auth.accept_joining_with", "with")
	_ = i18n.AM("admin.auth.choose_password", "Choose a password")
	_ = i18n.AM("admin.auth.accept_repeat", "Repeat the password")
	_ = i18n.AM("admin.auth.password_hint", "At least 12 characters.")
	_ = i18n.AM("admin.auth.create_account", "Create account")
	_ = i18n.AM("admin.auth.account_exists_title", "You already have an account")
	_ = i18n.AM("admin.auth.account_exists_body", "An account with this email address already exists. Sign in to continue.")
	_ = i18n.AM("admin.auth.invite_gone_title", "This invitation no longer works")
	_ = i18n.AM("admin.auth.invite_gone_body", "Invitations work once and expire after seven days. Ask an owner to send a new one.")
)

// passwordShort is the too-short sentence in r's admin language.
func (a *Admin) passwordShort(r *http.Request) string {
	return a.T(r, msgAuthPasswordShort, i18n.A("n", strconv.Itoa(auth.MinPasswordLen)))
}

type acceptData struct {
	Token, Email, Role, Name string
	Valid                    bool
	Exists                   bool
	Error, Match             string
}

func (a *Admin) mountAccept(public *httpx.Group) {
	public.HandleFunc("GET /accept", a.handleAcceptForm)
	public.HandleFunc("POST /accept", a.handleAccept)
}

func (a *Admin) handleAcceptForm(w http.ResponseWriter, r *http.Request) {
	noReferrer(w)
	token := r.URL.Query().Get("token")
	d := acceptData{Token: token}
	if a.deps.Tokens != nil {
		if inv, err := a.deps.Tokens.PeekInvite(r.Context(), token); err == nil {
			d.Valid, d.Email, d.Role = true, inv.Email, string(inv.Role)
		}
	}
	v := a.newViewT(w, r, msgAcceptTitle)
	v.Data = d
	a.Render(w, r, http.StatusOK, "auth/accept", v)
}

func (a *Admin) handleAccept(w http.ResponseWriter, r *http.Request) {
	noReferrer(w)
	token := r.PostFormValue("token")
	name := strings.TrimSpace(r.PostFormValue("name"))
	pw, confirm := r.PostFormValue("password"), r.PostFormValue("confirm")
	render := func(status int, d acceptData) {
		v := a.newViewT(w, r, msgAcceptTitle)
		v.Data = d
		a.Render(w, r, status, "auth/accept", v)
	}
	if a.deps.Tokens == nil {
		render(http.StatusOK, acceptData{Token: token})
		return
	}
	inv, err := a.deps.Tokens.PeekInvite(r.Context(), token)
	if err != nil {
		render(http.StatusOK, acceptData{Token: token})
		return
	}
	d := acceptData{Token: token, Valid: true, Email: inv.Email, Role: string(inv.Role), Name: name}
	switch {
	case len(pw) < auth.MinPasswordLen:
		d.Error = a.passwordShort(r)
		render(http.StatusUnprocessableEntity, d)
		return
	case pw != confirm:
		d.Match = a.T(r, msgAuthNoMatch)
		render(http.StatusUnprocessableEntity, d)
		return
	}
	u, err := a.deps.Tokens.ConsumeInvite(r.Context(), token, name, pw)
	switch {
	case errors.Is(err, user.ErrEmailAlreadyExists):
		render(http.StatusOK, acceptData{Token: token, Exists: true})
		return
	case errors.Is(err, auth.ErrTokenInvalid):
		render(http.StatusOK, acceptData{Token: token})
		return
	case err != nil:
		a.logger().Error("accept invite failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgAcceptFailed)
		return
	}
	a.auditUserEvent(r, u, AuditUserInviteAccepted, map[string]any{"role": string(u.Role)})
	a.signInAfter(w, r, u, SignInInvite, msgAuthWelcome)
}

// auditUserEvent records an action on the user's own account from a public
// page (invite acceptance, reset link), so the actor is that user and not a
// signed-in session.
func (a *Admin) auditUserEvent(r *http.Request, u *user.User, action string, detail map[string]any) {
	if a.deps.Audit == nil {
		return
	}
	a.deps.Audit(r.Context(), AuditEvent{
		ActorID: u.ID.String(), Actor: u.Email, ActorKind: audit.KindUser,
		Action: action, Target: u.Email, Detail: detail,
		IP: middleware.GetClientIP(r), UserAgent: r.UserAgent(), RequestID: r.Header.Get("X-Request-ID"),
	})
}
