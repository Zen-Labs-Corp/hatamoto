package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/redirect"
)

func resolvedID(res *resolvedPage) uuid.UUID {
	if res.Entity == nil {
		return uuid.Nil
	}
	return res.Entity.ID
}

// redirectHit is a matched redirect rule.
type redirectHit struct {
	Target string
	Status int
	// KeepQuery appends the request's query string to Target (wildcard rules).
	KeepQuery bool
}

// routeResult is the typed outcome of resolving a public URL path. Exactly
// one of Redirect, NotFound, Page, Archive, or Listing describes the answer.
type routeResult struct {
	Redirect *redirectHit
	NotFound bool
	// Gone marks a NotFound whose URL belonged to an entry now in Trash: the
	// answer is 410 and is not logged as a 404.
	Gone    bool
	Page    *PublicPageResponse
	Archive *resolvedArchive
	// Listing is a built-in taxonomy, author or search listing (render only).
	Listing *listingRoute
	// Kind is resolveKindEntity, resolveKindHome or resolveKindArchive.
	Kind         string
	CanonicalURL string
	// Locale is the locale scope the path resolved under: a configured tag,
	// the default locale for an unprefixed path, LocaleShared for an unprefixed
	// path under prefix-all, "" on a single-locale install. The renderer scopes
	// the page's data reads to it.
	Locale string
	// Rest is the path without its locale segment ("" on a single-locale
	// install, where it is the request path).
	Rest string
}

// routeDeps are the collaborators resolveRouteWith needs, as funcs so the flow is
// testable without a database.
type routeDeps struct {
	checkRedirect func(ctx context.Context, path string) *redirect.Redirect
	snapshot      func(ctx context.Context) (*entity.URLSnapshot, error)
	repo          resolveRepo
	log404        func(path, referer, userAgent string)
	// gone reports whether path was the public URL of an entry now in Trash;
	// nil never reports it.
	gone     func(ctx context.Context, snap *entity.URLSnapshot, path string) bool
	loadPage func(r *http.Request, slug string) (*PublicPageResponse, pageOutcome, error)
	// loadHome serves a locale's home ("/fr"); nil answers not found.
	loadHome func(r *http.Request) (*PublicPageResponse, pageOutcome, error)
	// homeID is the configured home page (uuid.Nil when none is set); ok is
	// false when it cannot be read. Nil leaves the home page's own path alone.
	homeID func(ctx context.Context) (id uuid.UUID, ok bool)
}

// localeScope strips the locale segment from a public path and scopes ctx's
// reads to that locale. An unprefixed path is the default locale, or only
// shared content under prefix-all. prefixed reports an explicit locale segment.
// A single-locale site returns ctx, path unchanged and an empty locale.
func localeScope(ctx context.Context, snap *entity.URLSnapshot, path string) (scoped context.Context, locale, rest string, prefixed bool) {
	set := snap.Locales()
	if !set.Multi() {
		return ctx, "", path, false
	}
	tag, rest, prefixed := set.Resolve(path)
	switch {
	case prefixed:
		locale, path = tag, rest
	case set.Prefix(set.Default()) != "":
		locale = entity.LocaleShared
	default:
		locale = set.Default()
	}
	return entity.WithVisibleLocales(ctx, locale), locale, path, prefixed
}

// resolveRouteWith resolves a public URL path (not "/", which callers serve via
// loadHomepage) to its page without going through HTTP handlers: redirects
// first, then the URL registry, then the matching page loader scoped to the
// matched schemas. The outcome carries the cache posture of the loaded page.
func (s *Server) resolveRouteWith(ctx context.Context, deps routeDeps, path string, r *http.Request) (*routeResult, pageOutcome, error) {
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") {
		return nil, pageOutcome{Status: http.StatusBadRequest},
			&pageError{http.StatusBadRequest, "path must be an absolute url path"}
	}
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	fail := func(err error) (*routeResult, pageOutcome, error) {
		return nil, pageOutcome{Status: http.StatusInternalServerError},
			loadFailure(err, "failed to resolve path")
	}

	if deps.checkRedirect != nil {
		if rd := deps.checkRedirect(ctx, path); rd != nil {
			return &routeResult{Redirect: &redirectHit{Target: rd.TargetURL, Status: rd.StatusCode, KeepQuery: rd.Expanded}},
				pageOutcome{Status: http.StatusOK}, nil
		}
	}

	snap, err := deps.snapshot(ctx)
	if err != nil {
		s.logLoadFailure("resolve: url registry", err)
		return fail(err)
	}
	// After the redirect check (rules may name a prefixed path): strip the
	// locale segment and scope every read to that locale. An unprefixed path is
	// the default locale, or only shared content under prefix-all.
	fullPath := path
	ctx, locale, path, prefixed := localeScope(ctx, snap, path)
	if prefixed && snap.Locales().IsHidden(locale) && !hiddenLocalesServed(ctx) {
		// A hidden locale is not public yet: its prefix answers like any
		// unknown path. Only the admin preview gets past this.
		if deps.log404 != nil && r != nil && !isPrefetch(r) {
			deps.log404(fullPath, r.Referer(), r.UserAgent())
		}
		return &routeResult{NotFound: true, Locale: locale, Rest: path}, pageOutcome{Status: http.StatusNotFound, NotFound: true}, nil
	}
	if prefixed && path == "/" {
		if deps.loadHome == nil {
			return &routeResult{NotFound: true, Locale: locale, Rest: path}, pageOutcome{Status: http.StatusNotFound, NotFound: true}, nil
		}
		rr, outcome, err := homeRoute(deps.loadHome(r.Clone(ctx)))
		if rr != nil {
			rr.Locale, rr.Rest = locale, path
		}
		return rr, outcome, err
	}
	notFound := &routeResult{NotFound: true, Locale: locale, Rest: path}
	res, err := resolveStagedOrLive(ctx, deps.repo, snap, fullPath, path)
	if err != nil {
		s.logLoadFailure("resolve: lookup", err, "path", path)
		return fail(err)
	}
	if res == nil {
		if deps.gone != nil && deps.gone(ctx, snap, path) {
			return &routeResult{NotFound: true, Gone: true, Locale: locale, Rest: path}, pageOutcome{Status: http.StatusGone, NotFound: true}, nil
		}
		if deps.log404 != nil && r != nil && !isPrefetch(r) {
			deps.log404(fullPath, r.Referer(), r.UserAgent())
		}
		return notFound, pageOutcome{Status: http.StatusNotFound, NotFound: true}, nil
	}

	canonLocale := locale
	if res.Entity != nil {
		canonLocale = res.Entity.Locale
	}
	out := &routeResult{Kind: res.Kind, CanonicalURL: snap.Public(snap.WithLocale(canonLocale, res.URL)), Locale: locale, Rest: path}
	if res.Kind == resolveKindArchive {
		if r != nil && r.URL.Query().Has("page") && cappedArchive(snap, res.Archive) {
			// A capped archive has one page: ?page=N is the page itself.
			return &routeResult{Redirect: &redirectHit{Target: out.CanonicalURL, Status: http.StatusMovedPermanently}},
				pageOutcome{Status: http.StatusOK}, nil
		}
		out.Archive = res.Archive
		return out, pageOutcome{Status: http.StatusOK}, nil
	}
	if target := entryRedirectTarget(ctx, snap, canonLocale, res); target != "" {
		return &routeResult{Redirect: &redirectHit{Target: target, Status: http.StatusMovedPermanently}},
			pageOutcome{Status: http.StatusOK}, nil
	}
	if target := homeRedirectTarget(ctx, deps, snap, canonLocale, res); target != "" {
		return &routeResult{Redirect: &redirectHit{Target: target, Status: http.StatusMovedPermanently}},
			pageOutcome{Status: http.StatusOK}, nil
	}

	// Scoped delegation: the payload (JSON-LD, breadcrumbs)
	// is the page loader's.
	sub := r.Clone(withPublicScope(ctx, publicScope{SchemaSlugs: res.SchemaSlugs, SkipRedirects: true, EntityID: resolvedID(res), Entity: res.Entity}))
	u := *sub.URL
	u.RawQuery = ""
	sub.URL = &u
	var outcome pageOutcome
	out.Page, outcome, err = deps.loadPage(sub, res.Slug)
	if err != nil {
		return nil, outcome, err
	}
	if outcome.NotFound {
		return notFound, outcome, nil
	}
	return out, outcome, nil
}

// homeRedirectTarget is "/", with the locale's prefix, when res is the page the
// site serves there: its own path (/home) answers with a 301, so the home page
// has one address, as WordPress does for its front page. The rule is the
// sitemap's (sitemapPlan.isHomepage): the configured home page, else the
// top-level page with the slug "home", and in another locale of a multilingual
// site that locale's "home". It is "" inside a changeset preview, which shows
// the staged entity itself, and when the home page setting cannot be read.
func homeRedirectTarget(ctx context.Context, deps routeDeps, snap *entity.URLSnapshot, locale string, res *resolvedPage) string {
	if deps.homeID == nil || res.Kind != resolveKindEntity || res.Entity == nil || res.Entity.ParentID != nil || stagedFrom(ctx) != nil {
		return ""
	}
	e := res.Entity
	set := snap.Locales()
	home := false
	if set.Multi() && e.Slug == "home" && locale != set.Default() && locale != entity.LocaleShared {
		home = true // each other locale has its own home
	} else if id, ok := deps.homeID(ctx); !ok {
		return ""
	} else if id != uuid.Nil {
		home = e.ID == id
	} else {
		home = e.Slug == "home"
	}
	if !home {
		return ""
	}
	return snap.Public(snap.WithLocale(locale, "/"))
}

// cappedArchive reports whether the archive lists one capped page (archive_limit
// or archive_groups set) instead of paginating.
func cappedArchive(snap *entity.URLSnapshot, a *resolvedArchive) bool {
	cfg, ok := snap.Config(a.SchemaSlug)
	return ok && (a.Group != nil || cfg.ArchiveLimit > 0 || cfg.ArchiveGroups.Enabled())
}

// entryRedirectTarget is where an entity of a schema with
// archive_groups.redirect_entries moves to: its group page, with the anchor
// fragment. The locale prefix applies to the path only. It is "" for any other
// entity, for one whose own URL is the group URL (it would loop) and inside a
// changeset preview, which shows the staged entity itself.
func entryRedirectTarget(ctx context.Context, snap *entity.URLSnapshot, locale string, res *resolvedPage) string {
	if res.Kind != resolveKindEntity || res.Entity == nil || res.Entity.Schema == nil || stagedFrom(ctx) != nil {
		return ""
	}
	cfg, ok := snap.Config(res.Entity.Schema.Slug)
	if !ok || cfg.ArchivePath == "" {
		return ""
	}
	target := cfg.ArchiveGroups.EntryTarget(cfg.ArchivePath, attrsForView(res.Entity.Attributes))
	if target == "" {
		return ""
	}
	path, fragment, hasFragment := strings.Cut(target, "#")
	path = snap.WithLocale(locale, path)
	if path == snap.WithLocale(locale, res.URL) {
		return "" // the entry's own URL is its group URL: render it, a redirect would loop
	}
	path = snap.Public(path)
	if hasFragment {
		path += "#" + fragment
	}
	return path
}
