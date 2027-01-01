package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/cache"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/logutil"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/staticexport"
	"hatamoto.dev/core/internal/statichost"
	"hatamoto.dev/core/internal/urlpattern"
	"hatamoto.dev/sdk"
)

const (
	cachePublic = "public, max-age=60, s-maxage=300"
	// A page that carries data-hm-directory (a site theme's registry directory
	// or detail templates) sits in a shared cache for at most 60 seconds.
	cachePublicDirectory = "public, max-age=60, s-maxage=60"
	cachePrivate         = "private, no-cache, no-store"
	// cacheGated is the anonymous view of a gated entry: revalidated, never shared.
	cacheGated = "private, no-cache"

	// renderCSP replaces the global API policy on HTML responses: pages embed
	// images and iframes from https origins (and the site's own PDFs) and are framed by the admin
	// preview (same origin) only.
	renderCSP = "default-src 'self'; script-src 'self' 'unsafe-inline'; " +
		"style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; " +
		"font-src 'self'; connect-src 'self'; frame-src 'self' https:; frame-ancestors 'self'; " +
		"object-src 'none'; base-uri 'self'; form-action 'self'"

	// sandboxCSP runs a page that carries community scripts in an opaque
	// origin: no allow-same-origin, so its JS has no cookies or storage of the
	// site and cannot read same-origin responses.
	sandboxCSP = "sandbox allow-scripts allow-forms allow-popups " +
		"allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation"

	// renderCSPStrict is renderCSP without 'unsafe-inline' in script-src, for
	// themes that opt in (theme.json csp.strictScripts). No nonce: public HTML
	// is cached and shared, so a per-request nonce would go stale. The
	// 'inline-speculation-rules' keyword allows only the speculationrules block
	// of the link prefetch, never an executable script.
	renderCSPStrict = "default-src 'self'; script-src 'self' 'inline-speculation-rules'; " +
		"style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; " +
		"font-src 'self'; connect-src 'self'; frame-src 'self' https:; frame-ancestors 'self'; " +
		"object-src 'none'; base-uri 'self'; form-action 'self'"
)

// pageRenderer is the part of *render.Engine the handlers use.
type pageRenderer interface {
	RenderPage(w io.Writer, v *render.PageView) error
	RenderNotFound(w io.Writer, v *render.PageView) error
	RenderError(w io.Writer, v *render.PageView, status int) error
	Version() string
}

// htmlCache is the slice of *cache.Cache the handlers use. A nil htmlCache disables caching.
type htmlCache interface {
	Get(ctx context.Context, key string) ([]byte, error)
	// Generation and SetIfGeneration keep a render that raced a purge out of
	// the cache: it may have read the data from before the change.
	Generation() uint64
	SetIfGeneration(ctx context.Context, key string, value []byte, ttl time.Duration, gen uint64) (bool, error)
	// SetIfGenerationTagged stores a page that depends only on the given tags:
	// it is rejected by a global purge or a drop of one of those tags.
	SetIfGenerationTagged(ctx context.Context, key string, value []byte, ttl time.Duration, gen uint64, tags ...string) (bool, error)
}

// renderHandlers serves the public site from the Go theme engine. Every
// collaborator is a field so the flow is testable without a database; the
// constructor wires the real ones. Mounting (GET /, GET /*) is done by the
// server router.
type renderHandlers struct {
	engine pageRenderer
	// hosting is the per-Server static hosting snapshot; nil means served mode.
	hosting *statichost.Holder
	// liveFn tells which paths only the live origin answers (static mode);
	// nil means the paths that need no API prefix.
	liveFn func(path string) bool
	cache  htmlCache
	// flight lets concurrent misses on one page key share one render. Nil
	// disables it; a pointer because the handlers are copied (preview, preload).
	flight *renderFlight
	// cacheTTL is how long a rendered page stays cached (HATAMOTO_PAGE_CACHE_TTL);
	// zero means config.DefaultPageCacheTTL.
	cacheTTL time.Duration
	logger   *slog.Logger
	// baseURLPinned reports that PUBLIC_BASE_URL is configured. Without a fixed
	// address (this, or baseURL below) the rendered canonical/OG URLs come from
	// the request Host, so a cached page would carry whatever Host the first
	// requester sent: such pages are never cached.
	baseURLPinned bool
	// baseURL returns the site address set in the admin ("" = none). Read per
	// request like the renderer reads it; it is part of the cache key, so a
	// changed setting never serves pages rendered for the old address. Nil =
	// only baseURLPinned counts (tests).
	baseURL func(ctx context.Context) string
	// searchLimit throttles /search?q= per client: it is uncached and runs a
	// ranked full-text query. Nil disables it (tests).
	searchLimit func(http.Handler) http.Handler
	// dataFailures counts failed template data lookups (recent, terms, ...);
	// a page rendered while it moved is served but not cached. Nil: no check.
	dataFailures func() int64
	// renderFailed counts a public page that could not be rendered (install
	// stats health); nil: not counted.
	renderFailed func()

	log404        func(path, referer, userAgent string)
	checkRedirect func(ctx context.Context, path string) *redirect.Redirect
	// queryRedirect is where "/" plus a query goes, or "": an imported
	// WordPress site's plain permalinks (/?p=12). Nil: none.
	queryRedirect func(ctx context.Context, q url.Values) string
	loadHome      func(r *http.Request) (*PublicPageResponse, pageOutcome, error)
	// snapshot is the URL registry snapshot; it carries the public locale set.
	// Nil: a single-locale install.
	snapshot func(ctx context.Context) (*entity.URLSnapshot, error)
	// typeFeed serves a content type feed (<archive_path>/feed.xml or atom.xml)
	// and reports whether it did; false lets the page pipeline answer. Nil: none.
	typeFeed  func(w http.ResponseWriter, r *http.Request) bool
	resolve   func(ctx context.Context, path string, r *http.Request) (*routeResult, pageOutcome, error)
	buildView func(ctx context.Context, r *http.Request, rr *routeResult) (*render.PageView, error)
	// pageFilter (optional) is the render.page plugin chain. While a plugin
	// handles a page (see page_paths), that page depends on the request and is
	// never shared-cached.
	pageFilter *pluginhost.PageFilter
	// preview (optional) renders with another installed theme for a signed-in
	// owner or editor; such responses are never cached (uncached).
	preview  *themePreview
	uncached bool
	// asOfGate decides whether a request renders the past; nil disables it.
	asOfGate *asOfGate
	// asOfReq is set only on the per-request copy that renders the past.
	asOfReq   *asOfSource
	asOfPlain bool // CLI render: past page without the notice
	// previewSites decides whether a request renders a shared preview site; nil disables it.
	previewSites *previewSiteGate
	previewSite  bool // set only on the per-request copy of a shared preview
	// branchView decides whether a request renders a branch; nil disables it.
	branchView *branchGate
	// siteBar is set only on the per-request copy of a preview site: it adds the visitor bar.
	siteBar func(*http.Request, []byte) []byte
	// asOfFallback returns today's engine, built for the past date, on an as-of copy whose
	// engine is an old theme version: a page that fails to render is rendered again with it.
	// nil on live handlers.
	asOfFallback func() (pageRenderer, error)
	// runtime carries the live cache on/off and lifetime; nil means enabled with cacheTTL.
	runtime *pageCacheRuntime
	// cspExtras are the origins (captcha provider, enabled tag vendors) the CSP
	// adds. It is read on every response, cache hits included, so the CSP
	// follows the settings even for pages cached before they changed.
	cspExtras func(ctx context.Context) cspExtras
	// pluginCSP returns the csp hosts of the enabled plugins; nil means none.
	// Like cspExtras it is read on every response, cache hits included, so the
	// policy follows enabling and disabling at once.
	pluginCSP func() pluginhost.CSPSet
	// communityScripts reports a live community site.scripts; nil means none.
	// It is read on every response, cache hits included.
	communityScripts func() bool
	// communityPlugin reports whether a plugin is community-origin; nil means
	// none. It decides the per-page sandbox from the script tags in the body.
	communityPlugin func(name string) bool
	// encodeCached reports whether cache hits are served from stored compressed
	// variants; nil means never (the compression middleware may still compress).
	encodeCached func() bool
	// validators gives cached pages their ETag and Last-Modified and answers
	// conditional requests with 304. A pointer shared by forRequest's shallow
	// copies; nil = off.
	validators *pageValidators
	// notFound keeps rendered 404 bodies per path until the next page-cache
	// drop; nil = off. Shared by forRequest's shallow copies.
	notFound *notFoundCache
	// slot personalises the comment form of a page body per view; nil = off.
	slot *commentSlot
	// commentBypass sends a visitor with own non-public comments around the
	// shared page cache; nil = never.
	commentBypass *commentBypass
	// commentDevice finds the commenter behind the request's hm_c cookie (nil:
	// none). The render.page chain asks lazily, only for a plugin that holds
	// comments.read.
	commentDevice func(*http.Request) (uuid.UUID, bool)
	// entryAccess decides gated entries (nil = every gated entry shows its
	// teaser); a request with the provider's session cookie is never shared-cached.
	entryAccess *entryAccess
	// crawler serves the crawler version of switched posts to AI crawlers; nil
	// = off. A pointer, shared by the per-request copies.
	crawler *crawlerServe
}

// pinnedBase says whether pages are rendered with a fixed public address
// (PUBLIC_BASE_URL, else the address saved in Settings), and returns the
// cache-key suffix for it: empty for the environment address (fixed for the
// process), "|base=<url>" for a Settings address, so a changed setting never
// serves pages rendered for the old one. Without either, URLs come from the
// request Host and nothing may be cached.
func (h *renderHandlers) pinnedBase(ctx context.Context) (suffix string, pinned bool) {
	if h.baseURLPinned {
		return "", true
	}
	if h.baseURL != nil {
		if b := h.baseURL(ctx); b != "" {
			return "|base=" + b, true
		}
	}
	return "", false
}

// newRenderHandlers wires the handlers to the server's services. pageCache may
// be nil to run uncached.
func (s *Server) newRenderHandlers(engine pageRenderer, pageCache *cache.Cache) *renderHandlers {
	h := &renderHandlers{
		engine:  engine,
		hosting: &s.hosting,
		liveFn: func(p string) bool {
			prefix := ""
			if s.cfg != nil {
				prefix = s.cfg.PublicSite.APIPrefix
			}
			return staticLivePath(p, prefix)
		},
		flight: &renderFlight{},
		logger: s.logger,
		// Without PUBLIC_BASE_URL the canonical URLs come from the request
		// Host, so such pages must never be cached (see renderHandlers).
		baseURLPinned: s.cfg != nil && strings.TrimSpace(s.cfg.PublicSite.BaseURL) != "",
		baseURL:       s.configuredBaseURLCtx,
		loadHome:      func(r *http.Request) (*PublicPageResponse, pageOutcome, error) { return s.loadHomepage(r) },
		snapshot:      s.urlSnapshotOrErr,
		typeFeed:      s.serveTypeFeed,
		resolve:       s.resolveForRender,
		buildView:     s.buildPageViewPrefetched,
		searchLimit:   middleware.NewRateLimiter(2, 30).Middleware,
		// setupPlugins runs before the render routes mount, so s.plugins is set
		// (nil: the runtime failed, so no plugin filters).
		pageFilter:    pluginhost.NewPageFilter(s.plugins, s.hooks),
		renderFailed:  func() { s.healthSink().RenderError() },
		preview:       s.preview,
		asOfGate:      s.asOf,
		previewSites:  s.previewSiteGate,
		branchView:    s.branchView,
		runtime:       s.pageRuntime,
		slot:          s.commentSlot,
		commentBypass: s.commentBypass,
		commentDevice: s.commentDevice,
		entryAccess:   newEntryAccess(pluginhost.NewAccessChecker(s.plugins, s.hooks, s.logger), s.plugins),

		cspExtras:        s.cspExtras,
		pluginCSP:        s.pluginCSPHosts,
		communityScripts: func() bool { return qaSandboxForced() || s.communityScriptsLive() },
		communityPlugin:  s.communityPlugin,
		// Demo pages get their banner from a middleware that needs plain bytes.
		encodeCached: func() bool { return s.compressOn.Load() && !s.demoOn() },
		notFound:     newNotFoundCache(),
		crawler: &crawlerServe{
			on: func(ctx context.Context) bool {
				st := s.seoSettings(ctx)
				return st != nil && st.AIFiles.CrawlerVersions
			},
			match: agents.Default().Match,
			build: s.crawlerSheetPreview,
			noIndexType: func(ctx context.Context, slug string) bool {
				return s.seoSettings(ctx).NoIndexType(slug)
			},
		},
	}
	// Demo pages get their banner from a middleware that rewrites the body, so
	// an ETag of the cached bytes would not describe what goes out.
	if !s.demoOn() {
		h.validators = newPageValidators(nil)
	}
	if s.cfg != nil {
		h.cacheTTL = s.cfg.PageCacheTTL
	}
	if s.renderData != nil {
		h.dataFailures = s.renderData.Failures
	}
	if pageCache != nil {
		h.cache = pageCache
	}
	if s.redirectService != nil {
		h.checkRedirect = s.matchRedirect
		h.log404 = s.redirectService.Log404Async
	}
	h.queryRedirect = s.wordpressQueryTarget
	return h
}

// resolveRouteForRender resolves a public path for the renderer. It does no
// 404 logging of its own: the handler logs the 404 once, whatever the source
// of "not found".
func (s *Server) resolveRouteForRender(ctx context.Context, path string, r *http.Request) (*routeResult, pageOutcome, error) {
	deps := routeDeps{
		snapshot: s.urlSnapshotOrErr,
		repo:     entity.NewPostgresPublicRepository(s.db),
		loadPage: s.loadPublicPage,
		loadHome: s.loadHomepage,
		homeID:   s.homepageID,
	}
	if s.redirectService != nil {
		deps.checkRedirect = s.matchRedirect
	}
	if gr, ok := deps.repo.(goneRepo); ok {
		deps.gone = func(ctx context.Context, snap *entity.URLSnapshot, path string) bool {
			gone, err := goneAt(ctx, gr, snap, path)
			if err != nil {
				s.logLoadFailure("resolve: trashed entry lookup", err, "path", path)
			}
			return gone
		}
	}
	return s.resolveRouteWith(ctx, deps, path, withoutAccept(r))
}

// homepageID is the configured home page, uuid.Nil when none is set.
func (s *Server) homepageID(ctx context.Context) (uuid.UUID, bool) {
	if s.siteConfig == nil {
		return uuid.Nil, false
	}
	cfg, err := s.siteConfig.Get(ctx)
	if err != nil || cfg == nil {
		return uuid.Nil, false
	}
	return cfg.HomepageEntityID, true
}

// withoutAccept returns r without its Accept header. The loaders switch on
// Accept (application/ld+json answers with a bare JSON-LD outcome and no
// page), which must never reach the HTML render path.
func withoutAccept(r *http.Request) *http.Request {
	if r == nil {
		return nil
	}
	r2 := r.Clone(r.Context())
	r2.Header.Del("Accept")
	return r2
}

// handleRenderHome serves "/" from the homepage.
func (h *renderHandlers) handleRenderHome(w http.ResponseWriter, r *http.Request) {
	h, w, r, done := h.forRequest(w, r)
	if done {
		return
	}
	if h.redirectIfMatched(w, r, "/") {
		return
	}
	if h.queryRedirect != nil && r.URL.RawQuery != "" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		if target := h.queryRedirect(r.Context(), r.URL.Query()); target != "" {
			writeRenderRedirect(w, r, &redirectHit{Target: target, Status: http.StatusMovedPermanently})
			return
		}
	}
	// With prefix-all every locale, the default included, lives under its own
	// segment: the bare root points at the default locale's home. Never cached.
	scoped := database.WithPoolBusyScope(r.Context())
	set, lookupErr := h.localeSet(scoped)
	if h.redirectHomeToDefault(w, r, set) {
		return
	}
	// A failed lookup above must not decide the page on a miss: the page is
	// built (and cached) only with a locale set that was actually read.
	onMiss := func() bool {
		if lookupErr == nil {
			return false
		}
		if h.failFastIfBusy(w, r, scoped) {
			return true
		}
		var err error
		if set, err = h.localeSet(r.Context()); err != nil || database.PoolBusyHit(r.Context()) {
			database.NotePoolBusy(r.Context())
			h.writeBusy(w, r)
			return true
		}
		return h.redirectHomeToDefault(w, r, set)
	}
	h.serve(w, r, "/", onMiss, func() (*routeResult, pageOutcome, error) {
		if !set.Multi() {
			return homeRoute(h.loadHome(r))
		}
		// The unprefixed home is the default locale's, like every other
		// unprefixed path: it sees the default locale's rows and the shared ones.
		def := set.Default()
		rr, outcome, err := homeRoute(h.loadHome(r.WithContext(entity.WithVisibleLocales(r.Context(), def))))
		if rr != nil {
			rr.Locale, rr.Rest = def, "/"
		}
		return rr, outcome, err
	})
}

// redirectHomeToDefault answers the bare root of a prefix-all site with a
// redirect to the default locale's home and reports whether it did.
func (h *renderHandlers) redirectHomeToDefault(w http.ResponseWriter, r *http.Request, set *entity.LocaleSet) bool {
	if !set.Multi() {
		return false
	}
	prefix := set.Prefix(set.Default())
	if prefix == "" {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	target := prefix
	if h.snapshot != nil {
		if snap, err := h.snapshot(r.Context()); err == nil {
			target = snap.Public(prefix)
		}
	}
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusFound)
	return true
}

// failFastIfBusy answers 503 when the pre-cache lookup under scoped gave up on
// a busy pool: the request has used its bound already, so it is flagged now
// instead of waiting a second bound on the same load.
func (h *renderHandlers) failFastIfBusy(w http.ResponseWriter, r *http.Request, scoped context.Context) bool {
	if !database.PoolBusyHit(scoped) {
		return false
	}
	database.NotePoolBusyFrom(r.Context(), scoped)
	h.writeBusy(w, r)
	return true
}

// localeSet is the public locale set; nil (safe to call) on a single-locale
// install and in a route-table build. The error is set when the URL snapshot
// could not be read: a cached page or a redirect still answers then, but a
// page must not be built from the nil set (see the handlers' miss hook).
// Callers pass a ctx under database.WithPoolBusyScope: a give-up here must not
// turn a cached page into a 503.
func (h *renderHandlers) localeSet(ctx context.Context) (*entity.LocaleSet, error) {
	if h.snapshot == nil {
		return nil, nil
	}
	snap, err := h.snapshot(ctx)
	if errors.Is(err, errNoEntityService) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return snap.Locales(), nil
}

// snapshotDegraded reports that pages rendered now may not match the site's
// locale setup (the snapshot or its locale settings could not be read), so
// they must not be cached.
func (h *renderHandlers) snapshotDegraded(ctx context.Context) bool {
	if h.snapshot == nil {
		return false
	}
	snap, err := h.snapshot(ctx)
	if errors.Is(err, errNoEntityService) {
		return false
	}
	return err != nil || snap.Degraded()
}

// homeRoute wraps a homepage load as a route, the way the public "/" handler
// serves it (shared with the admin preview).
func homeRoute(page *PublicPageResponse, outcome pageOutcome, err error) (*routeResult, pageOutcome, error) {
	if err != nil {
		return nil, outcome, err
	}
	if outcome.NotFound || page == nil {
		return &routeResult{NotFound: true}, pageOutcome{Status: http.StatusNotFound, NotFound: true}, nil
	}
	return &routeResult{Page: page, Kind: resolveKindHome}, outcome, nil
}

// handleRenderCatchAll serves every other public path. API and media paths are
// not pages: they keep the JSON 404 they always had.
func (h *renderHandlers) handleRenderCatchAll(w http.ResponseWriter, r *http.Request) {
	h, w, r, done := h.forRequest(w, r)
	if done {
		return
	}
	path := requestPath(r)
	if isReservedPath(path) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if h.typeFeed != nil && h.typeFeed(w, r) {
		return
	}
	scoped := database.WithPoolBusyScope(r.Context())
	set, lookupErr := h.localeSet(scoped)
	serve := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The resolver reads the snapshot itself; a lookup that already gave up
		// on a busy pool must not wait a second bound for it.
		onMiss := func() bool { return lookupErr != nil && h.failFastIfBusy(w, r, scoped) }
		h.serve(w, r, path, onMiss, func() (*routeResult, pageOutcome, error) {
			return h.resolve(r.Context(), path, r)
		})
	})
	bare := path // the path without its locale segment
	if _, rest, ok := set.Resolve(path); ok {
		bare = rest
	}
	if lookupErr != nil && strings.HasSuffix(path, searchPath) {
		// The locale set is unknown: any ".../search" may be a prefixed search,
		// so it is limited like one.
		bare = searchPath
	}
	if bare == searchPath && r.URL.Query().Get("q") != "" && h.searchLimit != nil {
		h.searchLimit(serve).ServeHTTP(w, r)
		return
	}
	serve(w, r)
}

func isReservedPath(path string) bool {
	if urlpattern.MediaPagePath(path) {
		return false // a page called Media, or one under it
	}
	for _, p := range []string{"/api", "/media"} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

func (h *renderHandlers) redirectIfMatched(w http.ResponseWriter, r *http.Request, path string) bool {
	if h.checkRedirect == nil {
		return false
	}
	rd := h.checkRedirect(r.Context(), path)
	if rd == nil {
		return false
	}
	writeRenderRedirect(w, r, &redirectHit{Target: rd.TargetURL, Status: rd.StatusCode, KeepQuery: rd.Expanded})
	return true
}

// slashRedirect answers a 301 to path+"/" (query kept) when the site uses the
// slash form and the request is the slashless form of a page that resolves. It
// runs after the user redirects and is never stored in the page cache.
func (h *renderHandlers) slashRedirect(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	if !urlpattern.SlashEligible(p) || isReservedPath(p) || strings.HasPrefix(p, "/p/") ||
		statichost.IsExport(r.Context()) || h.snapshot == nil {
		return false
	}
	// A scoped context: a snapshot that gave up on a busy pool leaves the
	// request unflagged, so a cached page still answers 200.
	snap, err := h.snapshot(database.WithPoolBusyScope(r.Context()))
	if err != nil || !snap.TrailingSlash() {
		return false
	}
	writeRenderRedirect(w, r, &redirectHit{Target: p + "/", Status: http.StatusMovedPermanently, KeepQuery: true})
	return true
}

// writeRenderRedirect answers with a real HTTP redirect (301 unless the rule
// says 302/307/308).
func writeRenderRedirect(w http.ResponseWriter, r *http.Request, hit *redirectHit) {
	status := hit.Status
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		status = http.StatusMovedPermanently
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	target := hit.Target
	if hit.KeepQuery && r.URL.RawQuery != "" {
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		target += sep + r.URL.RawQuery
	}
	http.Redirect(w, r, target, status)
}

// serve runs the shared flow: cache, onMiss (optional, true = it answered),
// resolve, redirect/404/error, render.
func (h *renderHandlers) serve(w http.ResponseWriter, r *http.Request, path string, onMiss func() bool, load func() (*routeResult, pageOutcome, error)) {
	// Tracking params share the page's cache entry; r keeps the full query so
	// redirects and the listing page still see it.
	q := stripTrackingQuery(r.URL.RawQuery)
	filtered := h.pageFilter.Applies(path)
	// A plugin's cookie answer (request.redirect) makes this response specific
	// to the request: no cache read or write, private headers.
	sessionCookie := h.entryAccess.sessionCookie(r)
	// The age layer: a confirmed visitor's page and a refused answer are
	// private and never stored; the anonymous variant has its own cache scope.
	ag := ageGateFrom(r.Context())
	uncached := h.uncached || uncachedRequest(r.Context()) || h.commentBypass.applies(r) || sessionCookie ||
		ageConfirmed(r.Context()) || (ag != nil && ag.Err != "")
	cv := h.crawler.classify(r, h.hosting) // zero value when the setting is off
	if cv.on && h.crawler.isSwitched(path) {
		r = withCrawlerVary(r) // hit and 304 headers vary too
	}
	// An AI crawler never gets the stored page of a switched post.
	skipHit := cv.ai && crawlerVary(r.Context())
	pageN := pagedQuery(q) // 0 unless the query is exactly the canonical ?page=N, N >= 2
	base, pinned := h.pinnedBase(r.Context())
	cacheable := h.cache != nil && pinned && h.runtime.Enabled() && (q == "" || pageN > 0) && !filtered && !uncached
	key := ""
	var gen uint64
	var hitGen uint64
	if cacheable {
		// Read before the page itself: a purge after this point rejects the
		// variant store below, so no stale compressed copy outlives it.
		hitGen = h.cache.Generation()
		scope := h.engine.Version() + base
		if ag != nil {
			scope += "|age"
		}
		key = cache.RenderedPageKey(scope, path)
		if pageN > 0 { // read-only until a render proves the page has a paged loop
			key = cache.RenderedPageKey(scope, path+"?page="+strconv.Itoa(pageN))
		}
		// A preload refresh skips the read so the page is re-rendered and overwritten.
		if !skipHit {
			if body := h.cachedBody(r, key); len(body) > 0 {
				h.serveCached(w, r, path, key, body, hitGen)
				return
			}
		}
	}

	if onMiss != nil && onMiss() {
		return
	}
	if cacheable && h.snapshotDegraded(r.Context()) {
		cacheable = false
	}
	// Concurrent misses on one key render once: the first request leads, the
	// rest wait for its stored page. A refresh must re-render and a smoke
	// request judges its own render, so neither joins.
	// A key whose last render was not storable (dynamic, degraded, 404) skips
	// the flight too: its followers would only wait to render themselves.
	var call *flightCall
	leader := false
	flightEligible := cacheable && h.flight != nil && !refreshRequested(r.Context()) && !isSmokeRequest(r.Context()) && !cv.ai // a crawler never leads or follows a flight
	// notStorable records that this key's render will not be cached.
	notStorable := func() {
		if flightEligible {
			h.flight.markUnstorable(key)
		}
	}
	if flightEligible && !h.flight.skip(key) {
		call, leader = h.flight.join(key)
		if leader {
			// Covers every exit that does not store: followers then render on their own.
			defer h.flight.finish(key, call, flightResult{})
		} else {
			res, ok := h.flight.wait(r.Context(), call)
			if !ok {
				return // this request's client is gone; the leader is unaffected
			}
			if res.stored {
				h.serveCached(w, r, path, key, res.body, h.cache.Generation())
				return
			}
		}
	}
	if cacheable {
		gen = h.cache.Generation() // before any read of page data
	}
	// Sampled before load(): jsonld.enrich runs inside the loaders.
	pluginFailuresBefore := render.DegradedCount()
	var scope *render.DegradeScope
	if isSmokeRequest(r.Context()) {
		// A smoke request judges its own render only: visitor traffic moves
		// the process-wide counters, never this scope.
		var release func()
		var ctx context.Context
		ctx, scope, release = render.BindDegradeScope(r.Context())
		defer release()
		r = r.WithContext(ctx)
	}
	rr, outcome, err := load()
	if err != nil {
		h.writeFailure(w, r, err)
		return
	}
	if rr.Redirect != nil {
		notStorable()
		writeRenderRedirect(w, r, rr.Redirect)
		return
	}
	var fallback string // matched page_path_fallback prefix; "" on every other view
	if rr.NotFound || outcome.NotFound {
		notStorable()
		if filtered { // an owned prefix is always filtered: a fallback page never takes the cacheable path
			brr, bout, prefix, ok, ferr := h.fallbackBase(r, path)
			if ferr != nil {
				h.writeFailure(w, r, ferr)
				return
			}
			if ok {
				rr, outcome, fallback = brr, bout, prefix
			}
		}
		if fallback == "" {
			if rr.Gone {
				h.writeGone(w, r)
				return
			}
			h.writeNotFound(w, r, path)
			return
		}
	}
	if fallback == "" && h.slashRedirect(w, r) {
		notStorable()
		return
	}

	if rr.Page == nil && rr.Archive == nil && rr.Listing == nil {
		// A route that resolved without any page data must never become a
		// cached blank 200.
		h.logger.ErrorContext(r.Context(), "render: route resolved without page data", "path", path)
		h.writeError(w, r, http.StatusInternalServerError, nil)
		return
	}

	if rr.Locale != "" {
		r = r.WithContext(entity.WithVisibleLocales(r.Context(), rr.Locale))
	}
	// Only a render that can store tells what the cached page is.
	tracks := cv.on && pageN == 0 && !uncached && h.asOfReq == nil && fallback == ""
	if cv.on && rr.Page != nil && switchedPost(rr.Page.Entity) {
		if !crawlerVary(r.Context()) {
			r = withCrawlerVary(r)
		}
		if tracks {
			h.crawler.remember(path, true)
		}
		if cv.ai && q == "" && fallback == "" && !filtered && !uncached && ag == nil && h.asOfReq == nil && !h.crawler.withheld(r.Context(), rr.Page) {
			md, err := h.crawler.build(r, rr.Page.Entity)
			if err == nil {
				writeCrawlerSheet(w, r, md) // never stored
				return
			}
			h.logger.WarnContext(r.Context(), "render: crawler version", "error", err, "path", logSafe(path))
		}
	} else if tracks {
		h.crawler.remember(path, false)
	}
	v, err := h.buildView(r.Context(), r, rr)
	var pe *pageError
	if errors.As(err, &pe) && pe.status == http.StatusNotFound {
		notStorable()
		h.writeNotFoundQuiet(w, r) // e.g. ?page past the last page: not a broken link
		return
	}
	if errors.Is(err, database.ErrPoolBusy) {
		h.writeFailure(w, r, err)
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "render: build view", "error", err, "path", path)
		h.writeError(w, r, http.StatusInternalServerError, nil)
		return
	}
	v.PreviewSite = h.previewSite
	if fallback != "" {
		fallbackView(v)
	}
	if rr.Page != nil && rr.Page.Entity != nil {
		h.entryAccess.apply(r.Context(), r, v, rr.Page.Entity.Attributes, sessionCookie)
	}
	// A visitor without access gets the teaser; after joining they must see the
	// body, so the teaser is never shared or stored (Vary: Cookie, revalidate).
	gatedTeaser := v.EntryAccess != nil && v.EntryAccess.Gated && !v.EntryAccess.Granted
	if !filtered && h.sectionFiltered(v) {
		filtered = true // private, never stored, no 304 (private and storable below use it)
	}
	if fallback != "" && gatedTeaser {
		h.writeNotFoundQuiet(w, r) // a gate refusal is not a broken link; the plugin is not called
		return
	}
	var cookies []sdk.SetCookie
	if filtered {
		res := h.applyPageFilter(r, path, fallback, v)
		cookies = res.cookies
		if fallback != "" {
			if !res.found {
				h.writeNotFound(w, r, path) // cookies are dropped with the 404
				return
			}
			fallbackTitle(v, res.title)
			if h.slashRedirect(w, r) { // only a claimed path redirects
				return
			}
		}
	}
	var failuresBefore int64
	if h.dataFailures != nil {
		failuresBefore = h.dataFailures()
	}
	var buf bytes.Buffer
	v.Ctx = r.Context()
	// Keep in sync with the sandboxCSP condition in writeHTML: a page served
	// sandboxed must not carry frames (a sandboxed PDF viewer is blocked).
	v.NoFrames = h.communityScripts != nil && h.communityScripts() // such pages get sandboxCSP
	if err := h.engine.RenderPage(&buf, v); err != nil {
		if !h.renderAsOfFallback(r.Context(), &buf, v, err) {
			h.countRenderFailure()
			h.logger.ErrorContext(r.Context(), "render: page", "error", err, "path", logSafe(path))
			h.writeError(w, r, http.StatusInternalServerError, v)
			return
		}
	}
	if ag != nil {
		out := h.injectAgeGate(r, v, buf.Bytes())
		buf.Reset()
		buf.Write(out)
	}

	// a failed query reports no items, not a missing page: that degrades below instead
	if v.LoopOutOfRange != nil && *v.LoopOutOfRange && (h.dataFailures == nil || h.dataFailures() == failuresBefore) {
		notStorable()
		h.writeNotFoundQuiet(w, r) // a paged loop has no such page
		return
	}

	// A page with a failed section is served, but never cached: the failure
	// may be transient (plugin func, DB blip) and must not stick for the TTL.
	// Sections are executed twice (trial, then page); documented in THEMES.md.
	// A failed Related query or widget lookup (recent, terms, srcset, menu)
	// degrades the page the same way, as does a plugin template func or
	// render-time filter that failed, timed out, overran its output cap or
	// was skipped by a breaker (render.NoteDegraded).
	degraded := bytes.Contains(buf.Bytes(), []byte(render.SectionFailedMarker)) ||
		(v.Uncacheable != nil && *v.Uncacheable) ||
		render.DegradedCount() != pluginFailuresBefore ||
		(h.dataFailures != nil && h.dataFailures() != failuresBefore)
	if scope != nil && (bytes.Contains(buf.Bytes(), []byte(render.SectionFailedMarker)) ||
		(v.Uncacheable != nil && *v.Uncacheable) || scope.Count() > 0) {
		// Counted by the smoke gate; the page itself is still served. Only
		// this request's own signals count, never the shared counters above.
		h.logger.ErrorContext(r.Context(), "render: page degraded", "path", path)
	}
	if database.PoolBusyHit(r.Context()) {
		// A bounded acquire gave up while building the page and a caller
		// rendered without the data (menus, fonts, settings): never serve or
		// cache that as a page.
		h.writeBusy(w, r)
		return
	}
	private := degraded || filtered || uncached
	if filtered && statichost.IsExport(r.Context()) {
		w.Header().Set(staticexport.RenderPageHeader, "1")
	}
	// storable is the page-cache write condition. The validators use the same
	// one: a response the cache would not keep (preview, dynamic, a page past
	// a paged loop) must not answer 304 either.
	storable := cacheable && !private && !gatedTeaser && !v.Preview && !v.Dynamic && (pageN == 0 || (v.PagedLoop != nil && *v.PagedLoop))
	// Stored before the response is written (in memory, microseconds) so the
	// followers are released without waiting for this client's network write.
	policy := policyOf(private)
	if !private && (gatedTeaser || ag != nil) {
		policy = pageGated
	}
	stored := false
	if storable {
		ok, err := h.cache.SetIfGenerationTagged(r.Context(), key, buf.Bytes(), h.pageTTLFor(v), gen, pageCacheTags(v)...)
		if err != nil {
			h.logger.Warn("render: cache set failed", "error", err)
		}
		stored = ok && err == nil
	}
	if flightEligible {
		if stored {
			h.flight.markStorable(key)
		} else if !storable {
			h.flight.markUnstorable(key)
		}
	}
	if leader {
		h.flight.finish(key, call, flightResult{body: buf.Bytes(), stored: stored})
	}
	pluginhost.WriteSetCookies(w, r, cookies)
	// Static mode: the page is rewritten for the static site and carries no
	// comment token, so it is written here, without validators or variants.
	if out, ok := h.staticPage(r, buf.Bytes()); ok {
		h.writePage(w, r, http.StatusOK, out, policy)
		return
	}
	// The stored and shared bytes stay the template. A personal view (private,
	// preview, any query but ?page=N and tracking params) gets the form filled with its own token,
	// private and never a 304. Every other view gets the shell: a placeholder
	// the loader fills from /-/comments/form/{id}, so the page keeps its public
	// (or gated) policy, validators and variants. A form the shell cannot read
	// falls back to the personal fill.
	body := buf.Bytes()
	personal := private || v.Preview || (q != "" && pageN == 0)
	if !personal {
		if out, ok := h.slot.shell(body); ok {
			body = out
		} else {
			personal = true
		}
	}
	if personal {
		if out, ok := h.slot.fill(r, buf.Bytes()); ok {
			h.writeHTML(w, r, http.StatusOK, out, true)
			return
		}
	}
	if pv := h.validators; storable && pv != nil {
		// Hash exactly the bytes that get written (the shell on a form page), so
		// a later hit agrees.
		sum := fingerprintSum(body)
		now := pv.clock()
		since := pv.stamp(key, sum, now)
		setValidators(w.Header(), sum, since, now)
		if notModified(r, sum, since, now) {
			h.writeNotModified(w, r, body, policy)
		} else {
			h.writePage(w, r, http.StatusOK, body, policy)
		}
	} else {
		h.writePage(w, r, http.StatusOK, body, policy)
	}
}

// staticPage returns the static-mode body of a public GET/HEAD response; false
// in served mode. It runs after the page cache (the cache keeps the template
// bytes, so a mode switch needs no purge) and before commentSlot.fill (the
// loader replaces the form, so no token is issued here).
func (h *renderHandlers) staticPage(r *http.Request, body []byte) ([]byte, bool) {
	hs := statichost.HostingFrom(r.Context(), h.hosting.Load())
	if !hs.IslandsOn() || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return nil, false
	}
	live := h.liveFn
	if live == nil {
		live = func(p string) bool { return staticLivePath(p, "") }
	}
	return staticRewrite{hs: hs, export: statichost.IsExport(r.Context()), live: live}.page(body), true
}

// serveCached answers from a cached page body: a redirect created after the
// page was cached wins, then validators (304) and the encoded variant. hitGen
// is the cache token read before the page itself.
func (h *renderHandlers) serveCached(w http.ResponseWriter, r *http.Request, path, key string, body []byte, hitGen uint64) {
	// A flight follower started before the leader recorded the path: re-check.
	if !crawlerVary(r.Context()) && h.crawler.classify(r, h.hosting).on && h.crawler.isSwitched(path) {
		r = withCrawlerVary(r)
	}
	// The redirect lookup is cheap (cached in the redirect service).
	if h.redirectIfMatched(w, r, path) {
		return
	}
	if h.slashRedirect(w, r) {
		return
	}
	// Static mode: rewrite for the static site before the comment slot, so no
	// token is ever issued; no validators, never a 304, no stored variant.
	p := pagePublic
	if ageGateFrom(r.Context()) != nil {
		p = pageGated
	}
	if out, ok := h.staticPage(r, body); ok {
		h.writePage(w, r, http.StatusOK, out, p)
		return
	}
	// A hit is always the canonical page (no query but tracking parameters, no bypass), so a page with a
	// comment form is sent as its shell: public, with validators and variants,
	// computed over the shell bytes. Followers of a flight come through here too.
	// A form the shell cannot read is filled per request: private, no validators.
	if out, ok := h.slot.shell(body); ok {
		body = out
	} else if out, ok := h.slot.fill(r, body); ok {
		h.writeHTML(w, r, http.StatusOK, out, true)
		return
	}
	var fp []byte
	if pv := h.validators; pv != nil {
		sum := fingerprintSum(body)
		now := pv.clock()
		since := pv.stamp(key, sum, now)
		setValidators(w.Header(), sum, since, now)
		if notModified(r, sum, since, now) {
			h.writeNotModified(w, r, body, p)
			return
		}
		var fpBuf [fingerprintLen]byte
		fp = binary.BigEndian.AppendUint64(fpBuf[:0], sum)
	}
	enc, packed := h.encodedVariantFP(r, key, body, fp, hitGen)
	h.writeHTMLEncoded(w, r, http.StatusOK, body, p, enc, packed)
}

// pageTTLFor is the cache lifetime of v's page: the configured TTL, capped by
// the view's own MaxCacheAge (for example a today-relative query loop).
func (h *renderHandlers) pageTTLFor(v *render.PageView) time.Duration {
	ttl := h.pageCacheTTL()
	if v.MaxCacheAge > 0 && v.MaxCacheAge < ttl {
		ttl = v.MaxCacheAge
	}
	return ttl
}

// pageCacheTags: every page may show other entities (recent/query funcs in any
// layout, related, breadcrumbs, alternates, refs), so it always carries
// TagAnyEntity; its own entity tag lets an own-entity drop reach it.
func pageCacheTags(v *render.PageView) []string {
	tags := []string{cache.TagAnyEntity}
	id := v.EntityID
	if id == "" && v.Entity != nil {
		id = v.Entity.ID
	}
	if u, err := uuid.Parse(id); err == nil {
		tags = append(tags, cache.EntityTag(u))
	}
	return tags
}

// pagedQuery is N when rawQuery is exactly "page=N" in canonical decimal form
// with 2 <= N <= render.MaxQueryPage, else 0: the only query a page cache key
// is built for (after stripTrackingQuery).
func pagedQuery(rawQuery string) int {
	s, ok := strings.CutPrefix(rawQuery, "page=")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 2 || n > render.MaxQueryPage || strconv.Itoa(n) != s {
		return 0
	}
	return n
}

// cachedBody returns the cached page for key, or nil on a miss or a refresh.
func (h *renderHandlers) cachedBody(r *http.Request, key string) []byte {
	if refreshRequested(r.Context()) {
		return nil
	}
	body, err := h.cache.Get(r.Context(), key)
	if err != nil {
		return nil
	}
	return body
}

func (h *renderHandlers) pageCacheTTL() time.Duration {
	if ttl := h.runtime.TTL(); ttl > 0 {
		return ttl
	}
	if h.cacheTTL > 0 {
		return h.cacheTTL
	}
	return config.DefaultPageCacheTTL
}

func (h *renderHandlers) writeNotFound(w http.ResponseWriter, r *http.Request, path string) {
	if h.log404 != nil && !isPrefetch(r) {
		h.log404(redactPreviewToken(path), r.Referer(), r.UserAgent())
	}
	h.writeNotFoundQuiet(w, r)
}

// writeNotFoundQuiet is writeNotFound without the 404-log entry, for pages that
// exist but are not Go-served (a gate refusal is not a broken link).
func (h *renderHandlers) writeNotFoundQuiet(w http.ResponseWriter, r *http.Request) {
	h.writeMissing(w, r, http.StatusNotFound)
}

// writeGone answers 410 with the theme's not-found page for the URL of an
// entry in Trash. The page is never stored, so a restore shows at once.
func (h *renderHandlers) writeGone(w http.ResponseWriter, r *http.Request) {
	h.writeMissing(w, r, http.StatusGone)
}

// writeMissing renders the not-found page with status; only a 404 is stored.
func (h *renderHandlers) writeMissing(w http.ResponseWriter, r *http.Request, status int) {
	key, gen, storeOK := h.notFoundKey(r) // gen before any page data is read
	storeOK = storeOK && status == http.StatusNotFound
	now := time.Now()
	var body []byte
	hit := false
	if storeOK {
		body, hit = h.notFound.get(key, gen, now)
	}
	if !hit {
		// Only a miss pays for this: a stored body was built from a healthy
		// snapshot and stays readable, but a degraded one must not be kept.
		storeOK = storeOK && !h.snapshotDegraded(r.Context())
		before := render.DegradedCount()
		var failuresBefore int64
		if h.dataFailures != nil {
			failuresBefore = h.dataFailures()
		}
		v, built := h.errorViewBuilt(r, &routeResult{NotFound: true})
		var buf bytes.Buffer
		if err := h.engine.RenderNotFound(&buf, v); err != nil {
			h.logger.ErrorContext(r.Context(), "render: 404", "error", err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		body = buf.Bytes()
		degraded := bytes.Contains(body, []byte(render.SectionFailedMarker)) ||
			(v.Uncacheable != nil && *v.Uncacheable) ||
			render.DegradedCount() != before ||
			(h.dataFailures != nil && h.dataFailures() != failuresBefore)
		if storeOK && built && !degraded && !v.Preview && !v.Dynamic && !database.PoolBusyHit(r.Context()) {
			h.notFound.put(key, body, gen, now.Add(h.pageTTLFor(v)))
		}
	}
	// Per request and after the store: the store keeps the template bytes.
	if out, ok := h.staticPage(r, body); ok {
		body = out
	}
	h.writeHTML(w, r, status, body, true)
}

// notFoundKey is the store key of a 404 for r and the page-cache token to
// check it against; ok is false when this 404 must be rendered afresh and not
// stored (the same rules as a page-cache read, and any query). The snapshot
// state is checked by the caller, on a miss only.
func (h *renderHandlers) notFoundKey(r *http.Request) (key string, gen uint64, ok bool) {
	if h.notFound == nil || h.cache == nil || !h.runtime.Enabled() {
		return "", 0, false
	}
	base, pinned := h.pinnedBase(r.Context())
	if !pinned {
		return "", 0, false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return "", 0, false
	}
	path := requestPath(r)
	ctx := r.Context()
	if r.URL.RawQuery != "" || len(path) > maxNotFoundPath ||
		h.uncached || uncachedRequest(ctx) || h.commentBypass.applies(r) ||
		isSmokeRequest(ctx) || refreshRequested(ctx) || hiddenLocalesServed(ctx) ||
		h.pageFilter.Applies(path) {
		return "", 0, false
	}
	return h.engine.Version() + base + "\x00" + path, h.cache.Generation(), true
}

// writeFailure maps a loader error to a themed error page.
func (h *renderHandlers) writeFailure(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, database.ErrPoolBusy) {
		h.logger.DebugContext(r.Context(), "render: pool busy", "path", logutil.CapField(r.URL.Path))
		h.writeBusy(w, r)
		return
	}
	var pe *pageError
	if errors.As(err, &pe) {
		if pe.status == http.StatusNotFound {
			h.writeNotFound(w, r, requestPath(r))
			return
		}
		h.writeError(w, r, pe.status, nil)
		return
	}
	h.logger.ErrorContext(r.Context(), "render: load", "error", err, "path", logutil.CapField(r.URL.Path))
	h.writeError(w, r, http.StatusInternalServerError, nil)
}

func (h *renderHandlers) countRenderFailure() {
	if h.renderFailed != nil {
		h.renderFailed()
	}
}

func (h *renderHandlers) writeError(w http.ResponseWriter, r *http.Request, status int, v *render.PageView) {
	if v == nil {
		v = h.errorView(r, &routeResult{NotFound: true})
	}
	v.Ctx = r.Context()
	var buf bytes.Buffer
	if err := h.engine.RenderError(&buf, v, status); err != nil {
		h.countRenderFailure()
		http.Error(w, http.StatusText(status), status)
		return
	}
	body := buf.Bytes()
	if out, ok := h.staticPage(r, body); ok {
		body = out
	}
	h.writeHTML(w, r, status, body, true)
}

// errorView builds the site chrome for an error page; if even that fails the
// page renders without it.
func (h *renderHandlers) errorView(r *http.Request, rr *routeResult) *render.PageView {
	v, _ := h.errorViewBuilt(r, rr)
	return v
}

// errorViewBuilt is errorView that also reports whether the full view was
// built (false: the chrome-less fallback, never stored).
func (h *renderHandlers) errorViewBuilt(r *http.Request, rr *routeResult) (*render.PageView, bool) {
	v, err := h.buildView(r.Context(), r, rr)
	built := err == nil && v != nil
	if !built {
		v = &render.PageView{BaseURL: determineBaseURL(r), Path: requestPath(r)}
	}
	v.Ctx = r.Context()
	v.PreviewSite = h.previewSite
	return v, built
}

// directoryMarker is how writeHTML recognises a rendered registry directory
// page, for fresh renders and page-cache hits alike. A theme emits it on the
// root of such a page, on the legacy sections path and in builder (page_doc)
// output.
var directoryMarker = []byte(`data-hm-directory`)

// pagePolicy is the cache policy of a written page. Precedence when several
// apply: private, then gated, then public.
type pagePolicy uint8

const (
	pagePublic pagePolicy = iota
	pageGated
	pagePrivate
)

func policyOf(private bool) pagePolicy {
	if private {
		return pagePrivate
	}
	return pagePublic
}

// writeHTML writes a rendered document with the renderer's headers. private
// marks responses that must not be shared-cached (degraded pages,
// errors).
func (h *renderHandlers) writeHTML(w http.ResponseWriter, r *http.Request, status int, body []byte, private bool) {
	h.writePage(w, r, status, body, policyOf(private))
}

// writePage is writeHTML with an explicit cache policy.
func (h *renderHandlers) writePage(w http.ResponseWriter, r *http.Request, status int, body []byte, p pagePolicy) {
	h.writeHTMLEncoded(w, r, status, body, p, httpx.EncodingNone, nil)
}

// writeHTMLEncoded is writeHTML for a body that is also available compressed
// (packed, in coding enc): the headers follow the plain body, the wire bytes
// are the compressed ones. The compression middleware leaves a response that
// already carries a Content-Encoding alone.
func (h *renderHandlers) writeHTMLEncoded(w http.ResponseWriter, r *http.Request, status int, body []byte, p pagePolicy, enc httpx.Encoding, packed []byte) {
	// The country preselect is per response, after the cache: the stored and
	// hashed bytes stay the template, so a changed body drops its packed copy.
	if ag := ageGateFrom(r.Context()); ag != nil && ag.Country != "" {
		if out, ok := fillAgeCountry(body, ag.Country); ok {
			body, packed = out, nil
		}
	}
	if h.asOfReq != nil && !h.asOfPlain {
		body, packed = h.asOfReq.decorate(r, body), nil
	} else if h.siteBar != nil {
		body, packed = h.siteBar(r, body), nil
	}
	hd := w.Header()
	h.setPageHeaders(hd, r, body, p)
	if packed != nil {
		body = packed
		hd.Set("Content-Encoding", string(enc))
		hd.Add("Vary", "Accept-Encoding")
		hd.Set("Content-Length", strconv.Itoa(len(body)))
	}
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// writeNotModified answers a conditional request for a public page: the 200's
// headers (Cache-Control incl. the directory TTL, CSP) and no body. The
// compression middleware adds no Vary to a bodiless 304, so it is set here to
// match the 200: Accept-Encoding only while compression is on (the 200 gets it
// from the middleware or from a stored variant). A Range request skips the
// middleware, so its 200 lacks the Vary its 304 carries; a spare Vary on a 304
// is harmless.
func (h *renderHandlers) writeNotModified(w http.ResponseWriter, r *http.Request, body []byte, p pagePolicy) {
	hd := w.Header()
	h.setPageHeaders(hd, r, body, p)
	hd.Del("Content-Type")
	if h.encodeCached != nil && h.encodeCached() {
		hd.Add("Vary", "Accept-Encoding")
	}
	w.WriteHeader(http.StatusNotModified)
}

// setPageHeaders sets the headers that follow the plain body: content type,
// cache policy, CSP and the plugin sandbox.
func (h *renderHandlers) setPageHeaders(hd http.Header, r *http.Request, body []byte, p pagePolicy) {
	hd.Set("Content-Type", "text/html; charset=utf-8")
	if p == pagePrivate {
		hd.Set("Cache-Control", cachePrivate)
		hd.Set("Vary", "Cookie")
	} else if p == pageGated {
		hd.Set("Cache-Control", cacheGated)
		hd.Set("Vary", "Cookie")
	} else if bytes.Contains(body, directoryMarker) {
		hd.Set("Cache-Control", cachePublicDirectory)
	} else {
		hd.Set("Cache-Control", cachePublic)
	}
	if crawlerVary(r.Context()) {
		hd.Add("Vary", "User-Agent") // after Set("Vary","Cookie") above, so both survive
	}
	applyRenderSecurityHeaders(hd, h.csp(), extrasOf(r.Context(), h.cspExtras).merge(pluginExtras(h.pluginCSPHosts())))
	// A page is sandboxed when its own body links a community plugin.js, or when
	// some community script is live site-wide. The live check is a REQUIRED
	// guard, not a transition aid: the body marker only sees plugin.js, while
	// head-filter scripts, gated sections and partials, and islands carry no
	// marker. It can go only once the engine emits an explicit marker for every
	// community script path.
	if h.linksCommunityScript(body) || (h.communityScripts != nil && h.communityScripts()) {
		// Its own enforced header: sandbox is ignored in Report-Only, and CSP
		// headers combine (the intersection applies). Set even with
		// SECURITY_HEADERS_DISABLED: it is a safety control, not a hardening extra.
		hd.Add("Content-Security-Policy", sandboxCSP)
	}
}

// pluginScriptSrc is how pages link a plugin script: src="/p/<name>/assets/plugin.js".
var pluginScriptSrc = []byte(`src="/p/`)

const pluginScriptTail = "/assets/plugin.js"

// linksCommunityScript reports whether body links the plugin.js of a
// community-origin plugin.
func (h *renderHandlers) linksCommunityScript(body []byte) bool {
	if h.communityPlugin == nil {
		return false
	}
	for rest := body; ; {
		i := bytes.Index(rest, pluginScriptSrc)
		if i < 0 {
			return false
		}
		rest = rest[i+len(pluginScriptSrc):]
		end := bytes.IndexByte(rest, '"')
		if end < 0 {
			return false
		}
		if name, ok := strings.CutSuffix(string(rest[:end]), pluginScriptTail); ok && !strings.Contains(name, "/") && h.communityPlugin(name) {
			return true
		}
	}
}

// pluginCSPHosts is the set of the enabled plugins' csp hosts; the zero set
// when nothing is set.
func (h *renderHandlers) pluginCSPHosts() pluginhost.CSPSet {
	if h.pluginCSP == nil {
		return pluginhost.CSPSet{}
	}
	return h.pluginCSP()
}

// csp is the public policy: the strict one when the engine's theme opted in,
// plus the font and style hosts the theme lists (theme.json csp.fontHosts /
// csp.styleHosts). Preview and canvas responses do not use it.
func (h *renderHandlers) csp() string {
	base := renderCSP
	if s, ok := h.engine.(interface{ StrictScripts() bool }); ok && s.StrictScripts() {
		base = renderCSPStrict
	}
	if t, ok := h.engine.(interface{ ThemeCSPHosts() (style, font []string) }); ok {
		style, font := t.ThemeCSPHosts()
		base = cspWithExtras(base, cspExtras{Style: style, Font: font})
	}
	return base
}

// applyRenderSecurityHeaders overrides the global DENY/frame-ancestors 'none'
// so the admin editor can frame same-origin pages, and widens img/frame
// sources. It only replaces what the global middleware set (it is a no-op for
// the CSP when headers are disabled).
// The CSP (base) gains the extras' origins (captcha, tag vendors, plugins).
func applyRenderSecurityHeaders(hd http.Header, base string, extras cspExtras) {
	hd.Set("X-Frame-Options", "SAMEORIGIN")
	csp := cspWithExtras(base, extras)
	for _, name := range []string{"Content-Security-Policy", "Content-Security-Policy-Report-Only"} {
		if hd.Get(name) != "" {
			hd.Set(name, csp)
		}
	}
}

// captchaProvider is the captcha provider whose origins the CSP should allow:
// "" when none is set up, its secret cannot be read (no widget is rendered, the
// same CaptchaUsable test captchaWidgetFor applies) or the settings cannot be read.
func (s *Server) captchaProvider(ctx context.Context) string {
	if s.spam == nil {
		return ""
	}
	set, err := s.spam.Settings.Get(ctx)
	if err != nil || !s.spam.CaptchaUsable(set) {
		return ""
	}
	return set.Provider
}

var errNoEntityService = errors.New("no entity service")

// urlSnapshotOrErr is the URL snapshot, or an error when the server has no
// entity service (route-table builds, errNoEntityService); callers treat that
// as a one-locale site.
func (s *Server) urlSnapshotOrErr(ctx context.Context) (*entity.URLSnapshot, error) {
	if s.entityService == nil {
		return nil, errNoEntityService
	}
	return s.entityService.URLRegistry().Snapshot(ctx)
}

// logSafe strips line breaks from a request value so it cannot forge log lines.
func logSafe(s string) string {
	s = strings.ReplaceAll(s, "\n", "")
	return strings.ReplaceAll(s, "\r", "")
}
