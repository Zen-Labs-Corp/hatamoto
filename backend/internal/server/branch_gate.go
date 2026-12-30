package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/branch"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/middleware"
)

// branchTTL is how long the branch view cookie lasts.
const branchTTL = 2 * time.Hour

// branchKindsSQL lists the kinds of the items a branch's changeset holds.
const branchKindsSQL = `SELECT DISTINCT kind FROM public.hatamoto_changeset_items WHERE changeset_id = $1`

// branchReader reads a branch.
type branchReader interface {
	Get(ctx context.Context, id uuid.UUID) (*branch.Branch, error)
}

// branchGate decides whether a request renders a branch: a signed, short-lived cookie
// naming the branch and the user, plus a live admin session of that user who may use
// branches, plus a branch that is still open. Every failure means the live site, silently.
type branchGate struct {
	key      []byte
	validate middleware.SessionValidator
	branches branchReader
	// kinds reads the kinds of the items of the branch's changeset.
	kinds func(ctx context.Context, csID int64) (map[changeset.Kind]bool, error)
	// colsQuery reads the entity table's column names; kept after the first answer.
	colsQuery func(ctx context.Context) ([]string, error)
	// defaults reads the literal column defaults; kept after the first answer.
	defaults func(ctx context.Context) (history.Defaults, error)
	// adminPath is the admin's URL prefix.
	adminPath func() string
	secure    func(*http.Request) bool
	now       func() time.Time

	mu   sync.Mutex
	cols []string
	defs history.Defaults
}

// newBranchGate returns nil when there is no secret to sign with, no way to check a
// session, no database or no changeset engine (branches are off then).
func (s *Server) newBranchGate() *branchGate {
	validate := s.validateSession
	if validate == nil && s.authService != nil {
		validate = s.authService.ValidateSession // admin kind only, like the other cookie checks
	}
	if s.cfg.Secret == "" || validate == nil || s.db == nil || s.changesets == nil {
		return nil
	}
	tp := &themePreview{secureCookie: s.cfg.AdminCookieSecure}
	return &branchGate{
		key:      previewKeyFor(s.cfg.Secret, "hatamoto/branch"),
		validate: validate,
		branches: &branch.Store{DB: s.db, Engine: s.changesets},
		kinds: func(ctx context.Context, csID int64) (map[changeset.Kind]bool, error) {
			rows, err := s.db.Pool().Query(ctx, branchKindsSQL, csID)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			out := map[changeset.Kind]bool{}
			for rows.Next() {
				var k string
				if err := rows.Scan(&k); err != nil {
					return nil, err
				}
				out[changeset.Kind(k)] = true
			}
			return out, rows.Err()
		},
		colsQuery: func(ctx context.Context) ([]string, error) {
			rows, err := s.db.Pool().Query(ctx, entitiesColumnsSQL)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			var cols []string
			for rows.Next() {
				var c string
				if err := rows.Scan(&c); err != nil {
					return nil, err
				}
				cols = append(cols, c)
			}
			return cols, rows.Err()
		},
		defaults:  history.NewStore(s.db).LiteralDefaults,
		adminPath: s.adminPathValue,
		secure:    tp.cookieSecure,
		now:       time.Now,
	}
}

func (g *branchGate) mac(payload string) string {
	m := hmac.New(sha256.New, g.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// sign returns the cookie value that shows branch branchID to user uid until exp.
func (g *branchGate) sign(branchID, uid uuid.UUID, exp time.Time) string {
	payload := branchID.String() + "|" + uid.String() + "|" + strconv.FormatInt(exp.Unix(), 10)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + g.mac(payload)
}

// parse checks a cookie value: signature and expiry.
func (g *branchGate) parse(tok string) (branchID, uid uuid.UUID, ok bool) {
	enc, sig, found := strings.Cut(tok, ".")
	if !found {
		return uuid.Nil, uuid.Nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return uuid.Nil, uuid.Nil, false
	}
	payload := string(raw)
	if !hmac.Equal([]byte(sig), []byte(g.mac(payload))) {
		return uuid.Nil, uuid.Nil, false
	}
	parts := strings.Split(payload, "|")
	if len(parts) != 3 {
		return uuid.Nil, uuid.Nil, false
	}
	bid, err1 := uuid.Parse(parts[0])
	id, err2 := uuid.Parse(parts[1])
	exp, err3 := strconv.ParseInt(parts[2], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || g.now().Unix() > exp {
		return uuid.Nil, uuid.Nil, false
	}
	return bid, id, true
}

// branchPresent is the zero-alloc precheck: any Cookie header carrying the branch cookie.
func branchPresent(r *http.Request) bool {
	for _, v := range r.Header["Cookie"] {
		if strings.Contains(v, branchCookie+"=") {
			return true
		}
	}
	return false
}

// cookie returns the branch and user named by a validly signed, unexpired cookie. No database.
func (g *branchGate) cookie(r *http.Request) (branchID, uid uuid.UUID, ok bool) {
	if g == nil || !branchPresent(r) {
		return uuid.Nil, uuid.Nil, false
	}
	c, err := r.Cookie(branchCookie)
	if err != nil {
		return uuid.Nil, uuid.Nil, false
	}
	return g.parse(c.Value)
}

// verify reports whether the request carries a valid branch cookie. It reads no database
// and no session, so it errs on the safe side: it is used to refuse writes.
func (g *branchGate) verify(r *http.Request) bool {
	_, _, ok := g.cookie(r)
	return ok
}

// claims resolves the request's session cookie to a user who may use branches.
func (g *branchGate) claims(r *http.Request) (*auth.Claims, bool) {
	c, err := r.Cookie(auth.SessionCookieName)
	if err != nil || c.Value == "" {
		return nil, false
	}
	claims, err := g.validate(r.Context(), c.Value)
	if err != nil || claims == nil {
		return nil, false
	}
	if !claims.IsSuperadmin {
		ok, err := authz.Can(r.Context(), authzsubject.ForSession(claims.UserID.String(), claims.Role), authz.ActionBranchUse, authz.Object{})
		if err != nil || !ok {
			return nil, false
		}
	}
	return claims, true
}

func (g *branchGate) setCookie(w http.ResponseWriter, r *http.Request, branchID, uid uuid.UUID) {
	exp := g.now().Add(branchTTL)
	http.SetCookie(w, &http.Cookie{Name: branchCookie, Value: g.sign(branchID, uid, exp), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: g.secure(r), MaxAge: int(branchTTL.Seconds())})
}

func (g *branchGate) clearCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: branchCookie, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: g.secure(r), MaxAge: -1})
}

// entityCols returns the entity table's columns, read once; an error is retried next time.
func (g *branchGate) entityCols(ctx context.Context) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cols == nil && g.colsQuery != nil {
		cols, err := g.colsQuery(ctx)
		if err != nil {
			return nil, err
		}
		g.cols = cols
	}
	return g.cols, nil
}

// literalDefaults returns the column defaults, read once; an error is retried next time.
func (g *branchGate) literalDefaults(ctx context.Context) (history.Defaults, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.defs == nil && g.defaults != nil {
		defs, err := g.defaults(ctx)
		if err != nil {
			return nil, err
		}
		g.defs = defs
	}
	return g.defs, nil
}

// source builds the content source of b, for one request.
func (g *branchGate) source(ctx context.Context, b *branch.Branch, liveDrafts bool) (*branchSource, error) {
	kinds, err := g.kinds(ctx, b.ChangesetID)
	if err != nil {
		return nil, err
	}
	in := branchRelIn{CSID: b.ChangesetID, Kinds: kinds, LiveDrafts: liveDrafts}
	if len(kinds) > 0 {
		if in.Defs, err = g.literalDefaults(ctx); err != nil {
			return nil, err
		}
	}
	if kinds[changeset.KindEntity] && liveDrafts {
		if in.EntityCols, err = g.entityCols(ctx); err != nil {
			return nil, err
		}
	}
	return newBranchSource(in), nil
}

// requestSource resolves the request's cookie for an editor. ok: the request renders the
// branch (source and bar set). Any failure is the live site, never an error page.
func (g *branchGate) requestSource(r *http.Request) (src *branchSource, bar branchBar, ok bool) {
	bid, uid, valid := g.cookie(r)
	if !valid {
		return nil, branchBar{}, false
	}
	claims, ok := g.claims(r)
	if !ok || claims.UserID != uid {
		return nil, branchBar{}, false
	}
	ctx := r.Context()
	b, err := g.branches.Get(ctx, bid)
	if err != nil || b.Status != branch.StatusOpen {
		return nil, branchBar{}, false
	}
	src, err = g.source(ctx, b, false)
	if err != nil {
		return nil, branchBar{}, false
	}
	return src, branchBar{name: b.Name, href: g.adminPath() + "/branches/" + b.ID.String()}, true
}

// forLink builds the source for a preview link's branch. ended: the branch is gone or no
// longer open. ok is false, with ended false, when the source cannot be built now.
func (g *branchGate) forLink(ctx context.Context, id uuid.UUID, liveDrafts bool) (src *branchSource, b *branch.Branch, ended, ok bool) {
	if g == nil {
		return nil, nil, false, false
	}
	b, err := g.branches.Get(ctx, id)
	if errors.Is(err, branch.ErrNotFound) {
		return nil, nil, true, false
	}
	if err != nil {
		return nil, nil, false, false
	}
	if b.Status != branch.StatusOpen {
		return nil, nil, true, false
	}
	src, err = g.source(ctx, b, liveDrafts)
	if err != nil {
		return nil, nil, false, false
	}
	return src, b, false, true
}

// handleBranchEntry sets (branch=<id>) or clears (branch=off) the branch view cookie for a
// user who may use branches, then redirects to next. Setting needs a same-site signal
// (asOfEntrySameSite) so another site cannot switch an editor into a branch view, and an
// open branch; clearing is always open, so a stranded cookie can be removed without a session.
func (s *Server) handleBranchEntry(w http.ResponseWriter, r *http.Request) {
	g := s.branchView
	if g == nil {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	var claims *auth.Claims
	if q.Get(branchParam) != "off" {
		var ok bool
		if claims, ok = g.claims(r); !ok {
			http.NotFound(w, r)
			return
		}
	}
	if q.Get(branchParam) == "off" {
		g.clearCookie(w, r)
	} else {
		if !asOfEntrySameSite(r) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Open the branch view from the admin.", http.StatusForbidden)
			return
		}
		id, err := uuid.Parse(q.Get(branchParam))
		if err != nil {
			http.Error(w, "branch must be a branch id or off", http.StatusBadRequest)
			return
		}
		b, err := g.branches.Get(r.Context(), id)
		if err != nil || b.Status != branch.StatusOpen {
			http.NotFound(w, r)
			return
		}
		g.setCookie(w, r, id, claims.UserID)
	}
	w.Header().Set("Cache-Control", "no-store")
	// safeLocalPath already refuses anything off-site; the rebuilt "/" prefix keeps it a path
	// even if that helper is ever loosened.
	next := "/" + strings.TrimLeft(safeLocalPath(q.Get("next")), "/\\")
	http.Redirect(w, r, next, http.StatusSeeOther)
}
