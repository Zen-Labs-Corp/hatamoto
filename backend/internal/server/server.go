// Package server provides the HTTP server and routing configuration.
package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/analytics"
	"hatamoto.dev/core/internal/auditlog"
	"hatamoto.dev/core/internal/auditstate"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authbridge"
	"hatamoto.dev/core/internal/author"
	"hatamoto.dev/core/internal/authstate"
	"hatamoto.dev/core/internal/cdnpurge"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/comment/identity"
	"hatamoto.dev/core/internal/commentsubmit"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/consent"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/emaillog"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/fonts"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18nstore"
	"hatamoto.dev/core/internal/idle"
	"hatamoto.dev/core/internal/importjob"
	"hatamoto.dev/core/internal/indexnow"
	"hatamoto.dev/core/internal/installstats"
	"hatamoto.dev/core/internal/llmstxt"
	"hatamoto.dev/core/internal/mailsettings"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/media/modern"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/pluginevents"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/pmlink"
	"hatamoto.dev/core/internal/previewlink"
	"hatamoto.dev/core/internal/previewpin"
	"hatamoto.dev/core/internal/previewsite"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/refindex"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/reviewflow"
	"hatamoto.dev/core/internal/runenv"
	"hatamoto.dev/core/internal/safefetch"
	"hatamoto.dev/core/internal/schemaimpact"
	"hatamoto.dev/core/internal/sectiontemplate"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/session"
	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/spam"
	"hatamoto.dev/core/internal/standing"
	"hatamoto.dev/core/internal/statichost"
	"hatamoto.dev/core/internal/statictrigger"
	"hatamoto.dev/core/internal/tags"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/core/internal/trash"
	"hatamoto.dev/core/internal/twofactor"
	"hatamoto.dev/core/internal/updater"
	"hatamoto.dev/core/internal/user"
	"hatamoto.dev/core/internal/webhook"
	"hatamoto.dev/core/internal/worker"
	"hatamoto.dev/sdk"
)

// Server represents the HTTP server.
type Server struct {
	hosting statichost.Holder // static hosting snapshot; static_hosting.go

	// communityLive overrides communityScriptsLive; tests only.
	communityLive func() bool
	// communityPluginFn overrides communityPlugin; tests only.
	communityPluginFn func(name string) bool

	cfg *config.Config
	db  *database.DB
	// mux is built once in setupRoutes and never changes afterwards; routes is
	// its registration root (and the record behind Routes()). router is the
	// served handler: global middleware around mux with JSON 404/405 bodies.
	mux    *http.ServeMux
	routes *httpx.Group
	router http.Handler
	logger *slog.Logger
	// modulePrefixes are the mounted module/route prefixes (module_routes.go).
	modulePrefixes []string
	// storeFullWarnAt is the unix time of the last upload store full warning.
	storeFullWarnAt atomic.Int64
	// mediaFormats stores the modern-format switches and the rebuild state.
	mediaFormats mediaFormatStore
	// mediaRebuilder runs the image rebuild; mediaFormatsSvc is the admin's view of it.
	mediaRebuilder  *media.Rebuilder
	mediaFormatsSvc *mediaFormatsService
	// formatPolicy answers currentMediaFormats; nil means every format is on.
	formatPolicy func(context.Context) media.Formats
	sessionStore *session.Store
	userTokens   *auth.UserTokens
	siteConfig   *siteconfig.Store
	i18n         *i18nstore.Store // owner overrides of public core strings; nil: English only
	historyAPI   historyReader    // nil: /api/v1/history answers 503
	// historyYears replaces the retention-cap read of the history API (tests); nil reads siteConfig.
	historyYears   func(context.Context) (*int, error)
	pluginSiteInfo *pluginhost.SiteInfoCache   // site.info outside runs; cleared on settings save
	siteDerived    atomic.Pointer[siteDerived] // buildSiteView's decodes, per site config pointer
	// accessSettings replaces the site-config read behind the site access gate
	// (tests); lastAccess is the last settings read, kept for a failed read.
	accessSettings func(context.Context) (siteaccess.Settings, error)
	lastAccess     atomic.Pointer[siteaccess.Settings]
	stringsMemo    atomic.Pointer[stringsMemo] // parsed theme string overrides of the last config
	httpServer     *http.Server

	// Infrastructure
	infra *Infrastructure

	// aiFilesState remembers what llms.txt and llms-full.txt last held; nil in
	// tests that skip it. The flights share one build of each file between
	// concurrent cache misses.
	aiFilesState   *llmstxt.Store
	llmsFlight     database.Flight[llmsResult]
	llmsFullFlight database.Flight[llmsResult]
	// llmsHostMu serialises the builds of requests whose host differs from the
	// shared build's (only possible when no site address is configured).
	llmsHostMu sync.Mutex
	// llmsLast is the last good build of each file (0 llms.txt, 1
	// llms-full.txt), served while a rebuild runs; one copy per file, so a
	// varying Host header cannot grow it. llmsBuilding counts running builds per base.
	llmsLast     [2]atomic.Pointer[llmsCopy]
	llmsBuilding [2]llmsBuilds

	// Services
	authService *auth.Service
	twoFactor   *twofactor.Service
	passkeys    *twofactor.Passkeys
	// validateSession resolves API session tokens; nil means authService's.
	// Route tests set a fake so they need no database.
	validateSession middleware.SessionValidator
	// validateAPICookie resolves the API session cookie (API-kind sessions
	// only); nil means authService's.
	validateAPICookie  middleware.SessionValidator
	apiCSRFKeyOnce     sync.Once
	apiCSRFKeyVal      []byte
	entityService      *entity.Service
	formUsage          *entity.FormUsageIndex           // where each form is placed; cleared by entity changes
	previewLinks       *previewlink.Store               // shared draft preview links; nil without a database
	previewSites       *previewsite.Store               // shared preview sites; nil without a database
	previewSiteGate    *previewSiteGate                 // nil without a secret or store
	previewPinStore    *previewpin.Store                // preview site pins; nil without a database (admin deps)
	previewPins        previewPinStore                  // the same store as the public handlers see it; tests inject fakes
	previewPinNotifier *previewPinNotifier              // creator mail of new pins; nil without mail, users or a database
	previewPinClaims   func(*http.Request) *auth.Claims // test seam: the signed-in session of /-/preview/open; nil = production lookup
	mediaService       *media.Service
	trash              *trash.Service  // Trash of entries and media; nil without a site config
	pmSigner           *pmlink.Signer  // /-/pm/ link tokens; nil without a secret
	bundles            bundleSource    // /-/pm/ bundle layouts; nil without a database
	bundleSlots        chan struct{}   // one token per running bundle stream
	mediaStorage       media.BlobStore // the media store; nil for local disk
	logoSizes          logoSizeCache   // logo pixel sizes by URL; see render_logo.go
	menuService        *menu.Service
	formService        *form.Service
	spam               *spam.Pipeline // nil in tests that skip spam checks
	spamStore          *spam.Store
	seoStore           *seo.Store     // site-wide SEO templates; nil in tests that skip them
	consentStore       *consent.Store // cookie consent settings; nil in tests that skip them
	consentCounter     *consent.Counter
	tagsStore          *tags.Store // tracking (tag manager) settings; nil in tests that skip them
	// publicContentAPIOn overrides the public content API switch read; a
	// test seam (nil in production).
	publicContentAPIOn func(context.Context) bool
	// mcpOAuthOn overrides the MCP sign-in switch read; a test seam.
	mcpOAuthOn func(context.Context) bool
	// publicContentAsOfOn overrides the ?as_of switch read; a test seam.
	publicContentAsOfOn func(context.Context) bool
	// publicAsOfLastChange overrides history's LastChange for the public ?as_of; a test seam.
	publicAsOfLastChange func(ctx context.Context, at time.Time) (time.Time, bool, error)
	// publicAsOfSources caches the sources behind the public API's ?as_of.
	publicAsOfSources *asOfCache
	seoLogOnce        sync.Once
	indexNow          *indexnow.Runner // nil in demo mode
	indexNowBaseWarn  sync.Once
	purge             *cdnpurge.Runner // nil when no purge target is set, and in demo mode
	purgeBaseWarn     sync.Once
	spamVerifier      *spam.HTTPVerifier
	emailService      *email.Service
	// comments is the comment store (nil without a database or server secret).
	comments *comment.Service
	// commentIdentity confirms commenter emails and signs hm_c (nil = confirm route 404s).
	commentIdentity        *identity.Service
	commentSubmit          *commentsubmit.Pipeline // nil until setupComments: the post route answers 404
	commentPost            commentPostHooks        // test seams; zero value = production lookups
	commentSlot            *commentSlot            // fills the comment form per view; nil until setupComments
	commentBypass          *commentBypass          // keeps visitors with own non-public comments off the page cache
	mailStore              smtpSettingsStore
	emailLog               *emaillog.Store
	fonts                  *fonts.Store  // owner fonts; nil in tests that skip them
	fontsGoogle            *fonts.Google // one-off Google Fonts downloads for the admin
	applyMu                sync.Mutex    // serialises applyEmail end to end
	emailMu                sync.Mutex    // guards emailRes and emailApplied
	emailRes               emailResolution
	emailApplied           bool // a configuration has been applied since boot
	formConfirmationSender formConfirmationSender
	confirmThrottle        confirmationThrottle
	formRates              ipFreeLimiter
	uploadsInFlight        atomic.Int32 // multipart bodies being read, see maxConcurrentUploads
	apiKeyService          *auth.APIKeyService
	mcpOAuth               *mcpoauth.Store         // MCP sign-in store (ADR 0020); nil without a database
	provisioner            *authbridge.Provisioner // user provisioning for sign-in providers; published in Start
	// Test seams for /health and /ready; nil means the database and apiKeyService.
	pingDB                 func(context.Context) error
	keyValid               func(ctx context.Context, raw string) bool
	sectionTemplateService *sectiontemplate.Service
	redirectService        *redirect.Service
	agentWriter            *agents.Writer
	agentLogHandlers       *agents.LogHandlers // nil unless AGENT_LOG_INGEST + secret
	agentLogTailer         *agents.Tailer      // nil unless AGENT_LOG_INGEST + AGENT_LOG_PATH/AGENT_LOG_CADDY_PATH
	agentAdminHandlers     *agents.AdminHandlers
	agentFirstCrawl        *agents.FirstCrawlTracker
	robotsPolicy           agents.RobotsStore
	analyticsService       *analytics.Service
	analyticsHandlers      *analytics.Handlers
	geoHolder              *analytics.GeoHolder // nil unless HATAMOTO_GEOIP_DB is set; reloads the country database
	taxonomyService        *taxonomy.Service
	termGroups             *taxonomy.TermGroupStore
	taxonomyHandlers       *taxonomy.Handlers
	authors                *author.Store
	//lint:ignore SA1019 the rollback mirror API stays mounted until the author package is removed
	authorHandlers *author.Handlers

	entitySink        *pluginhost.EntitySink
	apiKeyRateLimiter *middleware.APIKeyRateLimiter

	// Repositories
	userRepo user.Repository
	// entityRepo is the shared entity repository used by handlers that
	// need to reach the new City-Page-Restore (§3.5) methods without
	// going through the entityService facade.
	entityRepo entity.EntityRepository

	// Background workers
	scheduler *worker.Scheduler
	updater   *updater.Updater
	stats     *installstats.Service
	// health is the install stats health collector. It is a pointer swapped in
	// by SetStats, so middleware built before SetStats counts into it too.
	health atomic.Pointer[installstats.Health]
	// stopStatsFlush ends the health flush goroutine and flushes once more.
	stopStatsFlush func()
	// webhooks queues and manages outgoing webhooks; webhookDeliverer sends them.
	webhooks         *webhook.Service
	changesets       *changeset.Engine
	reviewFlow       *reviewflow.Flow
	stagedSets       stagedCache
	webhookDeliverer *webhook.Deliverer
	// pluginEvents stores and forwards the events plugins emit; pluginEventDeliverer calls the subscribers.
	pluginEvents         *pluginevents.Service
	pluginEventDeliverer *pluginevents.Deliverer
	// webhookDeliveryOn is true when a scheduled job will send queued webhooks.
	webhookDeliveryOn bool
	// stopProbes ends the probe counter's flush goroutine (set by buildHandler).
	stopProbes func()

	// updatesSvc is the admin's Update now runner; Shutdown waits for it.
	updatesSvc *adminUpdates
	// backups is the admin's backup service; Shutdown waits for its runs.
	backups *adminBackups
	// offsite takes the scheduled off-site backups (set with the backups).
	offsite    *offsiteService
	offsiteAdm *offsiteAdmin
	backupKeys *backupKeys // the saved backup encryption key; nil without a database
	// admin hands late services (updates, backups) to the live admin and to the
	// retained deps (nil in a route-table build that failed). See admin_mount.go.
	admin *adminHolder
	// adminDeps is the admin's wiring, built once; every swap builds a new
	// Admin from a copy. adminMu guards it and serialises address changes.
	adminDeps   admin.Deps
	adminMu     sync.Mutex
	adminBundle atomic.Pointer[adminBundle]
	// sink is where s.routes registers; it lets the first admin mount land on
	// its own mux while the route table still records it.
	sink *routeSink
	// addrStore persists the admin address (nil without a database).
	addrStore addressStore
	addrState atomic.Pointer[admin.AddressState]
	// oldPrefixes are the addresses the admin used to have (in memory only).
	oldPrefixes atomic.Pointer[[]string]
	// newAdmin builds an Admin; nil means admin.New. Tests inject failures.
	newAdmin func(admin.Deps) (*admin.Admin, error)
	// updaterProblem says why updater is nil, when it is.
	updaterProblem string
	// importManager runs the admin's WordPress import (nil without a database).
	importManager *importjob.Manager

	// pluginStatusFn overrides the runtime's statuses (tests).
	pluginStatusFn func() []pluginhost.Status

	// plugins loads the WASM plugins from the plugin directory and
	// registers their hook handlers on s.hooks.
	plugins *pluginhost.Runtime
	// pluginDB is the runtime's database service (nil before plugins are set up).
	pluginDB *pluginhost.PluginDB
	// stopRollbackWatch removes the failed-call observer of the automatic plugin rollback.
	stopRollbackWatch func()
	// mailQuotas holds the owner-set mail.send quotas (nil before plugins are set up).
	mailQuotas *pluginhost.MailQuotaStore

	// hooks is the plugin action/filter engine. Created at the top of
	// setupDependencies so services built later (entity, lead) can capture
	// it; its lifecycle context is set in Start.
	hooks *hooks.Engine

	// renderEngine renders the public site from the Go theme. nil unless
	// the theme loaded; nil only after a theme load failure, which fails Start.
	renderEngine *render.Engine
	// renderData backs the engine's recent/terms/menu/srcset funcs.
	renderData *renderData

	// impact answers "what uses this content type's fields"; see schemaImpact.
	impactOnce sync.Once
	impact     *schemaimpact.Analyzer

	// packages installs plugin and theme packages and applies them live.
	packages *packages.Manager
	// preview signs and verifies theme-preview cookies (nil without packages).
	preview *themePreview
	// asOf gates as-of (past) rendering; nil disables.
	asOf *asOfGate
	// branchView gates the branch view; nil without a secret, a session check or a branch store.
	branchView *branchGate

	// pluginSettings persists per-plugin settings (hatamoto_plugin_settings).
	pluginSettings *pluginhost.SettingsStore

	// pluginSettingsStore is the settings API's view of pluginSettings
	// (an interface so handlers are testable without a database).
	pluginSettingsStore pluginSettingsStore

	// Lifecycle context of background work. Cancelled by Shutdown.
	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc
	uploadCache     *uploadCache // staged plugin uploads kept open between reads

	// pageRuntime is the live page-cache on/off and lifetime; renderHandlers
	// are the public handlers, kept for the preloader. Both nil until the
	// render routes are mounted.
	pageRuntime    *pageCacheRuntime
	renderHandlers *renderHandlers
	mediaGate      *mediaGate    // nil: no media is gated
	mediaNames     mediaNameFunc // nil: public media carry no download name
	mediaAccess    *media.AccessIndex
	mediaDeleted   *deletedMediaIndex // paths of deleted media history keeps; nil gates none
	pageCache      *pageCacheService

	// mediaPage serves a page whose address is under /media (see media_page.go);
	// nil without the rendered site.
	mediaPage http.Handler

	// staticTrigger turns content changes into debounced static exports. Nil
	// unless static export is wired (worker process); every call is nil-safe.
	staticTrigger *statictrigger.Trigger
	// exportNotify mails the owners when an export starts failing. Nil
	// without a mail service.
	exportNotify *exportFailNotifier
	// packagesBooted is set once setupPackages applied what is installed; a
	// package change before that is the boot reconcile, not an edit.
	packagesBooted atomic.Bool
	// hostingSvc is the Hosting page's service. setupStaticExport runs before
	// the admin exists, so buildAdminDeps copies it into the admin's deps.
	hostingSvc admin.HostingService

	// compressOn is the live "Compress responses" switch read by the
	// compression middleware. New turns it on; the stored setting overrides it
	// once loaded. The zero value (test shells) is off.
	compressOn atomic.Bool

	// cspMode is the live page protection mode (cspModeCfg, cspModeReport or
	// cspModeEnforce), loaded with the stored site setting. The zero value
	// follows cfg.Security.CSPEnforce, so test shells keep that semantics.
	cspMode atomic.Int32

	// lastReq is the UnixNano time of the latest request; the memory releaser
	// reads it to tell an idle process from a busy one.
	lastReq atomic.Int64

	// idle paces the background loops: they stretch to a shared beat once no
	// request (probes aside) has arrived for the pool idle time. Nil in test
	// shells, where every loop keeps its plain cadence.
	idle *idle.Gate

	// compressCheck is the last public-address compression check (nil until
	// one finished); compressCheckMu serialises runs.
	compressCheck   atomic.Pointer[compressionResult]
	compressCheckMu sync.Mutex

	// renderErr is a failed theme load with rendering enabled; Start returns it.
	renderErr error

	// smokeServer is the supervisor's loopback health probe (smoke_listener.go).
	smokeServer *http.Server
	smokeMu     sync.Mutex // one smoke pass at a time
}

// New creates a new server instance.
func New(cfg *config.Config, db *database.DB, logger *slog.Logger) *Server {
	// Hydrate the package-level canonical slug from validated config so
	// adapters can read it without a Server-struct hop.
	// config.Validate() (called from app.Main before this point)
	// guarantees cfg.Hatamoto.CanonicalSlug is non-empty.
	canonicalTenantSlug = cfg.Hatamoto.CanonicalSlug
	middleware.SetTrustedProxies(cfg.Admin.TrustedProxies)
	applyTrustedCDN(cfg, db, logger)

	s := &Server{
		cfg:               cfg,
		publicAsOfSources: &asOfCache{now: time.Now},
		db:                db,
		mux:               http.NewServeMux(),
		logger:            logger,
		idle:              newIdleGate(cfg),
	}
	s.compressOn.Store(true)
	c := llmsFlightCap(cfg.Database.LLMsAcquireTimeout)
	s.llmsFlight.Cap, s.llmsFlight.HardCap = c, c
	s.llmsFullFlight.Cap, s.llmsFullFlight.HardCap = c, c

	s.setupInfrastructure()
	s.setupDependencies()
	s.setupRender()
	s.setupPackages()
	s.setupRoutes()
	s.registerNotFound()
	s.router = s.qaWrap(wrapFault(s.buildHandler()))

	return s
}

// applyTrustedCDN turns on the HATAMOTO_TRUSTED_CDN preset: the persisted (or
// built-in) edge ranges become the CDN trust set and the log ingest uses the
// same set to spot edge addresses. Preset off touches nothing. No request-path
// work: the list is loaded once here and swapped in memory afterwards.
func applyTrustedCDN(cfg *config.Config, db *database.DB, logger *slog.Logger) {
	if cfg.Admin.TrustedCDN != "cloudflare" {
		return
	}
	var persist agents.RangePersister
	if db != nil {
		persist = agents.NewRangeRepository(db)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	set := agents.LoadCDN(ctx, persist)
	middleware.SetTrustedCDN(set)
	agents.SetLogEdgeCheck(middleware.IsTrustedCDNIP)
	logger.Info("trusted CDN preset on: reading the visitor address from CF-Connecting-IP behind Cloudflare edge ranges",
		slog.Int("ranges", len(set)), slog.Bool("refresh", !agentRangesOff()))
}

// Handler is the fully wired HTTP handler (site, API, MCP), for callers that
// drive the server without listening (tests).
func (s *Server) Handler() http.Handler { return s.router }

// csrfKey is the key of the API cookie CSRF token. It is derived from the
// server secret under its own label (distinct from the admin's), or random per
// process when no secret is set, so tokens then die on restart. Computed lazily
// so test Server literals need no setup.
func (s *Server) csrfKey() []byte {
	s.apiCSRFKeyOnce.Do(func() {
		if s.cfg == nil || s.cfg.Secret == "" {
			k := make([]byte, 32)
			_, _ = rand.Read(k)
			s.apiCSRFKeyVal = k
			return
		}
		m := hmac.New(sha256.New, []byte(s.cfg.Secret))
		m.Write([]byte("hatamoto/api/csrf"))
		s.apiCSRFKeyVal = m.Sum(nil)
	})
	return s.apiCSRFKeyVal
}

// setupInfrastructure initializes the in-process cache.
func (s *Server) setupInfrastructure() {
	s.infra = NewInfrastructure(s.logger)
}

// setupDependencies initializes services and repositories.
func (s *Server) setupDependencies() {
	// Hooks engine first: later services (entity events) and plugins
	// register against it.
	s.hooks = hooks.New(s.logger)

	// Repositories
	s.userRepo = user.NewPostgresRepository(s.db)

	// Entity repositories
	schemaRepo := entity.NewPostgresSchemaRepository(s.db)
	entityRepo := entity.NewPostgresEntityRepository(s.db)
	entityRepo.SetAuditTx(s.entityAuditTx)
	s.entityRepo = entityRepo

	// Sessions: server-side admin session store.
	s.sessionStore = session.NewStore(s.db)
	s.userTokens = auth.NewUserTokens(s.db)

	// Site config: the singleton row holding branding/theme/settings. Hot
	// path (every public page render) so it caches with a 60s TTL inside the
	// store.
	s.siteConfig = siteconfig.NewStore(s.db, s.logger)
	s.i18n = i18nstore.New(s.db, s.logger, i18n.Public())

	// Services. tenantLookupAdapter reads name from hatamoto_site_config.
	s.authService = auth.NewService(s.userRepo, &tenantLookupAdapter{siteConfig: s.siteConfig}, s.sessionStore)
	s.initTwoFactor()
	if s.demoOn() {
		s.authService.NeverLock(s.cfg.Demo.LoginEmail)
	}
	s.entityService = entity.NewService(schemaRepo, entityRepo, s.logger)
	s.entityService.SetPluginAudit(s.entityAuditTx)
	s.formUsage = entity.NewFormUsageIndex(s.entityService)
	// The block and theme_part types are created by code, not a migration.
	if s.db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		st, err := entity.EnsureReuseSchemas(ctx, s.db.Pool(), s.logger)
		cancel()
		if err != nil {
			s.logger.Error("builder reuse schemas", slog.String("error", err.Error()))
		}
		s.entityService.SetReuseStatus(st)
	}
	// v2 linking sync: every UpdateEntity now reindexes outbound links and,
	// on slug change, rewrites every <a data-entity-id> pointing at
	// this entity to its new canonical URL (ADR §4.3, Phase 1 §E).
	entity.SetURLRegistry(s.entityService.URLRegistry())
	// Schema settings feed the sitemap structure; drop cached sitemaps when a
	// schema changes.
	// URL patterns live in schema settings, so rendered pages go too.
	s.entityService.SetOnSchemaChange(func() {
		s.invalidateSitemaps(context.Background())
		s.invalidateRendered(context.Background())
		s.voidStandingForSchemas(context.Background())
	})
	s.entityService.SetLinkSync(&entityLinkSyncAdapter{db: s.db, urls: s.entityService.URLRegistry(), changed: s.invalidateRendered})
	s.entityService.SetPathObserver(s.onEntityMoved)
	s.entityService.SetOrderObserver(s.invalidateRendered)
	s.entityService.SetSchemaPatternObserver(s.onSchemaPatternChanged)
	s.entityService.SetLiveObserver(s.onEntitiesLive)
	s.entityService.SetArchiveObserver(s.revokePreviewLinks)
	s.entityService.SetUnpublishStore(entity.NewUnpublishStore(s.db))
	s.previewLinks = previewlink.New(s.db)
	s.previewSites = previewsite.New(s.db)
	pins := previewpin.New(s.db)
	s.previewPinStore, s.previewPins = pins, pins
	// {year}/{month}/{day} URL tokens are read in the site time zone.
	s.entityService.URLRegistry().SetTimezone(func(ctx context.Context) string {
		if cfg, err := s.siteConfig.Get(ctx); err == nil {
			return cfg.Timezone
		}
		return ""
	})

	// Public dates (formatDate, bound date fields) print in the site time zone.
	// The cached config only: a page render has already loaded it, and a date
	// format must never start a database load of its own.
	render.SetSiteTimezone(func() string {
		if cfg := s.siteConfig.Cached(); cfg != nil {
			return cfg.Timezone
		}
		return ""
	})

	// The public locale prefix is read from the site settings.
	s.entityService.URLRegistry().SetLocales(s.siteConfig.LocaleSource())
	s.entityService.URLRegistry().SetTrailingSlash(s.siteConfig.TrailingSlashSource())

	// Media service
	mediaRepo := media.NewPostgresRepository(s.db)
	// app.Main refuses to start on an invalid object storage configuration; a
	// caller that skipped that check gets a store that fails every call, never
	// a silent write to local disk.
	mediaConfig, _ := media.ConfigFromServer(s.cfg.Server, os.Getenv, s.logger)
	if s.demoOn() {
		mediaConfig.MaxTotalBytes = int64(s.cfg.Demo.MediaQuotaMB) * 1024 * 1024
	}
	s.mediaStorage = mediaConfig.Store
	s.mediaService = media.NewService(mediaRepo, mediaConfig, s.logger)
	s.mediaService.SetAudit(s.auditFromCtx)
	if s.siteConfig != nil {
		s.mediaService.SetLimitSource(media.OverridesFrom(s.siteConfig.MediaLimits))
	}
	if s.siteConfig != nil {
		var trashEnts trash.Entities
		if s.entityService != nil {
			trashEnts = s.entityService
		}
		s.trash = trash.New(trashEnts, s.mediaService, s.siteConfig, s.logger)
	}
	if s.cfg.Secret != "" {
		s.pmSigner = pmlink.New(s.cfg.Secret)
	}
	if s.db != nil {
		s.mediaNames = cachedMediaName(dbMediaName(s.db), time.Now)
		s.bundles = media.NewBundleStore(s.db)
		s.mediaService.SetFileRefs(history.NewStore(s.db).MediaReferenced)
		s.historyAPI = history.NewStore(s.db)
		s.mediaDeleted = newDeletedMediaIndex(history.NewStore(s.db).DeletedMedia)
	}
	s.bundleSlots = make(chan struct{}, sdk.MediaBundleStreams)
	s.mediaService.SetChangeObserver(s.onMediaChange)
	s.mediaAccess = media.NewAccessIndex(s.db, media.ServedOffSite(mediaConfig.BaseURL, s.cfg.PublicSite.BaseURL))
	s.mediaFormats = mediaFormatStore{site: s.siteConfig}
	s.formatPolicy = s.mediaFormats.policy
	s.mediaService.SetFormatPolicy(s.formatPolicy)
	s.mediaFormatsSvc = s.newMediaFormats()

	// Menu service
	menuRepo := menu.NewPostgresRepository(s.db)
	s.menuService = menu.NewService(menuRepo, s.logger)
	s.menuService.SetAudit(s.auditFromCtx)
	s.menuService.SetArchivePaths(func(ctx context.Context, schema string) string {
		if cfg, ok := s.urlSnapshot(ctx).Config(schema); ok {
			return cfg.ArchivePath
		}
		return ""
	})
	s.menuService.SetChangeObserver(s.invalidateRendered) // plugin menus.* writes bypass the handlers

	// Section template service
	sectionTemplateRepo := sectiontemplate.NewPostgresRepository(s.db)
	s.sectionTemplateService = sectiontemplate.NewService(sectionTemplateRepo, s.logger)

	// Form service
	formRepo := form.NewPostgresRepository(s.db)
	s.formService = form.NewService(formRepo, s.logger)
	s.formService.SetObserver(formPurgeObserver{hooks: s.hooks})
	attachFormFileStore(s.formService, s.logger, s.cfg.Server.FormUploadMaxTotalBytes())
	s.seoStore = seo.NewStore(s.db.Pool())
	s.aiFilesState = llmstxt.NewStore(s.db.Pool())
	s.consentStore = consent.NewStore(s.db.Pool())
	s.consentCounter = consent.NewCounter(s.db.Pool())
	s.tagsStore = tags.NewStore(s.db.Pool())
	spamStore := spam.NewStore(s.db.Pool())
	spamVerifier := spam.NewHTTPVerifier(spam.NewClient(), nil)
	s.spamStore, s.spamVerifier = spamStore, spamVerifier
	s.spam = &spam.Pipeline{
		Settings:  spamStore,
		Verifier:  spamVerifier,
		SecretKey: spam.SecretKey(s.cfg.Secret),
		TimingKey: spam.TimingKey(s.cfg.Secret),
	}

	// Email service. It is always built (even with no SMTP host) so saved
	// admin settings can bring it to life later; the resolver then picks saved
	// settings over the server's SMTP_* environment.
	s.mailStore = mailsettings.NewStore(s.db.Pool())
	s.emailLog = emaillog.NewStore(s.db.Pool())
	s.fonts = fonts.NewStore(s.db.Pool())
	s.fontsGoogle = fonts.NewGoogle(safefetch.NewClient(safefetch.ClientOptions{Timeout: 20 * time.Second}))
	emailUsable := false
	emailSvc, err := email.NewService(envEmailConfig(s.cfg.SMTP), s.logger)
	if err != nil {
		s.logger.Warn("failed to initialize email service", slog.String("error", err.Error()))
	} else {
		s.emailService = emailSvc
		emailSvc.SetSiteNameSource(s.siteName)
		emailSvc.SetSiteLocationSource(s.siteLocation)
		emailSvc.SetRecorder(s.emailLog)
		s.formConfirmationSender = emailSvc
		bootCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		res := s.applyEmail(bootCtx)
		cancel()
		emailUsable = res.Source != emailSourceNone && emailSvc.IsConfigured()
	}
	warnUnsendableNotifications(context.Background(), s.logger, s.cfg.Environment,
		emailUsable, s.countFormsWithNotifyEmail)

	// Entity events and before_save hook (plugin host).
	s.entitySink = pluginhost.NewEntitySink(s.hooks, s.logger)
	sinks := entity.FanoutSink{s.entitySink}
	if !s.demoOn() {
		s.indexNow = indexnow.New(s.newIndexNowResolver(), s.logger, indexnow.Options{})
		sinks = append(sinks, indexNowSink{r: s.indexNow})
		if s.purge = s.newPurgeRunner(); s.purge != nil {
			sink := purgeSink{r: s.purge, logger: s.logger}
			if s.db != nil {
				sink.users = refindex.NewStore(s.db).UsersOf
			}
			sinks = append(sinks, sink)
		}
	}
	s.entityService.SetEvents(sinks)
	s.entitySink.SetLocaleLookup(func(ctx context.Context, id uuid.UUID) string {
		e, err := s.entityService.GetEntity(ctx, id)
		if err != nil {
			return ""
		}
		return e.Locale
	})
	s.registerRenderInvalidation()
	s.setupWebhooks()
	s.setupPluginEvents()
	s.entityService.SetBeforeSave(pluginhost.BeforeSave(s.hooks))

	// API key service
	s.apiKeyService = auth.NewAPIKeyService(s.db, s.logger)
	s.apiKeyRateLimiter = middleware.NewAPIKeyRateLimiter()
	if s.db != nil {
		s.mcpOAuth = mcpoauth.NewStore(s.db, mcpoauth.Options{})
	}
	provDeps := authbridge.ProvisionerDeps{
		Users:      user.NewPostgresRepository(s.db),
		Identities: user.NewIdentityStore(s.db),
		Sessions:   s.sessionStore,
		Keys:       s.apiKeyService,
		Tokens:     s.userTokens,
		AdminPath:  s.adminPathValue,
		Now:        time.Now,
		Audit:      s.recordProvisionerAudit,
	}
	if s.mcpOAuth != nil { // never a typed nil in the interface
		provDeps.Grants = s.mcpOAuth
	}
	s.provisioner = authbridge.NewProvisioner(provDeps)

	// Knowledge / segmentation services deleted in Phase 6 along with
	// the rest of the AI-Visibility platform — see notes above.

	// Redirect / 404 monitor service
	s.redirectService = redirect.NewService(s.db, s.logger)
	s.redirectService.SameHostOnly = s.demoOn()
	s.redirectService.SetLogPolicy(s.log404Policy)
	s.redirectService.SetOnChange(s.notifyRedirectsChanged)
	s.redirectService.SetAudit(s.auditFromCtx)

	// Agent (AI crawler) hit capture. Page paths are resolved to entities in the
	// writer goroutine, off the request path.
	// Partitions are ensured here, not only by the optional scheduler job, so
	// hits never fall into the DEFAULT partition when HATAMOTO_WORKER=off.
	ensureCtx, cancelEnsure := context.WithTimeout(context.Background(), 15*time.Second)
	worker.NewAgentHitsPartitionWorker(s.db, 2, 3, s.logger).EnsureCurrentAndNext(ensureCtx)
	cancelEnsure()
	s.agentWriter = agents.NewWriter(agents.NewRepository(s.db), agents.Default(), s.newAgentResolver(), s.logger)
	// s.hooks exists here (created earlier in New); both observers are cheap
	// no-ops until a plugin subscribes to agent.hit / agent.first_crawl.
	s.agentFirstCrawl = agents.NewFirstCrawlTracker(agents.NewFirstCrawlRepository(s.db), agents.Default(),
		pluginhost.AgentFirstCrawlObserver(s.hooks), s.logger)
	hitObserver := pluginhost.AgentHitObserver(s.hooks)
	s.agentWriter.SetObserver(func(hits []agents.Hit) {
		s.agentFirstCrawl.OnHits(hits)
		hitObserver(hits)
	})
	s.agentLogHandlers = newAgentLogHandlers(s.cfg.AgentAnalytics, s.agentWriter, s.logger)

	// Initialize scheduler (optional - can be nil if running API-only mode).
	// The scheduler hosts core maintenance jobs only; plugin tickers run in
	// the plugin via the plugin.Starter contract.
	if s.cfg.Server.EnableWorker {
		s.scheduler = worker.NewScheduler(s.db, s.logger)
		s.scheduler.SetRecorder(worker.NewStatusStore(s.db))
		s.scheduler.SetIdle(s.idle)
		if d := disabledWorkerJobs(); len(d) > 0 {
			s.logger.Info("worker jobs disabled by WORKER_DISABLE_JOBS", "jobs", d)
		}

		// Scheduled publishing — promotes entities in the 'scheduled' status
		// to 'published' once published_at falls due. Ticks every minute so a
		// post lands close to its slot rather than compounding with the
		// frontend's 300s ISR window. Takes the DB directly; the promotion is
		// a single indexed UPDATE ... RETURNING and deliberately does not go
		// through entity.UpdateStatus, which replaces a still-future published_at with NOW().
		publishWorker := worker.NewPublishWorker(s.db, s.logger)
		publishWorker.SetEvents(scheduledPublishSink{s: s, next: s.entitySink})
		publishWorker.SetAuditTx(s.entityAuditTx)
		if workerJobEnabled("publish") {
			s.scheduler.SetPublishWorker(publishWorker)
			s.scheduler.SetUnpublishWorker(worker.NewUnpublishWorker(s.db, s.logger, unpublishSink{s: s}))
		}

		// Daily retention purge: expired sessions (previously no scheduled caller).
		if workerJobEnabled("retention_purge") {
			retention := worker.NewRetentionPurgeWorker(s.sessionStore, s.logger)
			retention.AddPurge("user tokens", s.userTokens.PurgeExpired)
			retention.AddPurge("email log", s.emailLog.Purge)
			s.addFormRetention(retention)
			s.addCommentRetention(retention)
			s.addMCPOAuthRetention(retention)
			s.scheduler.SetRetentionPurgeWorker(retention)
		}

		// Agent hits: monthly partitions (2 ahead, >=90d retention) and the
		// 30-day client-IP truncation. With HATAMOTO_WORKER=off the migration's
		// pre-created partitions still accept writes until 2027-01.
		if workerJobEnabled("agent_hits_partition") {
			s.scheduler.SetAgentHitsPartitionWorker(worker.NewAgentHitsPartitionWorker(s.db, 2, 3, s.logger))
		}
		if workerJobEnabled("agent_hits_maintenance") {
			s.scheduler.SetAgentHitsMaintenanceWorker(worker.NewAgentHitsMaintenanceWorker(s.db, 5000, s.logger))
		}

		// Agent verification: one worker backs both jobs. Ranges are persisted
		// (migration 011) and loaded before the first verify; a failed download
		// keeps the old ranges and never touches hits.
		if workerJobEnabled("agent_ranges_refresh") || workerJobEnabled("agent_verify") {
			ranges := agents.NewRangeStore()
			persist := agents.NewRangeRepository(s.db)
			verifyWorker := agents.NewVerifyWorker(agents.NewVerifyRepository(s.db), agents.Default(),
				agents.NewVerifier(ranges, nil), agents.NewRefresher(agents.Default(), nil, ranges, persist),
				ranges, persist, s.logger)
			if workerJobEnabled("agent_ranges_refresh") {
				s.scheduler.SetAgentRangesRefreshWorker(verifyWorker)
			} else {
				verifyWorker.NoRangeRefresh()
			}
			if workerJobEnabled("agent_verify") {
				s.scheduler.SetAgentVerifyWorker(verifyWorker)
			}
		}

		// Crawler hits recorded without a page get linked to it by path, daily.
		if workerJobEnabled(attributionBackfillJob) {
			if err := s.scheduler.ScheduleJitter(attributionBackfillJob, 24*time.Hour, time.Hour, 10*time.Minute, s.runAttributionBackfillJob); err != nil {
				s.logger.Error("agent attribution backfill not scheduled", "error", err)
			}
		}

		// Batched prune of high-churn tables (404 log: 90 days unless the
		// SEO 404 monitor settings say otherwise).
		if workerJobEnabled("prune") {
			pw := worker.NewPruneWorker(s.db, 5000, s.logger)
			pw.SetRetention404(s.retention404Days)
			pw.SetAuditRetention(s.auditRetentionDays)
			s.scheduler.SetPruneWorker(pw)
		}

		// Entity-version retention: coalesce identical-consecutive versions and
		// keep the newest N per entity (Settings > Publishing > Versions, read on
		// every run) plus every version that was ever live, unless the owner
		// capped history in years. The cap only lifts that protection here;
		// history rows are pruned by history_retention.
		if s.entityRepo != nil && workerJobEnabled("entity_versions") {
			keep := func(ctx context.Context) (int, error) {
				if s.siteConfig == nil {
					return 0, errors.New("site config unavailable")
				}
				c, err := s.siteConfig.Get(ctx)
				if err != nil {
					return 0, err
				}
				if c == nil {
					return 0, errors.New("site config empty")
				}
				return c.EntityVersionsKeep, nil
			}
			vw := worker.NewEntityVersionWorker(s.entityRepo, keep, s.logger)
			if s.db != nil && s.siteConfig != nil {
				vw.SetHistory(nil, s.siteConfig.HistoryRetentionYears)
			}
			s.scheduler.SetEntityVersionWorker(vw)
			if s.demoOn() {
				s.scheduler.SetEntityVersionInterval(10 * time.Minute)
			}
		}

		// The owner's history cap: its own job, so turning off entity_versions does not
		// keep history forever, and turning this off stops every history delete.
		if s.db != nil && s.siteConfig != nil && workerJobEnabled("history_retention") {
			s.scheduler.SetHistoryRetentionWorker(worker.NewHistoryRetentionWorker(
				history.NewStore(s.db), s.siteConfig.HistoryRetentionYears, s.logger))
		}

		// Entries and media that stayed in Trash past the owner's retention.
		if s.trash != nil && workerJobEnabled("trash_purge") {
			s.scheduler.SetTrashPurgeWorker(worker.NewTrashPurgeWorker(s.trash, s.logger))
		}

		s.scheduleWebhooks()
		s.schedulePluginEvents()
	}
	s.logWebhookDelivery()

	// Analytics: pageviews and AI referrals, rolled up daily.
	s.analyticsService = analytics.NewService(analytics.NewPostgresRepository(s.db), s.logger)
	s.analyticsHandlers = analytics.NewHandlers(s.analyticsService)
	s.setupTraffic()
	s.robotsPolicy = agents.NewRobotsRepository(s.db)
	s.agentAdminHandlers = agents.NewAdminHandlers(agents.NewAdminStore(s.db), agents.Default(),
		s.agentWriter.Stats)

	// Taxonomy (Phase 2) — first-class tags + categories across all
	// entity schemas, backed by hatamoto_terms + hatamoto_entity_terms
	// (migration 113). Pure additive: existing JSONB attributes.tags
	// remain valid; the new store runs in parallel.
	taxonomyRepo := taxonomy.NewPostgresRepository(s.db)
	s.taxonomyService = taxonomy.NewService(taxonomyRepo, s.logger)
	s.taxonomyService.SetAudit(s.auditFromCtx)
	s.taxonomyService.SetMoveObserver(s.onTermsMoved)
	s.taxonomyService.SetChangeObserver(s.invalidateRendered)
	s.termGroups = taxonomy.NewTermGroupStore(s.db)
	s.taxonomyService.SetGroupStore(s.termGroups)
	s.taxonomyHandlers = taxonomy.NewHandlers(s.taxonomyService, s.logger)
	s.setupChangesets()
	s.scheduleEntryRefsRebuild()
	s.schedulePreviewSweep()

	// Bylines come from people (person entities); hatamoto_authors is only the
	// rollback mirror the resolver keeps in step (internal/person). The store
	// and handlers stay for the deprecated /api/v1/authors only.
	s.authors = author.NewStore(s.db)
	s.authorHandlers = author.NewHandlers(s.authors, s.logger)
	s.authorHandlers.OnChange = func(r *http.Request) { s.invalidateRendered(r.Context()) }
	s.entityService.SetBylines(person.NewByline(s.db.Pool()))

	// Plugins load last; their hooks register on the engine.
	pluginhost.BindHostHooks(s.hooks)
	s.setupPlugins()
	s.mediaGate = &mediaGate{index: s.mediaAccess, check: pluginhost.NewAccessChecker(s.plugins, s.hooks, s.logger),
		provider: newEntryAccess(nil, s.plugins).provider, staff: s.mediaStaff}
	s.setupStanding()
	s.scheduleStandingDigest()
	s.scheduleUserAccess()
	s.wireModuleJobs()
	s.wireModuleMail()
	s.wireAgentPolicy()
	s.setupComments()
	s.scheduleCommentDraftsPurge()
	s.setupCommentNotify()
	s.setupPreviewPinDigest()
	s.warnCommentsWithoutAddressAtBoot()
	s.setupStaticExport()
}

// buildHandler wraps the finished mux in the global middleware. It runs after
// setupRoutes: the mux is never modified once served.
func (s *Server) buildHandler() http.Handler {
	// First listed runs outermost.
	deps := s.newInterceptDeps()
	s.stopProbes = deps.probes.Stop
	var legacy legacySessions
	if s.sessionStore != nil {
		legacy = s.sessionStore
	}
	chain := []httpx.Middleware{
		// Stamps the request time for the idle memory releaser.
		s.activityMiddleware,
		// Security headers — applied first so every response includes them.
		s.securityHeadersMiddleware,
	}
	// Logging and recovery
	chain = append(chain, s.recoveryChain()...)
	chain = append(chain,
		quietAgeConfirm,
		middleware.RequestLogger(s.logger, s.redactLogPath, middleware.ShortUserAgent(s.logPathHidesSecret)),
		requestIDMiddleware,
		// Inside the request logger so the 404 is logged; before everything that
		// would hand the path to code that refuses invalid UTF-8.
		rejectInvalidPath,
		expireLegacyCookies(legacy, s.logger),
		// Outside the intercept and the demo banner (which needs plain bytes), inside
		// the request logger so the logged size is what goes on the wire.
		httpx.Compress(s.compressOn.Load),
		// Before the demo middlewares and the mux: it answers scanner probes and
		// signed-out admin requests with the standard 404, and nothing between it
		// and the mux may change a response.
		interceptMiddleware(deps),
	)
	if runenv.Staging() {
		// Outermost, so intercept answers and every other response carry it too.
		chain = append([]httpx.Middleware{stagingNoindex}, chain...)
	}
	if s.demoOn() {
		validate := s.validateSession
		if validate == nil {
			validate = s.authService.ValidateBearerSession
		}
		chain = append(chain, s.demoWriteLimit(validate), demoBanner) // innermost: it sees the page, not the headers added around it
	}
	return httpx.Chain(chain...)(s.dispatcher())
}

// securityHeadersMiddleware sets standard security headers on every response.
// CSP ships as an enforcing Content-Security-Policy by default; CSP_ENFORCE=false
// or the stored site choice switches it to Report-Only (see csp_mode.go), HSTS is only
// added in production (never on local HTTP demo), and the whole thing can be
// short-circuited via SECURITY_HEADERS_DISABLED for local debugging.
func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, h := range s.baseSecurityHeaders() {
			w.Header().Set(h.Name, h.Value)
		}
		next.ServeHTTP(w, r)
	})
}

// mountOpsRoutes registers health, readiness and media. A "GET" pattern also
// serves HEAD, so HEAD never falls through to the render catch-all.
func mountOpsRoutes(r *httpx.Group, health, ready, media http.HandlerFunc) {
	r.HandleFunc("GET /health", health)
	r.HandleFunc("GET /ready", ready)
	r.HandleFunc("GET /media/{rest...}", media)
}

// log404PolicyTimeout bounds the settings read behind the 404 log policy.
const log404PolicyTimeout = 250 * time.Millisecond

// log404Policy is the 404 logging policy from the SEO 404 monitor settings. It
// runs on the request path: a warm cache answers at once and a cold read is
// bounded by log404PolicyTimeout, after which the default (log everything) or
// the last good copy applies. Without a store every 404 is logged.
func (s *Server) log404Policy() redirect.Log404Policy {
	ctx, cancel := context.WithTimeout(context.Background(), log404PolicyTimeout)
	defer cancel()
	m := s.seoSettings(ctx)
	if m == nil {
		return redirect.Log404Policy{}
	}
	return redirect.Log404Policy{Disabled: m.Monitor404.Disabled, Ignore: m.Monitor404.IgnorePatterns}
}

// retention404Days is the 404 log retention in days for the prune worker. A
// missing store gives the default, never a shorter period.
func (s *Server) retention404Days(ctx context.Context) int {
	if m := s.seoSettings(ctx); m != nil {
		return m.Monitor404.Days()
	}
	return seo.DefaultRetention404
}

// auditRetentionDays is the admin audit and agent call retention in days for
// the prune worker. Any failure is an error: the worker then skips the audit
// prunes, so an unreadable setting never shortens retention.
func (s *Server) auditRetentionDays(ctx context.Context) (admin, agent int, err error) {
	if s.siteConfig == nil {
		return 0, 0, errors.New("site config unavailable")
	}
	c, err := s.siteConfig.Get(ctx)
	if err != nil {
		return 0, 0, err
	}
	if c == nil {
		return 0, 0, errors.New("site config empty")
	}
	return c.AuditRetentionDays, c.AgentAuditRetentionDays, nil
}

// setupRoutes configures all API routes.
//
// Pure orchestrator after Phase 4. Mounts root-level routes, then
// frames the /api/v1 hierarchy: rate-limited public auth (login) and the
// /track beacon, the AuthMiddleware-protected admin group, and the
// publicTenantMiddleware-fronted public CMS group. Inside each group
// it dispatches to the per-domain mount methods defined in
// server_core.go (CMS surface). Phase 6 deleted the matching
// server_platform.go (AI-Visibility surface) along with all 87 of its
// routes; what survives is core + plugin-mounted endpoints only.
func (s *Server) setupRoutes() {
	// Health check endpoints (no auth required)
	// Serve uploaded media files (public route)
	s.sink = &routeSink{mux: s.mux, forward: s.forwardToAdmin()}
	s.routes = httpx.NewGroup(s.sink, "")
	mountOpsRoutes(s.routes, s.handleHealth, s.handleReady, s.handleServeMedia)

	// Fixed catch-alls answer paths no core route owns with a JSON 404 (or
	// 405 when the path has a route under another method).
	notFound := s.unmatchedHandler()
	{
		// With render on, the page catch-alls (mountRenderRoutes) serve GET,
		// so only the other methods get a catch-all here.
		methods := catchAllMethods
		if s.renderEngine != nil {
			methods = methods[1:]
		}
		mountCatchAll(s.routes, "", notFound, methods...)
	}

	// API v1 routes
	{
		r := s.routes.Group("/api/v1")
		// Unauthed: public auth + analytics /track.
		s.mountCoreUnauthedAPIRoutes(r)

		// Protected routes — AuthMiddleware applied once at the group
		// level so each mount method below can assume an authenticated
		// caller (sub-routers still apply RequireRole where stricter
		// gating is needed).
		{
			// X-API-Key requests are authenticated as keys and restricted to
			// the fail-closed allowlist in middleware.AuthOrAPIKey; everything
			// else goes through the session auth unchanged.
			validate := s.validateSession
			if validate == nil {
				validate = s.authService.ValidateBearerSession
			}
			validateCookie := s.validateAPICookie
			if validateCookie == nil {
				validateCookie = s.authService.ValidateAPICookieSession
			}
			protected := []httpx.Middleware{middleware.AuthOrAPIKey(s.apiKeyService, s.apiKeyRateLimiter,
				middleware.AuthMiddleware(validate, validateCookie, s.cfg.EnableCookieAuth))}
			// Synchronizer CSRF for cookie-authenticated mutations (bearer-token
			// requests are exempt inside the middleware). Only wired when cookie auth
			// is enabled (ENABLE_COOKIE_AUTH; bearer tokens are the default), so a
			// bearer-only deploy never 403s on a missing CSRF token.
			if s.cfg.EnableCookieAuth {
				protected = append(protected, middleware.CSRF(s.csrfKey()))
			}
			if s.demoOn() {
				protected = append(protected, s.demoAPIGuard)
			}
			r := r.Group("", protected...)

			s.mountCoreProtectedRoutes(r)
		}
		mountCatchAll(r, catchAllAdminPrefix, notFound, catchAllMethods...)

		// Public routes (no auth required)
		s.mountPublicAPI(r.Group("/public"), catchAllPublicPrefix, notFound)
	}

	// PUBLIC_API_PREFIX: the same public API (and the pageview beacon) at an
	// extra path. The default mounts above stay, because the admin shows them.
	if p := s.cfg.PublicSite.APIPrefix; p != "" {
		g := s.routes.Group(p)
		s.mountPublicAPI(g, p, notFound)
		s.mountTrack(g)
	}

	// MCP endpoint for AI agents (API key Bearer auth, scoped per tool).
	s.mountMCP(s.routes)
	s.mountMCPOAuth(s.routes)

	// Public plugin routes (/p/<plugin>/...): fixed catch-all, rate limited.
	s.mountPluginPublicRoutes(s.routes)

	// Prefixes compiled-in modules mounted through module/route.
	s.mountModuleRoutes(s.routes)

	// Go admin UI, mounted at the configurable admin address (see adminaddr_seam.go).
	s.mountAdminRoutes(s.routes)

	// Go-rendered public site (root HTML routes). Registered last among the
	// routes; /api, /media, /health and /ready keep precedence.
	s.mountRenderRoutes(s.routes)
}

// currentMediaFormats is the set of modern image formats pages may offer: the owner's
// switches, and only formats this build can encode. Before the policy is wired
// (tests) everything is on.
func (s *Server) currentMediaFormats(ctx context.Context) media.Formats {
	if s.formatPolicy == nil {
		return media.Formats{WebP: true, AVIF: true}
	}
	return s.formatPolicy(ctx)
}

// addFormRetention makes the daily purge delete form submissions older than
// their form's retention (forms without one keep everything).
func (s *Server) addFormRetention(w *worker.RetentionPurgeWorker) {
	w.AddPurge("form submissions", s.formService.PurgeExpiredSubmissions)
}

// maxHeaderBytes bounds the request line and headers a client may send.
const maxHeaderBytes = 64 << 10

// newHTTPServer builds the http.Server Start runs.
func (s *Server) newHTTPServer() *http.Server {
	return &http.Server{
		Addr:           s.cfg.Server.Address(),
		Handler:        s.router,
		ReadTimeout:    s.cfg.Server.ReadTimeout,
		WriteTimeout:   s.cfg.Server.WriteTimeout,
		IdleTimeout:    s.cfg.Server.IdleTimeout,
		MaxHeaderBytes: maxHeaderBytes,
	}
}

// Start begins listening for HTTP requests.
func (s *Server) Start() error {
	if s.renderErr != nil {
		return s.renderErr
	}
	s.httpServer = s.newHTTPServer()
	// Compiled-in modules reach user provisioning through this; the CLI
	// commands never serve, so they never publish it.
	if s.provisioner != nil {
		authstate.SetProvisioner(s.provisioner)
	}
	if s.db != nil {
		s.setOIDCRuntime()
	}

	// Establish the server's lifecycle context. Plugin goroutines watch
	// its Done channel; Shutdown cancels it to signal clean exit.
	s.lifecycleCtx, s.lifecycleCancel = context.WithCancel(context.Background())

	if !modern.StaticBuild {
		s.logger.Warn("built without the nodynamic tag: the binary may be dynamically linked; rebuild with -tags nodynamic")
	}

	// Start background scheduler if it was wired up (the in-process worker).
	// Constructs were happening in setupDependencies but the loops never
	// fired — pre-existing oversight surfaced when the lead-score and
	// magic-token-cleanup workers were added.
	if s.scheduler != nil {
		s.scheduler.Start(s.lifecycleCtx)
	}
	// The CDN edge list refreshes from its own goroutine, not a worker job,
	// so a replica with the worker off still tracks the published ranges.
	if s.cfg.Admin.TrustedCDN == "cloudflare" && s.db != nil && !agentRangesOff() {
		refresher := agents.NewCDNRefresher(nil, agents.NewRangeRepository(s.db))
		go agents.RunCDNRefresh(s.lifecycleCtx, 24*time.Hour, refresher.Refresh, middleware.SetTrustedCDN)
	}
	// The country database is replaced by an atomic rename on refresh; poll for
	// the change. The admin status read also rechecks, so it is never stale.
	if s.geoHolder != nil {
		go s.runGeoReload(s.lifecycleCtx, time.Minute)
	}
	// Settings > Embeds: apply the stored provider list now, and again every
	// minute so a save made by another process reaches this one.
	if s.db != nil && s.siteConfig != nil {
		applyEmbedProviders(s.lifecycleCtx, s.siteConfig.Get, s.logger)
		go runEmbedProvidersReload(s.lifecycleCtx, time.Minute, s.siteConfig.Get, s.logger)
	}
	// Boot counts as activity, so nothing is released in the first seconds.
	s.lastReq.Store(time.Now().UnixNano())
	s.startMemReleaser(s.lifecycleCtx)
	// Upgrade seed: before the listener accepts, since the render-time header
	// fallback no longer exists. Bounded; a failure retries on the next start.
	seedCtx, seedCancel := context.WithTimeout(s.lifecycleCtx, 20*time.Second)
	if err := s.seedUpgradeHeader(seedCtx); err != nil {
		s.logger.Warn("upgrade header menu seed failed", slog.String("error", err.Error()))
	}
	seedCancel()
	s.refreshStaticHosting(s.lifecycleCtx) // before the first request, so it already sees the mode
	s.loadPageCache(s.lifecycleCtx)
	warmPublicCaches(s.lifecycleCtx, s.logger, 5*time.Second, s.publicWarmSteps()...)
	if s.mediaRebuilder != nil {
		s.mediaRebuilder.Resume(s.lifecycleCtx)
	}
	s.warnIfAdminAddressServed(s.lifecycleCtx)
	if s.emailService != nil {
		go s.runEmailConvergence(s.lifecycleCtx, emailConvergeEvery)
	}

	s.analyticsService.Start()
	if s.packages != nil {
		go s.packages.Run(s.lifecycleCtx, s.packageReconcileEvery())
	}
	if s.db != nil {
		go s.runContentEpochPoller(s.lifecycleCtx)
		go s.runEntityEventConsumer(s.lifecycleCtx)
	}

	// Crawler hits that predate page attribution are linked once at start, on
	// every install (independent of the worker), in the background.
	if s.db != nil && s.agentWriter != nil && workerJobEnabled(attributionBackfillJob) {
		go func() { _ = s.runAttributionBackfillJob(s.lifecycleCtx) }()
	}

	// Optional access-log tailer (Caddy, nginx or Apache): dark unless AGENT_LOG_INGEST is on and
	// AGENT_LOG_PATH (or AGENT_LOG_CADDY_PATH) is set. Read-only; the file need not exist yet.
	if ai := s.cfg.AgentAnalytics; ai.TailerActive() && s.agentWriter != nil {
		path, format := ai.TailPath()
		s.agentLogTailer = agents.StartTailer(s.lifecycleCtx, path, agents.LogFormat(format), s.agentWriter, s.logger)
	}

	// Plugin hook actions run under the same lifecycle context.
	s.hooks.SetLifecycleContext(s.lifecycleCtx)
	if s.indexNow != nil {
		go s.indexNow.Run(s.lifecycleCtx)
	}
	if s.purge != nil {
		go s.purge.Run(s.lifecycleCtx)
	}

	// The supervisor's loopback probe, only when it asked for one.
	s.startSmokeFromEnv(os.Getenv("HATAMOTO_SMOKE_ADDR"), os.Getenv("HATAMOTO_SMOKE_TOKEN"))

	// Channel to listen for errors
	errChan := make(chan error, 1)

	// Start server in goroutine
	go func() {
		s.logger.Info("starting server", slog.String("addr", s.cfg.Server.Address()))
		if err := s.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errChan <- err
		}
	}()

	// Public-address compression check: background, after the listener starts.
	s.startCompressionCheck(s.lifecycleCtx)

	// Wait for interrupt signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errChan:
		return fmt.Errorf("server error: %w", err)
	case sig := <-quit:
		s.logger.Info("received shutdown signal", slog.String("signal", sig.String()))
	}

	return s.Shutdown()
}

// Shutdown gracefully stops the server.
func (s *Server) Shutdown() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	s.logger.Info("shutting down server")

	// Signal scheduler goroutines to exit.
	if s.lifecycleCancel != nil {
		s.lifecycleCancel()
	}
	// No new export may start once the database is going away.
	s.staticTrigger.Close()
	// The IndexNow runner flushes what is queued once the context ends.
	if s.indexNow != nil {
		s.indexNow.Wait(ctx)
	}
	if s.purge != nil {
		s.purge.Wait(ctx)
	}
	if s.uploadCache != nil {
		s.uploadCache.closeAll()
	}
	// A running preload watches the lifecycle context; wait for it to exit.
	s.stopPreload()
	if s.stopRollbackWatch != nil {
		s.stopRollbackWatch()
	}

	// Stop background scheduler before HTTP server so in-flight jobs finish cleanly.
	// Scheduler.Stop() closes its stopCh and waits on its WaitGroup.
	if s.scheduler != nil {
		s.logger.Info("stopping scheduler")
		s.scheduler.Stop()
		s.logger.Info("scheduler stopped")
	}

	s.stopSmoke(ctx)
	if s.stopProbes != nil {
		s.stopProbes()
	}
	if s.stopStatsFlush != nil {
		s.stopStatsFlush()
	}

	// An Update now run watches the lifecycle context; it must be over before
	// the caller closes the pool its status write needs.
	if s.updatesSvc != nil {
		s.updatesSvc.Wait(ctx)
	}
	if s.backups != nil {
		s.backups.Wait(ctx)
	}
	if s.mediaRebuilder != nil {
		s.mediaRebuilder.Wait(ctx)
	}

	// Shutdown HTTP server
	// A drain timeout must not skip the flushes below: the caller closes the
	// DB pool once Shutdown returns, so the error is returned at the end.
	var shutdownErr error
	if err := s.httpServer.Shutdown(ctx); err != nil {
		s.logger.Warn("http server drain incomplete", slog.String("error", err.Error()))
		shutdownErr = fmt.Errorf("server shutdown error: %w", err)
	}

	// Same for in-flight plugin hook actions, then free the modules.
	s.hooks.Wait()
	if s.plugins != nil {
		s.plugins.Close(context.Background())
	}

	// Stop the WordPress import jobs: an interrupted run stays resumable.
	if s.importManager != nil {
		s.importManager.Close()
	}

	// Stop redirect logger
	if s.redirectService != nil {
		s.redirectService.Close()
	}

	// The tailer feeds the writer, so it must stop first (lifecycleCtx is
	// already cancelled above).
	if s.agentLogTailer != nil {
		s.agentLogTailer.Wait()
	}

	// Stop the agent hit writer after httpServer.Shutdown so late handler
	// enqueues find a live (or closed, never panicking) writer; flushes what is buffered.
	if s.agentWriter != nil {
		s.agentWriter.Close()
	}
	// Flush buffered pageviews and AI referrals.
	if s.analyticsService != nil {
		flushCtx, cancelFlush := context.WithTimeout(context.Background(), 5*time.Second)
		s.analyticsService.Close(flushCtx)
		cancelFlush()
	}
	// After the writer: its final flush may still feed the tracker.
	if s.agentFirstCrawl != nil {
		s.agentFirstCrawl.Close()
	}

	// Shutdown infrastructure (cache, tracing)
	if s.infra != nil {
		if err := s.infra.Shutdown(); err != nil {
			s.logger.Warn("infrastructure shutdown error", slog.String("error", err.Error()))
		}
	}

	if shutdownErr != nil {
		return shutdownErr
	}
	s.logger.Info("server stopped")
	return nil
}

// requestIDMiddleware adds a unique request ID to each request.
func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		if requestID == "" {
			requestID = generateRequestID()
			r.Header.Set("X-Request-ID", requestID) // the admin audit row carries the same id
		}
		w.Header().Set("X-Request-ID", requestID)
		next.ServeHTTP(w, r)
	})
}

func generateRequestID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// Fallback should never happen; crypto/rand reads from OS entropy.
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// unmatchedHandler answers a request no route took, behind a catch-all.
// The catch-alls match every path, so ServeMux's own 405 never runs for them:
// when the request's path has a core route under another method, answer 405
// with Allow (as chi did); otherwise 404.
func (s *Server) unmatchedHandler() http.Handler {
	methods := append([]string{http.MethodGet, http.MethodHead}, catchAllMethods[1:]...)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var allow []string
		for _, m := range methods {
			if m == r.Method {
				continue
			}
			probe := r.Clone(r.Context())
			probe.Method = m
			if _, pattern := s.mux.Handler(probe); pattern != "" && !s.isCatchAll(pattern) {
				allow = append(allow, m)
			}
		}
		if len(allow) == 0 {
			notFoundHandler(w, r)
			return
		}
		w.Header().Set("Allow", strings.Join(allow, ", "))
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	})
}

// isCatchAll reports whether pattern is one of the fixed catch-alls (404
// handlers and the render pages), which match paths that no core route owns.
func (s *Server) isCatchAll(pattern string) bool {
	_, path, _ := strings.Cut(pattern, " ")
	if p := s.cfg.PublicSite.APIPrefix; p != "" {
		switch path {
		case p, p + "/", p + "/{file}", p + "/{rest...}":
			return true
		}
	}
	switch path {
	case "/", "/{file}", "/{rest...}", catchAllAdminPrefix, catchAllPublicPrefix,
		catchAllPublicPrefix + "/{file}", catchAllAdminPrefix + "/{rest...}", catchAllPublicPrefix + "/{rest...}":
		return true
	}
	return false
}

// mountPublicAPI mounts the public API on r (the group at its prefix): the
// routes outside the tenant middleware, the public CMS routes, the sitemap
// children and the JSON 404 catch-all. prefix is the group's path.
func (s *Server) mountPublicAPI(r *httpx.Group, prefix string, notFound http.Handler) {
	// Routes that bypass publicTenantMiddleware:
	// agent-hit ingest. (The platform's share-token report
	// viewer mount was deleted along with the rest of the
	// AI-Visibility surface in Phase 6.)
	s.mountCorePublicMetaRoutes(r)

	// Public CMS routes - resolve tenant from host or header.
	s.mountCorePublicCMSRoutes(r.Group("", s.publicTenantMiddleware))

	// ServeMux wildcards span whole segments, so "sitemap-{sub}.xml" is
	// matched as "{file}": sitemap children go to the sitemap handler,
	// any other single segment is a 404.
	// Own limiter: the root mount has its own bucket for the same files.
	subLimiter := middleware.NewRateLimiter(2, 30).ByIPv6Prefix()
	subSitemap := subLimiter.Middleware(s.publicTenantMiddleware(http.HandlerFunc(s.handlePublicSubSitemap)))
	r.HandleFunc("GET /{file}", func(w http.ResponseWriter, req *http.Request) {
		if _, ok := sitemapChild(req.PathValue("file")); ok {
			subSitemap.ServeHTTP(w, req)
			return
		}
		notFound.ServeHTTP(w, req)
	})
	mountCatchAll(r, prefix, notFound, catchAllMethods...)
}

// setupTraffic wires the traffic rollup: its repository, the engagement
// setting (read once here, never on the request path), the optional country
// database and the nightly prune. A missing or unreadable GeoIP file only
// turns countries off.
func (s *Server) setupTraffic() {
	s.analyticsService.SetTrafficRepo(analytics.NewPostgresTrafficRepository(s.db))

	on, err := analytics.NewSettingsStore(s.db).EngagementEnabled(context.Background())
	if err != nil {
		s.logger.Warn("analytics: engagement setting not loaded, keeping the default")
	} else {
		s.analyticsService.SetEngagement(on)
	}

	if s.cfg.GeoIPDB != "" {
		// The holder is installed even when the first load fails, so a file
		// that appears later is picked up without a restart.
		h := analytics.NewGeoHolder(s.cfg.GeoIPDB, s.logger)
		h.SetMmap(s.cfg.GeoIPMmap)
		h.Reload()
		s.analyticsHandlers.SetGeo(h)
		s.geoHolder = h
	}

	if s.scheduler != nil && workerJobEnabled(trafficPruneJob) {
		repo := analytics.NewPostgresRepository(s.db)
		err := s.scheduler.ScheduleJitter(trafficPruneJob, 24*time.Hour, 30*time.Minute, 10*time.Minute, func(ctx context.Context) error {
			return repo.PruneTraffic(ctx, time.Now())
		})
		if err != nil {
			s.logger.Error("analytics: traffic prune job not scheduled", "error", err)
		}
	}
}

// voidStandingForSchemas ends the standing approvals whose named schemas
// changed or were deleted. Best effort: the publish gate compares the schema
// hashes again and refuses on any difference.
func (s *Server) voidStandingForSchemas(ctx context.Context) {
	if s.db == nil {
		return
	}
	store := &standing.Store{DB: s.db}
	_, err := store.VoidChangedSchemas(ctx, func(ctx context.Context, slug string) (jsontext.Value, bool, error) {
		sc, err := s.entityService.GetSchemaBySlug(ctx, slug)
		if errors.Is(err, entity.ErrSchemaNotFound) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		return sc.Schema, true, nil
	})
	if err != nil {
		s.logger.Error("failed to void standing approvals after a schema change", slog.String("error", err.Error()))
	}
}

// attachFormFileStore gives the form service its private upload folder under the data
// directory, outside the public media tree; files are served only through the admin.
// maxTotalBytes caps the total size of the stored files (0 means the default).
func attachFormFileStore(svc *form.Service, logger *slog.Logger, maxTotalBytes int64) {
	store, err := form.NewFileStore(filepath.Join(config.ResolveDataDir(), "private", "form-uploads"))
	if err != nil {
		logger.Error("form upload store unavailable, file fields will refuse uploads", "error", err)
		return
	}
	store.SetMaxTotalBytes(maxTotalBytes)
	svc.SetFileStore(store)
}

// recordProvisionerAudit writes the provisioner's rows through the pool
// Recorder: best-effort, logged on error. A registered sink's refusal cannot
// undo a change that already succeeded.
func (s *Server) recordProvisionerAudit(ctx context.Context, ev auditstate.Event) {
	if s.db == nil {
		return
	}
	if err := (auditlog.Recorder{Pool: s.db.Pool()}).Record(ctx, nil, ev); err != nil {
		s.logger.Error("admin audit write failed", "action", ev.Action, "error", err)
	}
}
