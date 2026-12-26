package admin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/middleware"
)

// loginMessage is the only thing a failed sign-in says: bad password, unknown
// address and locked account are indistinguishable.
const loginMessage = "Invalid email or password."

type loginData struct {
	Email, Next string
	// Status is the one message above the fields: a failed sign-in or an expired session.
	Status *Flash
	// DemoLogin is the public demo's sign-in (nil outside demo mode).
	DemoLogin *demoLogin
	// Passkeys shows the "Sign in with a passkey" button (passkey sign-in is on).
	Passkeys bool
	// Providers are the "Continue with ..." buttons of the registered sign-in providers.
	Providers []providerButton
}

type providerButton struct{ Name, Href string }

// providerButtons lists the registered sign-in providers as links to their
// start route; none when no provider is available.
func (a *Admin) providerButtons(ctx context.Context, next string) []providerButton {
	if a.deps.ProviderSignIn == nil {
		return nil
	}
	var out []providerButton
	for _, p := range a.deps.ProviderSignIn.Providers(ctx) {
		href := a.url("login/provider/" + p.ID + "/start")
		if next != "" {
			href += "?next=" + url.QueryEscape(next)
		}
		out = append(out, providerButton{Name: p.Name, Href: href})
	}
	return out
}

type demoLogin struct{ Email, Password string }

// demoLoginData is the login the demo shows on the sign-in page.
func (a *Admin) demoLoginData() *demoLogin {
	if !a.deps.Demo.ShowLogin() {
		return nil
	}
	return &demoLogin{Email: a.deps.Demo.LoginEmail, Password: a.deps.Demo.LoginPassword}
}

// HasStatus tells the template to tie the inputs to the status line with aria-describedby.
func (d loginData) HasStatus() bool { return d.Status != nil }

func (a *Admin) mountLogin(public, authed *httpx.Group) {
	public.HandleFunc("GET /login", a.handleLoginForm)
	public.HandleFunc("POST /login", a.handleLogin)
	public.HandleFunc("GET /login/2fa", a.handleTwoStepForm)
	public.HandleFunc("POST /login/2fa", a.handleTwoStep)
	public.HandleFunc("POST /login/passkey/begin", a.handlePasskeyBegin)
	public.HandleFunc("POST /login/passkey/finish", a.handlePasskeyFinish)
	public.HandleFunc("GET /login/provider/{id}/start", a.handleProviderStart)
	public.HandleFunc("GET /login/provider/{id}/callback", a.handleProviderCallback)
	authed.HandleFunc("POST /logout", a.handleLogout)
}

// nextParam reads the post-login target, also accepting the "redirect" name the
// Next login used.
func (a *Admin) nextParam(r *http.Request) string {
	for _, k := range []string{"next", "redirect"} {
		if n := SafeNextFor(a.adminPath, r.FormValue(k)); n != "" {
			return n
		}
	}
	return ""
}

func (a *Admin) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if a.deps.NeedsSetup != nil && a.deps.NeedsSetup(ctx) {
		http.Redirect(w, r, a.adminPath+"/setup", http.StatusSeeOther)
		return
	}
	next := a.nextParam(r)
	if _, _, ok := a.authenticate(r); ok {
		if next == "" {
			next = a.landing()
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
		return
	}
	d := loginData{Next: next, DemoLogin: a.demoLoginData(), Passkeys: a.passkeysOn(), Providers: a.providerButtons(r.Context(), next)}
	if r.URL.Query().Get("expired") == "1" {
		d.Status = &Flash{Kind: "info", Message: "Your session expired. Sign in again."}
	}
	v := a.NewView(w, r, "Sign in")
	v.Data = d
	a.Render(w, r, http.StatusOK, "auth/login", v)
}

func (a *Admin) handleLogin(w http.ResponseWriter, r *http.Request) {
	email := strings.TrimSpace(r.PostFormValue("email"))
	password := r.PostFormValue("password")
	next := a.nextParam(r)
	if a.deps.Auth == nil {
		a.Error(w, r, http.StatusServiceUnavailable, "Sign-in unavailable", "The server is not ready.")
		return
	}
	if ps, ok := a.deps.Auth.(PasswordStep); ok && a.deps.TwoFactor != nil {
		a.handleLoginTwoStep(w, r, ps, email, password, next)
		return
	}
	u, token, err := a.deps.Auth.LoginSession(r.Context(), email, password, r.UserAgent(), middleware.GetClientIP(r))
	if err != nil {
		a.loginFailed(w, r, err, email, next)
		return
	}
	if u != nil {
		a.auditSignIn(r, u.ID.String(), u.Email, SignInPassword, nil)
	}
	a.finishSignIn(w, r, token, next)
}

// finishSignIn sets the session cookie and sends the user on.
func (a *Admin) finishSignIn(w http.ResponseWriter, r *http.Request, token, next string) {
	a.setSession(w, r, token)
	if next == "" {
		next = a.landing()
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// credentialRefusal reports whether err is a refused sign-in (wrong, unknown,
// disabled or locked) rather than a fault, and the audit reason for it.
func credentialRefusal(err error) (reason string, refused bool) {
	switch {
	case errors.Is(err, auth.ErrAccountLocked):
		return ReasonLocked, true
	case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrUserNotFound), errors.Is(err, auth.ErrUserDisabled), errors.Is(err, auth.ErrSecondFactorRequired):
		return ReasonCredentials, true
	}
	return "", false
}

// loginFailed answers a failed password step: the neutral message for every
// credential problem, a log line and 500 for anything else.
func (a *Admin) loginFailed(w http.ResponseWriter, r *http.Request, err error, email, next string) {
	switch {
	case errors.Is(err, auth.ErrAccountLocked):
		a.logger().Info("login attempt on locked account", "ip", middleware.GetClientIP(r))
		fallthrough
	case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrUserNotFound), errors.Is(err, auth.ErrUserDisabled), errors.Is(err, auth.ErrSecondFactorRequired):
		if reason, _ := credentialRefusal(err); email != "" {
			// Same row for a known and an unknown address: the actor is a keyed hash.
			a.auditSignInFailed(r, "", a.failedActor(email), reason, nil)
		}
		v := a.NewView(w, r, "Sign in")
		v.Data = loginData{Email: email, Next: next, DemoLogin: a.demoLoginData(), Passkeys: a.passkeysOn(), Providers: a.providerButtons(r.Context(), next), Status: &Flash{Kind: "error", Message: loginMessage}}
		a.Render(w, r, http.StatusUnprocessableEntity, "auth/login", v)
	case errors.Is(err, context.Canceled):
		// The client left (or was dropped while queued for a hash): nothing to answer.
		a.logger().Debug("sign-in abandoned", "err", err)
	default:
		a.logger().Error("login failed", "err", err)
		a.Error(w, r, http.StatusInternalServerError, "Something went wrong", "We could not sign you in. Try again in a moment.")
	}
}

// handleLogout revokes this session (every session of the user with all=1) and
// clears both cookies. It is POST-only so a prefetched link cannot sign anyone out.
func (a *Admin) handleLogout(w http.ResponseWriter, r *http.Request) {
	var grantErr error
	if s := sessionFrom(r.Context()); s != nil && a.deps.Sessions != nil {
		var err error
		all := r.PostFormValue("all") == "1" && s.UserID != nil
		if u := userFrom(r.Context()); u != nil {
			a.auditSignOut(r, u.ID, u.Email, all)
		}
		if all {
			err = a.deps.Sessions.RevokeAllForUser(r.Context(), *s.UserID)
			grantErr = a.revokeGrants(r, *s.UserID, "sign_out_all")
		} else {
			err = a.deps.Sessions.Revoke(r.Context(), s.ID)
		}
		if err != nil {
			a.logger().Error("logout revoke failed", "err", err)
		}
	}
	// Drops cached admin pages and recovery copies. Browsers honour it on HTTPS
	// and localhost; it also clears public-page storage for the origin, by design.
	w.Header().Set("Clear-Site-Data", `"cache", "storage"`)
	a.clearSession(w, r)
	if grantErr != nil {
		a.Error(w, r, http.StatusInternalServerError, "Signed out, but MCP clients are still connected", "Every session ended, but connected MCP clients could not be disconnected. Sign in and try again, or ask an owner.")
		return
	}
	http.Redirect(w, r, a.adminPath+"/login", http.StatusSeeOther)
}
