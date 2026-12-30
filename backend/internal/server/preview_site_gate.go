package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/previewsite"
)

// previewSiteCookie is not previewCookie: that one is the theme preview's.
const previewSiteCookie = "hm_preview"

// entitiesColumnsSQL lists the columns of hatamoto_entities in table order.
const entitiesColumnsSQL = `SELECT attname FROM pg_attribute WHERE attrelid = 'public.hatamoto_entities'::regclass AND attnum > 0 AND NOT attisdropped ORDER BY attnum`

type previewSiteStore interface {
	Get(ctx context.Context, id uuid.UUID) (*previewsite.Site, previewsite.State, error)
	Resolve(ctx context.Context, token string) (*previewsite.Site, previewsite.State, error)
	RecordOpen(ctx context.Context, id uuid.UUID) (bool, error)
}

// previewSiteGate decides whether a request renders a shared preview site: a signed
// cookie naming the site, and a site that is still active.
type previewSiteGate struct {
	key []byte
	// pwLimiter counts password attempts per token hash: 10 per 15 minutes.
	pwLimiter *middleware.RateLimiter
	store     previewSiteStore
	// checkPassword reports whether pw opens site.
	checkPassword func(ctx context.Context, site *previewsite.Site, pw string) bool
	secure        func(*http.Request) bool
	now           func() time.Time

	// colsQuery reads the entity table's column names; the relation is built from the
	// first answer and kept. A failure is retried on the next request.
	colsQuery func(ctx context.Context) ([]string, error)
	siteName  func(ctx context.Context) string
	loc       func(ctx context.Context) *time.Location

	mu     sync.Mutex
	drafts string
}

// newPreviewSiteGate returns nil when there is no secret to sign with or no store.
func (s *Server) newPreviewSiteGate() *previewSiteGate {
	if s.cfg.Secret == "" || s.previewSites == nil {
		return nil
	}
	tp := &themePreview{secureCookie: s.cfg.AdminCookieSecure}
	g := &previewSiteGate{
		key:       previewKeyFor(s.cfg.Secret, "hatamoto/preview-site"),
		pwLimiter: middleware.NewRateLimiter(10.0/900, 10),
		store:     s.previewSites,
		checkPassword: func(ctx context.Context, site *previewsite.Site, pw string) bool {
			return site.CheckPassword(ctx, pw)
		},
		secure: tp.cookieSecure,
		now:    time.Now,
		siteName: func(context.Context) string {
			if s.siteConfig != nil {
				if cfg := s.siteConfig.Cached(); cfg != nil {
					return cfg.CompanyName
				}
			}
			return ""
		},
		loc: func(context.Context) *time.Location {
			if s.siteConfig != nil {
				if cfg := s.siteConfig.Cached(); cfg != nil && cfg.Timezone != "" {
					if l, err := time.LoadLocation(cfg.Timezone); err == nil {
						return l
					}
				}
			}
			return time.UTC
		},
	}
	if s.db != nil {
		g.colsQuery = func(ctx context.Context) ([]string, error) {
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
		}
	}
	return g
}

func (g *previewSiteGate) mac(payload string) string {
	m := hmac.New(sha256.New, g.key)
	m.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// sign returns the cookie value that shows site id until exp.
func (g *previewSiteGate) sign(id uuid.UUID, exp time.Time) string {
	payload := id.String() + "|" + strconv.FormatInt(exp.Unix(), 10)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + g.mac(payload)
}

// parse checks a cookie value: signature and expiry.
func (g *previewSiteGate) parse(tok string) (uuid.UUID, time.Time, bool) {
	enc, sig, found := strings.Cut(tok, ".")
	if !found {
		return uuid.Nil, time.Time{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return uuid.Nil, time.Time{}, false
	}
	payload := string(raw)
	if !hmac.Equal([]byte(sig), []byte(g.mac(payload))) {
		return uuid.Nil, time.Time{}, false
	}
	idStr, expStr, ok := strings.Cut(payload, "|")
	if !ok {
		return uuid.Nil, time.Time{}, false
	}
	id, err1 := uuid.Parse(idStr)
	exp, err2 := strconv.ParseInt(expStr, 10, 64)
	if err1 != nil || err2 != nil || g.now().Unix() > exp {
		return uuid.Nil, time.Time{}, false
	}
	return id, time.Unix(exp, 0).UTC(), true
}

// previewSitePresent is the zero-alloc precheck: any Cookie header carrying the cookie.
func previewSitePresent(r *http.Request) bool {
	for _, v := range r.Header["Cookie"] {
		if strings.Contains(v, previewSiteCookie+"=") {
			return true
		}
	}
	return false
}

// cookieID returns the site named by a validly signed, unexpired cookie. No database.
func (g *previewSiteGate) cookieID(r *http.Request) (uuid.UUID, time.Time, bool) {
	if g == nil || !previewSitePresent(r) {
		return uuid.Nil, time.Time{}, false
	}
	c, err := r.Cookie(previewSiteCookie)
	if err != nil {
		return uuid.Nil, time.Time{}, false
	}
	return g.parse(c.Value)
}

// verify reports whether the request carries a valid preview cookie. It reads no
// database, so a revoked site still counts until its cookie expires or is cleared.
func (g *previewSiteGate) verify(r *http.Request) bool {
	_, _, ok := g.cookieID(r)
	return ok
}

func (g *previewSiteGate) setCookie(w http.ResponseWriter, r *http.Request, id uuid.UUID, exp time.Time) {
	http.SetCookie(w, &http.Cookie{Name: previewSiteCookie, Value: g.sign(id, exp), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: g.secure(r), Expires: exp})
}

func (g *previewSiteGate) clearCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: previewSiteCookie, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: g.secure(r), MaxAge: -1})
}

// entitiesDrafts returns the drafts relation, built once from the table's columns;
// "" when the columns cannot be read now.
func (g *previewSiteGate) entitiesDrafts(ctx context.Context) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.drafts == "" && g.colsQuery != nil {
		if cols, err := g.colsQuery(ctx); err == nil && len(cols) > 0 {
			g.drafts = entitiesDraftsSQL(cols)
		}
	}
	return g.drafts
}

// requestSource resolves the request's cookie. ok: the request renders the preview
// site (source and bar set). ended: the cookie is valid but its site is revoked,
// expired or gone. A cookie with a bad signature is ignored: the page is live.
func (g *previewSiteGate) requestSource(r *http.Request) (src *previewSiteSource, bar previewBar, ended, ok bool) {
	id, _, valid := g.cookieID(r)
	if !valid {
		return nil, previewBar{}, false, false
	}
	ctx := r.Context()
	site, st, err := g.store.Get(ctx, id)
	if err != nil {
		return nil, previewBar{}, false, false
	}
	if st != previewsite.Active {
		return nil, previewBar{}, true, false
	}
	src = &previewSiteSource{}
	if site.IncludeDrafts && site.BranchID == nil { // a branch link's source builds its own drafts relation
		src.relation = g.entitiesDrafts(ctx)
	}
	name := g.siteName(ctx)
	if name == "" {
		name = site.Name
	}
	return src, previewBar{site: name, expires: site.ExpiresAt, loc: g.loc(ctx), branchID: site.BranchID, includeDrafts: site.IncludeDrafts, comments: site.AllowComments}, false, true
}
