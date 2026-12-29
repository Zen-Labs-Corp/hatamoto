package admin

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/user"
)

var (
	msgAuthResetTitle    = i18n.AM("admin.auth.reset_title", "Reset your password")
	msgAuthCheckEmail    = i18n.AM("admin.auth.forgot_sent_title", "Check your email")
	msgAuthNewPassword   = i18n.AM("admin.auth.reset_new_title", "Choose a new password")
	msgAuthNoMatch       = i18n.AM("admin.auth.passwords_differ", "The passwords do not match.")
	msgAuthResetFailed   = i18n.AM("admin.auth.reset_failed", "We could not change the password. Try again.")
	msgAuthResetSignedIn = i18n.AM("admin.auth.reset_signed_in", "Password updated. You are signed in.")
	msgAuthResetSignIn   = i18n.AM("admin.auth.reset_sign_in", "Password updated. Sign in with your new password.")
	msgAuthWelcome       = i18n.AM("admin.auth.welcome", "Welcome. Your account is ready.")

	// Text read only by the forgot and reset templates.
	_ = i18n.AM("admin.auth.forgot_sent_body", "If that address has an account, we sent a link to choose a new password. It works once and expires in an hour.")
	_ = i18n.AM("admin.auth.forgot_no_mail", "Email is not set up on this site, so we cannot send a reset link. Ask an owner to run this command:")
	_ = i18n.AM("admin.auth.your_email", "Your email")
	_ = i18n.AM("admin.auth.forgot_help", "We fill it into the command below.")
	_ = i18n.AM("admin.auth.show_command", "Show the command")
	_ = i18n.AM("admin.auth.command", "Command")
	_ = i18n.AM("admin.auth.forgot_intro", "Enter the email address of your account and we will send you a link.")
	_ = i18n.AM("admin.auth.send_link", "Send reset link")
	_ = i18n.AM("admin.auth.back_to_sign_in", "Back to sign in")
	_ = i18n.AM("admin.auth.reset_intro", "Use at least 12 characters. Signing in again is required on other devices.")
	_ = i18n.AM("admin.auth.new_password", "New password")
	_ = i18n.AM("admin.auth.repeat_password", "Repeat the new password")
	_ = i18n.AM("admin.auth.save_password", "Save password")
	_ = i18n.AM("admin.auth.link_dead_title", "This link no longer works")
	_ = i18n.AM("admin.auth.link_dead_body", "Reset links work once and expire after an hour.")
	_ = i18n.AM("admin.auth.ask_new_link", "Ask for a new link")
)

type forgotData struct {
	Configured bool
	Sent       bool
	Email      string
	// Command is the CLI line to run when email is off, filled with the address
	// typed in (GET /admin/forgot?email=), or a placeholder.
	Command string
}

// safeEmail matches addresses that are safe to show inside a shell command: no
// quotes, spaces or shell metacharacters.
var safeEmail = regexp.MustCompile(`^[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+$`)

func resetCommand(addr string) string {
	if !safeEmail.MatchString(addr) {
		addr = "you@example.com"
	}
	return "hatamoto user reset-password --email " + addr
}

type resetData struct {
	Token string
	Valid bool
	Error string // password field
	Match string // confirm field
}

func (a *Admin) mountRecovery(public *httpx.Group) {
	public.HandleFunc("GET /forgot", a.handleForgotForm)
	public.HandleFunc("POST /forgot", a.handleForgot)
	public.HandleFunc("GET /reset", a.handleResetForm)
	public.HandleFunc("POST /reset", a.handleReset)
}

func (a *Admin) mailConfigured() bool { return a.deps.Mailer != nil && a.deps.Mailer.IsConfigured() }

// noReferrer keeps one-time tokens out of Referer headers.
func noReferrer(w http.ResponseWriter) { w.Header().Set("Referrer-Policy", "no-referrer") }

func (a *Admin) handleForgotForm(w http.ResponseWriter, r *http.Request) {
	v := a.newViewT(w, r, msgAuthResetTitle)
	addr := strings.TrimSpace(r.URL.Query().Get("email"))
	v.Data = forgotData{Configured: a.mailConfigured(), Email: addr, Command: resetCommand(addr)}
	a.Render(w, r, http.StatusOK, "auth/forgot", v)
}

// handleForgot always answers the same thing, whether or not the address has an
// account. The lookup and send run in the background so the response time does
// not tell either.
func (a *Admin) handleForgot(w http.ResponseWriter, r *http.Request) {
	addr := strings.TrimSpace(r.PostFormValue("email"))
	d := forgotData{Configured: a.mailConfigured(), Sent: true, Email: addr}
	if d.Configured && addr != "" && a.deps.Finder != nil && a.deps.Tokens != nil {
		if base := a.siteAddress(r); base != "" {
			ctx := context.WithoutCancel(r.Context())
			go a.sendReset(ctx, addr, base, middleware.GetClientIP(r))
		} else {
			// The page answers the same either way (no account oracle); the
			// operator finds the reason here.
			a.logger().Warn("password reset not emailed: no site address configured (set PUBLIC_BASE_URL or Settings > Site)")
		}
	}
	v := a.newViewT(w, r, msgAuthCheckEmail)
	v.Data = d
	a.Render(w, r, http.StatusOK, "auth/forgot", v)
}

func (a *Admin) sendReset(ctx context.Context, addr, base, ip string) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	u, err := a.deps.Finder.GetByEmail(ctx, addr)
	if err != nil {
		return
	}
	token, err := a.deps.Tokens.IssueReset(ctx, u.ID)
	if err != nil {
		if !errors.Is(err, auth.ErrResetThrottle) {
			a.logger().Error("issue reset token failed", "err", err)
		}
		return
	}
	err = a.deps.Mailer.SendPasswordReset(ctx, u.Email, email.ResetMailData{
		SiteName: a.siteName(ctx), URL: base + a.adminPath + "/reset?token=" + token, ExpiresIn: "1 hour",
	})
	if err != nil {
		a.logger().Error("send reset email failed", "err", err)
	}
	a.logger().Info("password reset requested", "ip", ip)
}

func (a *Admin) siteName(ctx context.Context) string {
	if a.deps.Site != nil {
		if cfg, err := a.deps.Site.Get(ctx); err == nil && cfg != nil && cfg.CompanyName != "" {
			return cfg.CompanyName
		}
	}
	if a.deps.SiteNameFallback != "" {
		return a.deps.SiteNameFallback
	}
	return "Hatamoto"
}

// siteAddress is the configured public origin ("" when the owner has not set
// one). Emailed links are built from it and nothing else: a Host or
// X-Forwarded-Host header is attacker-controlled on /admin/forgot.
func (a *Admin) siteAddress(r *http.Request) string {
	if a.deps.BaseURL == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(a.deps.BaseURL(r)), "/")
}

// requestOrigin is the origin the signed-in owner is browsing. It is only used
// for a link shown on screen to an authenticated owner (never emailed), so a
// forged header would only point the owner's own copy of the link elsewhere.
func (a *Admin) requestOrigin(r *http.Request) string {
	scheme, host := "http", r.Host
	if isHTTPS(r) {
		scheme = "https"
	}
	if middleware.IsTrustedProxy(r.RemoteAddr) {
		if h := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); h != "" {
			host = h
		}
	}
	return scheme + "://" + host
}

func (a *Admin) handleResetForm(w http.ResponseWriter, r *http.Request) {
	noReferrer(w)
	token := r.URL.Query().Get("token")
	v := a.newViewT(w, r, msgAuthNewPassword)
	v.Data = resetData{Token: token, Valid: a.deps.Tokens != nil && a.deps.Tokens.ResetValid(r.Context(), token)}
	a.Render(w, r, http.StatusOK, "auth/reset", v)
}

func (a *Admin) handleReset(w http.ResponseWriter, r *http.Request) {
	noReferrer(w)
	token := r.PostFormValue("token")
	pw, confirm := r.PostFormValue("password"), r.PostFormValue("confirm")
	render := func(status int, d resetData) {
		v := a.newViewT(w, r, msgAuthNewPassword)
		v.Data = d
		a.Render(w, r, status, "auth/reset", v)
	}
	switch {
	case len(pw) < auth.MinPasswordLen:
		render(http.StatusUnprocessableEntity, resetData{Token: token, Valid: true, Error: sentence(auth.ErrPasswordShort.Error())})
		return
	case pw != confirm:
		render(http.StatusUnprocessableEntity, resetData{Token: token, Valid: true, Match: a.T(r, msgAuthNoMatch)})
		return
	}
	if a.deps.Tokens == nil {
		render(http.StatusOK, resetData{Token: token})
		return
	}
	u, err := a.deps.Tokens.ConsumeReset(r.Context(), token, pw)
	if err != nil {
		if errors.Is(err, auth.ErrTokenInvalid) {
			render(http.StatusOK, resetData{Token: token})
			return
		}
		a.logger().Error("reset failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgAuthResetFailed)
		return
	}
	a.auditUserEvent(r, u, AuditUserPasswordReset, map[string]any{"via": "admin"})
	a.signInAfter(w, r, u, SignInReset, msgAuthResetSignedIn)
}

// signInAfter starts a session for u (after reset or invite acceptance) and
// lands on the admin home with a flash message.
func (a *Admin) signInAfter(w http.ResponseWriter, r *http.Request, u *user.User, method, messageID string) {
	// The user just signed in: their own language, then the site default.
	// ConsumeReset does not return the language, so read it from the user store.
	pref := a.userLanguage(r.Context(), u)
	token, err := a.deps.Auth.IssueSession(r.Context(), u.ID, r.UserAgent(), middleware.GetClientIP(r))
	if errors.Is(err, auth.ErrSecondFactorRequired) {
		// The password is saved; this user still owes the second step.
		a.SetFlash(w, r, "success", a.localizerWith(r, pref).T(msgAuthResetSignIn))
		http.Redirect(w, r, a.adminPath+"/login", http.StatusSeeOther)
		return
	}
	if err != nil {
		a.logger().Error("issue session failed", "err", err)
		http.Redirect(w, r, a.adminPath+"/login", http.StatusSeeOther)
		return
	}
	a.auditSignIn(r, u.ID.String(), u.Email, method, nil)
	a.setSession(w, r, token)
	a.SetFlash(w, r, "success", a.localizerWith(r, pref).T(messageID))
	http.Redirect(w, r, a.landing(), http.StatusSeeOther)
}

// userLanguage is u's own admin language ("" for none). The user a token
// service returns carries no Language, so the stored user is read by id.
func (a *Admin) userLanguage(ctx context.Context, u *user.User) string {
	if u.Language != nil {
		return *u.Language
	}
	if a.deps.Users == nil {
		return ""
	}
	full, err := a.deps.Users.GetByID(database.WithSuperadmin(ctx), u.ID)
	if err != nil || full.Language == nil {
		return ""
	}
	return *full.Language
}
