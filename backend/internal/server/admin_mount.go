package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/admin/starter"
	"hatamoto.dev/core/internal/adminpagestate"
	"hatamoto.dev/core/internal/adminpath"
	"hatamoto.dev/core/internal/auditlog"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authbridge"
	"hatamoto.dev/core/internal/authstate"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/frameticket"
	"hatamoto.dev/core/internal/history"
	"hatamoto.dev/core/internal/historyrestore"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/importundo"
	"hatamoto.dev/core/internal/localeconv"
	"hatamoto.dev/core/internal/mailsettings"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/oidcsignin"
	"hatamoto.dev/core/internal/overview"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/person"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/secretbox"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/siteaccess"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/user"
)

// mountAdminRoutes builds the admin's deps once, builds the first admin from
// them and mounts it. It is the only server -> admin edge; admin never imports
// server. A failure (template parse, setup code) is recorded like a theme
// failure: Start refuses to boot instead of serving broken admin pages. The
// address can change while the server runs (see adminaddr_seam.go): later
// admins are built from the same deps, never by running this again.
func (s *Server) mountAdminRoutes(r *httpx.Group) {
	d, err := s.buildAdminDeps()
	if err != nil {
		s.renderErr = err // Start refuses to boot with the reason
		return
	}
	s.adminMu.Lock()
	s.adminDeps = d
	s.adminMu.Unlock()
	// The first admin is mounted through the route recorder so the route table
	// lists it; its patterns land on the admin's own mux.
	mux := http.NewServeMux()
	s.sink.admin = mux
	b, err := s.buildAdminBundle(d, s.adminPathValue(), mux, r.Group(""))
	s.sink.admin = nil
	if err != nil {
		s.renderErr = err
		return
	}
	s.adminBundle.Store(b)
	s.admin = &adminHolder{s: s}
	if s.addrStore != nil {
		s.refreshAddressState(context.Background())
	}
}

// wireProviders hands the admin the provider sign-in bridge. With no provider
// registered nothing is set, so the login page and routes stay as they were.
func (s *Server) wireProviders(d *admin.Deps) {
	if s.provisioner == nil || len(authstate.Providers()) == 0 {
		return
	}
	d.ProviderSignIn = authbridge.NewSignIn(s.provisioner, user.NewIdentityStore(s.db))
	d.ProviderKey = secretbox.DeriveKey(s.cfg.Secret, "sign-in-provider-state")
}

// buildAdminDeps is everything that must exist once per process: the services
// (page cache, import manager, updates, rate limiter) and the shared sudo
// store. It never runs twice, because some of these start goroutines or log a
// setup code.
func (s *Server) buildAdminDeps() (admin.Deps, error) {
	d := admin.Deps{
		Logger:           s.logger,
		SiteNameFallback: s.cfg.Hatamoto.SiteName,
		FlashKey:         s.adminFlashKey(),
		Dev:              s.cfg.Admin.Dev,
		AppVersion:       s.cfg.Admin.Version,
		PublicAPIPrefix:  s.cfg.PublicSite.APIPrefix,
		Demo:             s.cfg.Demo,
		PreviewHost:      s.cfg.Admin.PreviewHost,
		// The registry is frozen by app.Main before the server starts; every
		// Admin (including a rebuild after an address change) derives its own
		// Settings area from these copies.
		ModulePages:   adminpagestate.Pages(),
		ModuleBanners: adminpagestate.Banners(),
	}
	// Interfaces are only set from non-nil services (a typed nil would pass a
	// nil check later); the route-table build has none and never serves.
	if s.sessionStore != nil {
		d.Sessions = s.sessionStore
	}
	if s.mcpOAuth != nil {
		d.Grants = s.mcpOAuth
		d.MCPConsent = s.mcpOAuth
		d.MCPGrants = s.mcpOAuth
	}
	if s.userRepo != nil {
		d.Users = s.userRepo
	}
	if s.siteConfig != nil {
		d.Site = s.siteConfig
	}
	if s.authService != nil {
		d.Auth = s.authService
	}
	if s.hostingSvc != nil {
		d.Hosting = s.hostingSvc
	}
	s.wireTwoFactor(&d)
	s.wireProviders(&d)
	if s.userTokens != nil {
		d.Tokens = s.userTokens
	}
	if s.userRepo != nil {
		d.Finder = s.userRepo
	}
	if s.emailService != nil {
		d.Mailer = s.emailService
	}
	d.BaseURL = s.configuredBaseURL
	d.PinnedBaseURL = s.pinnedBaseURL
	d.CookieSecure = s.cfg.AdminCookieSecure
	d.Invalidate = s.invalidateSiteSettings
	d.RobotsPreview = s.robotsPreview
	d.ValidateLocales = func(ctx context.Context, def string, entries []siteconfig.LocaleEntry, prefixAll bool, xdef string) ([]siteconfig.LocaleEntry, string, error) {
		return validateLocaleSettings(ctx, localeSettingsRequest{Default: def, Entries: entries, PrefixAll: prefixAll, XDefault: xdef}, s.checkLocaleSegments)
	}
	d.ValidateVisitorEntry = func(ctx context.Context, entries []siteconfig.LocaleEntry, def string, prefixAll bool, v siteconfig.VisitorEntry) (siteconfig.VisitorEntry, error) {
		return validateVisitorEntry(localeSegments(entries), v, s.publicAPIPrefix())
	}
	d.BuilderTokens = func() bool { return s.renderEngine != nil && s.renderEngine.BuilderTokens() }
	d.BuilderParts = func() []string {
		if s.renderEngine == nil {
			return nil
		}
		return s.renderEngine.BuilderParts()
	}
	d.Audit = s.adminAudit
	d.HashEmail = auditlog.NewEmailHasher(s.cfg.Secret)
	if s.db != nil {
		d.AuditLog = adminAuditLog{pool: s.db.Pool()}
		store := history.NewStore(s.db).WithRetention(s.historyCap)
		d.History = store
		if s.changesets != nil {
			hrs := &historyrestore.Service{
				History: store, Engine: s.changesets, DB: s.db, Schemas: s.entityService, Media: s.mediaService,
				Theme: restoreTheme{s}, Entities: restoreEntities{s.db},
			}
			d.HistoryRestore = hrs
			d.ImportUndo = &importundo.Service{
				Pool: s.db.Pool(), Entities: s.entityService, Media: s.mediaService, Terms: s.taxonomyService,
				Menus: s.menuService, Redirects: s.redirectService, History: store, Restore: hrs,
				Themes: undoThemes{s},
			}
		}
		d.FrameTickets = frameticket.NewStore(s.db)
		d.LocaleConvert = localeconv.NewService(s.db.Pool(), s.logger)
		d.LocaleConvertCandidates = regionTreeCandidates(s.db.Pool())
	}
	// The as-of gate is built here, before the render routes mount, so the admin can link to it;
	// mountRenderRoutes reuses it. No render engine or no secret: no gate, no link.
	if s.asOf == nil && s.renderEngine != nil {
		s.asOf = s.newAsOfGate()
	}
	if s.asOf != nil {
		d.AsOfLink = s.asOfLink
	}
	// The branch gate is built here for the same reason: the strip's "View site" links to its entry route.
	if s.branchView == nil && s.renderEngine != nil {
		s.branchView = s.newBranchGate()
	}
	if s.branchView != nil {
		d.BranchViewLink = func(id uuid.UUID, next string) string {
			return branchEntryPath + "?" + branchParam + "=" + id.String() + "&next=" + url.QueryEscape(next)
		}
	}
	if b := s.newBranchAdmin(); b != nil {
		d.Branches = b
	}
	if s.previewSites != nil {
		d.PreviewSites = s.previewSites
	}
	if s.previewPinStore != nil {
		d.PreviewPins = s.previewPinStore
	}
	if s.siteConfig != nil && s.infra != nil && s.cfg != nil {
		s.pageCache = s.newPageCacheService()
		d.PageCache = s.pageCache
		d.SiteAccess = siteAccessAdmin{site: s.siteConfig, purge: s.purgeRendered}
		d.VersionRetention = versionRetentionAdmin{site: s.siteConfig}
		if s.trash != nil {
			d.Trash = s.trash
		}
		if s.mediaService != nil {
			d.MediaLimits = mediaLimitsAdmin{site: s.siteConfig, media: s.mediaService}
		}
		if s.reviewFlow != nil {
			d.Review = reviewAdmin{flow: s.reviewFlow, engine: s.changesets, site: s.siteConfig}
		}
		d.AuditRetention = auditRetentionAdmin{site: s.siteConfig}
	}
	if s.siteConfig != nil {
		d.PublicAPI = publicAPIAdmin{site: s.siteConfig}
		d.MCPSignIn = mcpSignInAdmin{site: s.siteConfig}
		d.MCPSignInNoAddress = publicOrigin(s.cfg) == ""
	}
	d.MCPIssuer = publicOrigin(s.cfg)
	if s.spamStore != nil {
		d.Spam = spamAdmin{store: s.spamStore, verifier: s.spamVerifier, key: s.spam.SecretKey}
	}
	if s.comments != nil && s.db != nil && s.entityService != nil {
		d.Comments = commentsAdmin{svc: s.comments, db: s.db, entities: s.entityService}
	}
	if s.db != nil {
		d.Overview = overview.NewStore(s.db)
	}
	if s.seoStore != nil && s.entityService != nil && s.db != nil {
		d.SEO = seoAdmin{db: s.db, store: s.seoStore, entities: s.entityService}
	}
	if s.consentStore != nil && s.consentCounter != nil {
		d.Privacy = privacyAdmin{store: s.consentStore, counter: s.consentCounter}
	}
	if s.tagsStore != nil {
		d.Tracking = s.tagsStore
		d.LegacyTrackingPlugins = s.legacyTrackingLeftBehind
		d.TrackingNeverLoads = s.tagsNeverLoad
	}
	if s.siteConfig != nil {
		d.SiteGraph = s.siteGraphPreview
	}
	d.AIFiles = s.aiFilesStatus
	d.CrawlerSheet = s.crawlerSheetPreview
	if s.backups != nil {
		d.Backups = s.backups
	}
	if s.offsiteAdm != nil {
		d.Offsite = s.offsiteAdm
	}
	if p, ok := s.mediaStorage.(admin.MediaStorageProbe); ok {
		d.MediaStorage = p
	}
	d.Jobs = jobsService{s: s}
	d.Memory = memoryService{s: s}
	if s.mailStore != nil && s.emailService != nil {
		d.EmailSettings = emailAdmin{
			store:   s.mailStore,
			key:     mailsettings.PasswordKey(s.cfg.Secret),
			apply:   s.applyEmail,
			current: s.currentEmailResolution,
		}
	}
	if s.db != nil {
		d.SignInSettings = signInAdmin{
			store: oidcsignin.NewStore(s.db.Pool()),
			key:   oidcsignin.SecretKey(s.cfg.Secret),
			prov:  oidcsignin.Default(),
		}
	}
	if s.emailLog != nil {
		d.EmailLog = s.emailLog
	}
	if s.fonts != nil {
		d.Fonts = s.fonts
		if s.fontsGoogle != nil {
			d.FontsGoogle = s.fontsGoogle
		}
	}
	d.Updates, d.UpdatesUnavailable = s.adminUpdatesDeps()
	d.Content = s.contentDeps()
	if s.entityService != nil && s.db != nil {
		profiles := person.NewProfiles(s.people(), s.entityService)
		if s.redirectService != nil {
			profiles.WithRedirects(s.personPath, s.redirectService)
		}
		d.People = profiles
		d.PersonPath = s.personPath
	}
	if s.userRepo != nil {
		d.Manager = s.userRepo
	}
	if s.userTokens != nil {
		d.Passwords = s.userTokens
	}
	if s.apiKeyService != nil {
		d.APIKeys = s.apiKeyService
	}
	ai := s.cfg.AgentAnalytics
	d.AgentLogIngest = ai.LogIngestActive() || ai.TailerActive()
	if s.webhooks != nil {
		d.Webhooks = adminWebhooks{Service: s.webhooks, deliverer: s.webhookDeliverer}
		d.WebhookDeliveryOn = s.webhookDeliveryOn
		d.WebhooksPluginLeft = s.webhooksPluginLeftBehind
	}
	if s.i18n != nil {
		d.I18n = s.i18n           // the renderer's own store: a save invalidates the cache public pages read
		d.AdminLanguages = s.i18n // inside the guard: a nil store must not become a typed nil
	}
	if pg, ok := s.userRepo.(*user.PostgresRepository); ok && pg != nil && s.siteConfig != nil {
		d.AdminLanguageSaver = adminLanguageSaver{users: pg, site: s.siteConfig}
	}
	if s.db != nil {
		d.Owners = auth.NewBootstrap(s.db)
		d.NeedsSetup = func(ctx context.Context) bool {
			n, err := s.userRepo.Count(ctx)
			return err == nil && n == 0
		}
		var err error
		if d.SetupCode, err = s.setupCode(); err != nil {
			return admin.Deps{}, err
		}
		if s.addrStore == nil {
			s.addrStore = adminpath.NewStore(s.db.Pool())
		}
	}
	if s.entityService != nil && s.menuService != nil && s.formService != nil && s.siteConfig != nil {
		d.Starter = &starter.Installer{
			Entities: s.entityService, Menus: s.menuService, Forms: s.formService, Site: s.siteConfig,
			Invalidate: s.invalidateRendered,
		}
	}
	if s.db != nil && s.packages != nil && s.entityService != nil && s.menuService != nil && s.siteConfig != nil && s.comments != nil {
		d.Kits = s.newKitsAdmin()
	}
	if s.mediaFormatsSvc != nil {
		d.MediaFormats = s.mediaFormatsSvc
	}
	if s.siteConfig != nil {
		d.CSP = s
	}
	d.Growth = s.adminGrowth()
	if s.db != nil && s.entityService != nil {
		s.importManager = s.newImportManager()
		d.Import = s.importManager
	}
	// One limiter for every unauthenticated auth screen (login, forgot, reset, accept, setup).
	d.RateLimit = s.authRateLimiter().Middleware
	// Sudo grants outlive an address change: the owner who just confirmed their
	// password is not asked again on the new address.
	d.Sudo = admin.NewSudoStore()
	if s.addrStore != nil {
		d.Address = &serverAddress{s: s}
	}
	return d, nil
}

// adminUpdatesDeps is the admin's updates service, or why there is none. The
// service is set only from a built agent (a typed nil would pass the admin's
// nil check).
func (s *Server) adminUpdatesDeps() (admin.UpdatesService, string) {
	if s.demoOn() {
		return nil, "Updates are switched off in the public demo."
	}
	if s.updater != nil && s.db != nil {
		svc := newAdminUpdates(s.updater, pgUpdatesLog{db: s.db.Pool()}, os.Getenv, s.logger,
			func() context.Context { return s.lifecycleCtx })
		s.updatesSvc = svc
		return svc, ""
	}
	return nil, s.updaterProblem
}

// refreshAdminUpdates hands the admin the updates service once the agent is
// known: the routes are mounted in New, before SetUpdater or NoUpdater run.
func (s *Server) refreshAdminUpdates() {
	if s.admin == nil {
		return
	}
	svc, problem := s.adminUpdatesDeps()
	s.admin.SetUpdates(svc, problem)
}

// adminHolder gives late-bound services to the admin that serves now and to
// the deps the next admin is built from, so an address change does not lose
// them.
type adminHolder struct{ s *Server }

// SetUpdates sets the updates service (or why there is none).
func (h *adminHolder) SetUpdates(svc admin.UpdatesService, problem string) {
	h.s.adminMu.Lock()
	defer h.s.adminMu.Unlock()
	h.s.adminDeps.Updates, h.s.adminDeps.UpdatesUnavailable = svc, problem
	if b := h.s.adminBundle.Load(); b != nil {
		b.a.SetUpdates(svc, problem)
	}
}

// SetStats sets the install stats service.
func (h *adminHolder) SetStats(svc admin.StatsService) {
	h.s.adminMu.Lock()
	defer h.s.adminMu.Unlock()
	h.s.adminDeps.Stats = svc
	if b := h.s.adminBundle.Load(); b != nil {
		b.a.SetStats(svc)
	}
}

// SetBackups sets the backup service.
func (h *adminHolder) SetBackups(svc admin.BackupsService) {
	h.s.adminMu.Lock()
	defer h.s.adminMu.Unlock()
	h.s.adminDeps.Backups = svc
	if b := h.s.adminBundle.Load(); b != nil {
		b.a.SetBackups(svc)
	}
}

// SetBackupRestore sets the backup restore service.
func (h *adminHolder) SetBackupRestore(svc admin.BackupRestoreService) {
	h.s.adminMu.Lock()
	defer h.s.adminMu.Unlock()
	h.s.adminDeps.BackupRestore = svc
	if b := h.s.adminBundle.Load(); b != nil {
		b.a.SetBackupRestore(svc)
	}
}

// SetOffsite sets the off-site backup service.
func (h *adminHolder) SetOffsite(svc admin.OffsiteService) {
	h.s.adminMu.Lock()
	defer h.s.adminMu.Unlock()
	h.s.adminDeps.Offsite = svc
	if b := h.s.adminBundle.Load(); b != nil {
		b.a.SetOffsite(svc)
	}
}

// SetBackupKey sets the backup encryption service.
func (h *adminHolder) SetBackupKey(svc admin.BackupKeyService) {
	h.s.adminMu.Lock()
	defer h.s.adminMu.Unlock()
	h.s.adminDeps.BackupKey = svc
	if b := h.s.adminBundle.Load(); b != nil {
		b.a.SetBackupKey(svc)
	}
}

// SetHosting sets the static hosting service.
func (h *adminHolder) SetHosting(svc admin.HostingService) {
	h.s.adminMu.Lock()
	defer h.s.adminMu.Unlock()
	h.s.adminDeps.Hosting = svc
	if b := h.s.adminBundle.Load(); b != nil {
		b.a.SetHosting(svc)
	}
}

// adminFlashKey derives the flash-cookie signing key from the server secret, so
// the two never share a MAC domain.
func (s *Server) adminFlashKey() []byte {
	m := hmac.New(sha256.New, []byte(s.cfg.Secret))
	m.Write([]byte("hatamoto/admin/flash"))
	return m.Sum(nil)
}

// setupCode returns the first-run wizard code while the install has no users,
// and logs it where the operator will look. HATAMOTO_SETUP_CODE pins it; an
// install with users has none (the wizard's first step then refuses). The
// strength rule for a pinned code applies only while setup is pending: it
// stops the boot with the reason. An install that already has users (for
// example an upgrade whose env file still holds an old short code) only gets
// a warning, since the code is no longer used.
func (s *Server) setupCode() (*admin.SetupCode, error) {
	ctx := context.Background()
	pinned := s.cfg.Admin.SetupCode
	n, err := s.userRepo.Count(ctx)
	if err != nil || n > 0 {
		if err == nil && pinned != "" {
			if cerr := s.cfg.Admin.CheckSetupCode(); cerr != nil {
				s.logger.Warn("setup code is ignored (the site already has users) and would not pass today's rule: " + cerr.Error() + "; remove HATAMOTO_SETUP_CODE")
			}
		}
		return nil, nil
	}
	if pinned != "" {
		if cerr := s.cfg.Admin.CheckSetupCode(); cerr != nil {
			return nil, cerr
		}
		s.logger.Warn("Setup: open " + s.setupURL() + " and enter the setup code from HATAMOTO_SETUP_CODE")
		return admin.SetupCodeFrom(pinned), nil
	}
	code, display := admin.NewSetupCode()
	s.logger.Warn("Setup: open "+s.setupURL()+" and enter code "+display, "setup_code", display)
	return code, nil
}

// setupURL is where the first-run wizard is: the configured site address
// (none: the path only) followed by the admin address and /setup.
func (s *Server) setupURL() string {
	base := ""
	if b := strings.TrimRight(strings.TrimSpace(s.cfg.PublicSite.BaseURL), "/"); b != "" {
		base = b
	} else if s.siteConfig != nil {
		if c, err := s.siteConfig.Get(context.Background()); err == nil {
			base = strings.TrimRight(strings.TrimSpace(c.PublicBaseURL), "/")
		}
	}
	return base + s.adminPathValue() + "/setup"
}

// regionTreeCandidates is the cheap check behind the "region pages found"
// notice on Settings > General: at least two published top-level pages with
// children, each carrying a top-level attribute whose value is its own slug
// (the region attribute Suggest looks for). An ordinary nested site, where
// /services and /about both have children, does not match. localeconv has no
// exported equivalent; its Suggest does the real analysis when the owner opens
// the conversion page. A top-level page whose attributes are not a JSON object
// (array, scalar) never matches; the CASE keeps jsonb_each_text from erroring on
// it, which a plain AND would not (evaluation order is not guaranteed).
func regionTreeCandidates(pool *pgxpool.Pool) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		var found bool
		err := pool.QueryRow(ctx, `
			SELECT count(*) >= 2 FROM hatamoto_entities p
			JOIN hatamoto_entity_schemas s ON s.id = p.schema_id
			WHERE s.slug = 'page' AND p.parent_id IS NULL AND p.variant_key IS NULL AND p.status = 'published'
			  AND EXISTS (SELECT 1 FROM hatamoto_entities c WHERE c.parent_id = p.id)
			  AND EXISTS (SELECT 1 FROM jsonb_each_text(
					CASE WHEN jsonb_typeof(p.attributes) = 'object' THEN p.attributes ELSE '{}'::jsonb END) a WHERE a.value = p.slug)`).Scan(&found)
		return found, err
	}
}

// robotsPreview is the /robots.txt body for the given robots settings, built
// the way handleRobots builds it, so the admin preview cannot drift from the
// real file.
func (s *Server) robotsPreview(r *http.Request, rs seo.Robots) string {
	return render.RobotsForAdminLines(s.publicBaseURL(r), nil, rs.ExtraLines, s.robotsDenyTokens(r.Context()), s.adminPathValue())
}

// versionRetentionAdmin is the admin's view of the version history limit. The
// history is not public, so a save does not touch the page cache.
type versionRetentionAdmin struct{ site *siteconfig.Store }

func (a versionRetentionAdmin) Keep(ctx context.Context) (int, error) {
	c, err := a.site.Get(ctx)
	if err != nil {
		return 0, err
	}
	return c.EntityVersionsKeep, nil
}

func (a versionRetentionAdmin) SetKeep(ctx context.Context, n int) error {
	return a.site.SetEntityVersionsKeep(ctx, n)
}

// mediaLimitsAdmin is the admin's view of the upload size limits: the owner's
// saved values from the site config, the defaults and the host maximums from
// the media service. The limits are not public, so a save does not touch the
// page cache.
type mediaLimitsAdmin struct {
	site  *siteconfig.Store
	media *media.Service
}

func (a mediaLimitsAdmin) MediaLimits(ctx context.Context) (admin.MediaLimits, error) {
	doc, av, err := a.site.MediaLimits(ctx)
	if err != nil {
		return admin.MediaLimits{}, err
	}
	ceil := a.media.Config()
	def := ceil.Effective(media.Overrides{})
	return admin.MediaLimits{
		DocMB: doc, AVMB: av,
		DocDefaultMB: def.MaxSizeMB, AVDefaultMB: def.AVMaxMB(),
		DocMaxMB: ceil.MaxSizeMB, AVMaxMB: ceil.MaxAVSizeMB,
	}, nil
}

func (a mediaLimitsAdmin) SetMediaLimits(ctx context.Context, doc, av *int) error {
	return a.site.SetMediaLimits(ctx, doc, av)
}

// auditRetentionAdmin is the admin's view of how long audit entries are kept.
type auditRetentionAdmin struct{ site *siteconfig.Store }

func (a auditRetentionAdmin) Days(ctx context.Context) (admin, agent int, err error) {
	c, err := a.site.Get(ctx)
	if err != nil {
		return 0, 0, err
	}
	return c.AuditRetentionDays, c.AgentAuditRetentionDays, nil
}

func (a auditRetentionAdmin) SetDays(ctx context.Context, admin, agent int) error {
	return a.site.SetAuditRetention(ctx, admin, agent)
}

// siteAccessAdmin is the admin's view of the site access gate. A save clears
// the page cache so no visitor is served a page cached under the old mode.
type siteAccessAdmin struct {
	site  *siteconfig.Store
	purge func(ctx context.Context)
}

func (a siteAccessAdmin) Get(ctx context.Context) (siteaccess.Settings, error) {
	c, err := a.site.Get(ctx)
	if err != nil {
		return siteaccess.Settings{}, err
	}
	return c.SiteAccess, nil
}

func (a siteAccessAdmin) Save(ctx context.Context, s siteaccess.Settings) error {
	if err := a.site.SetSiteAccess(ctx, s); err != nil {
		return err
	}
	if a.purge != nil {
		a.purge(ctx)
	}
	return nil
}

// restoreTheme answers the theme questions of a history restore from the package manager.
type restoreTheme struct{ s *Server }

func (t restoreTheme) Active(context.Context) (string, error) {
	if t.s.packages == nil {
		return "", nil
	}
	return t.s.packages.ActiveTheme(), nil
}

func (t restoreTheme) Validate(ctx context.Context, theme string, v jsontext.Value) ([]string, error) {
	if t.s.packages == nil {
		return nil, errors.New("packages are off")
	}
	fields, err := t.s.packages.ValidateThemeSettings(ctx, theme, v)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		out = append(out, f.Path+": "+f.Message)
	}
	return out, nil
}

// restoreEntities tells a history restore whether an entry is still there.
type restoreEntities struct{ db *database.DB }

func (e restoreEntities) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	err := e.db.Pool().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hatamoto_entities WHERE id = $1)`, id).Scan(&ok)
	return ok, err
}

// undoThemes answers the theme questions of an import undo from the package manager.
type undoThemes struct{ s *Server }

// Active names the active theme, or "" when packages are off.
func (t undoThemes) Active(context.Context) (string, error) {
	if t.s.packages == nil {
		return "", nil
	}
	return t.s.packages.ActiveTheme(), nil
}

// Activate switches the site to an installed theme without forcing past missing sections.
func (t undoThemes) Activate(ctx context.Context, name string) error {
	if t.s.packages == nil {
		return errors.New("packages are off")
	}
	return t.s.packages.Activate(ctx, name, false)
}

// Installed tells whether a theme is installed; with packages off no theme is, so theme rows are blocked.
func (t undoThemes) Installed(ctx context.Context, name string) bool {
	if t.s.packages == nil {
		return false
	}
	if name == "" || name == packages.DefaultTheme {
		return true
	}
	rows, err := t.s.packages.Rows(ctx)
	if err != nil {
		return false
	}
	for _, r := range rows {
		if r.Kind == packages.KindTheme && r.Name == name {
			return true
		}
	}
	return false
}
