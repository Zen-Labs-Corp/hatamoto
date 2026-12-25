package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/middleware"
)

const (
	asOfCookie    = "hm_as_of"
	asOfTTL       = 2 * time.Hour
	asOfEntryPath = "/-/as-of"
	asOfParam     = "when" // ?when=<RFC 3339 time>|off
)

// asOfEarliest is the earliest time the cookie carries; it is far inside the range of UnixNano.
var asOfEarliest = time.Unix(0, 0).UTC()

// asOfGate decides whether a request renders the site as of a past time: a signed,
// short-lived cookie naming the time and the user, plus a live owner or superadmin session.
type asOfGate struct {
	key      []byte
	validate middleware.SessionValidator
	secure   func(*http.Request) bool
	now      func() time.Time

	sources *asOfCache // sources by time and theme
	themeAt func(ctx context.Context, at time.Time) (asOfTheme, error)
	build   func(ctx context.Context, at time.Time, th asOfTheme) (*asOfSource, error)
	logger  *slog.Logger
}

// newAsOfGate returns nil when there is no secret to sign with or no way to check a session.
func (s *Server) newAsOfGate() *asOfGate {
	validate := s.validateSession
	if validate == nil && s.authService != nil {
		validate = s.authService.ValidateSession // admin kind only, like the other cookie checks
	}
	if s.cfg.Secret == "" || validate == nil {
		return nil
	}
	tp := &themePreview{secureCookie: s.cfg.AdminCookieSecure}
	return &asOfGate{
		key:      previewKeyFor(s.cfg.Secret, "hatamoto/as-of"),
		validate: validate,
		secure:   tp.cookieSecure,
		now:      time.Now,
		sources:  &asOfCache{now: time.Now},
		themeAt:  s.defaultThemeAt,
		build: func(ctx context.Context, at time.Time, th asOfTheme) (*asOfSource, error) {
			return s.asOfSourceFor(ctx, at, th)
		},
		logger: s.logger,
	}
}

func (g *asOfGate) mac(payload string) string {
	m := hmac.New(sha256.New, g.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// sign returns the cookie value that shows the site as of at to user uid until exp.
func (g *asOfGate) sign(at time.Time, uid uuid.UUID, exp time.Time) string {
	payload := strconv.FormatInt(at.UnixNano(), 10) + "|" + strconv.FormatInt(exp.Unix(), 10) + "|" + uid.String()
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + g.mac(payload)
}

// parse checks a cookie value: signature, expiry and that at is not in the future.
func (g *asOfGate) parse(tok string) (at time.Time, uid uuid.UUID, ok bool) {
	enc, sig, found := strings.Cut(tok, ".")
	if !found {
		return time.Time{}, uuid.Nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	payload := string(raw)
	if !hmac.Equal([]byte(sig), []byte(g.mac(payload))) {
		return time.Time{}, uuid.Nil, false
	}
	parts := strings.Split(payload, "|")
	if len(parts) != 3 {
		return time.Time{}, uuid.Nil, false
	}
	nanos, err1 := strconv.ParseInt(parts[0], 10, 64)
	exp, err2 := strconv.ParseInt(parts[1], 10, 64)
	id, err3 := uuid.Parse(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return time.Time{}, uuid.Nil, false
	}
	now := g.now()
	at = time.Unix(0, nanos).UTC()
	if now.Unix() > exp || at.After(now) {
		return time.Time{}, uuid.Nil, false
	}
	return at, id, true
}

// asOfPresent is the zero-alloc precheck: any Cookie header carrying the as-of cookie.
func asOfPresent(r *http.Request) bool {
	for _, v := range r.Header.Values("Cookie") {
		if strings.Contains(v, asOfCookie+"=") {
			return true
		}
	}
	return false
}

// adminClaims resolves the request's session cookie to an owner or superadmin.
func (g *asOfGate) adminClaims(r *http.Request) (*auth.Claims, bool) {
	c, err := r.Cookie(auth.SessionCookieName)
	if err != nil || c.Value == "" {
		return nil, false
	}
	claims, err := g.validate(r.Context(), c.Value)
	if err != nil || claims == nil {
		return nil, false
	}
	if !claims.IsSuperadmin {
		ok, err := authz.Can(r.Context(), authzsubject.ForSession(claims.UserID.String(), claims.Role), authz.ActionAuditRead, authz.Object{})
		if err != nil || !ok {
			return nil, false
		}
	}
	return claims, true
}

// verify returns T when the cookie verifies and the session cookie resolves to the
// cookie's user with role owner or superadmin. ok false means live, silently.
func (g *asOfGate) verify(r *http.Request) (time.Time, bool) {
	if g == nil || !asOfPresent(r) {
		return time.Time{}, false
	}
	c, err := r.Cookie(asOfCookie)
	if err != nil {
		return time.Time{}, false
	}
	at, uid, ok := g.parse(c.Value)
	if !ok {
		return time.Time{}, false
	}
	claims, ok := g.adminClaims(r)
	if !ok || claims.UserID != uid {
		return time.Time{}, false
	}
	return at, true
}

// handleAsOfEntry sets (when=<RFC 3339 time>) or clears (when=off) the as-of cookie for an
// owner or superadmin, then redirects to next.
func (s *Server) handleAsOfEntry(w http.ResponseWriter, r *http.Request) {
	g := s.asOf
	if g == nil {
		http.NotFound(w, r)
		return
	}
	claims, ok := g.adminClaims(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	c := &http.Cookie{Name: asOfCookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: g.secure(r)}
	if q.Get(asOfParam) == "off" {
		c.MaxAge = -1
	} else {
		at, err := time.Parse(time.RFC3339, q.Get(asOfParam))
		now := g.now()
		if err != nil || at.After(now) {
			http.Error(w, "when must be a past time in RFC 3339 format", http.StatusBadRequest)
			return
		}
		// UnixNano wraps outside 1678-2262, and history starts later than 1970 anyway.
		at = at.UTC()
		if at.Before(asOfEarliest) {
			at = asOfEarliest
		}
		c.Value = g.sign(at, claims.UserID, now.Add(asOfTTL))
		c.MaxAge = int(asOfTTL.Seconds())
	}
	http.SetCookie(w, c)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, localRedirectTarget(q.Get("next")), http.StatusSeeOther)
}

// localRedirectTarget rebuilds a same-site target from the parsed path and query of next,
// so the redirect location never carries the raw request string and always starts
// with a single "/".
func localRedirectTarget(next string) string {
	u, err := url.Parse(safeLocalPath(next))
	if err != nil {
		return "/"
	}
	return "/" + strings.TrimLeft(u.EscapedPath(), "/\\") + queryOf(u)
}
