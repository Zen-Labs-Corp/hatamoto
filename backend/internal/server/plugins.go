package server

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/clientkey"
	"hatamoto.dev/core/internal/comment"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/formlink"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/pluginkey"
	"hatamoto.dev/core/internal/pmlink"
)

// pluginClientKeys derives the client.key keys from the server secret; no
// config or an empty secret means no plugin gets a key.
func pluginClientKeys(c *config.Config) *clientkey.Deriver {
	if c == nil {
		return nil
	}
	return clientkey.New(c.Secret)
}

// setupPlugins builds the WASM plugin runtime. The plugins themselves come from
// installed packages (setupPackages loads them, at boot and whenever the
// database changes). Every plugin is isolated: one that fails to load is
// reported by GET /api/v1/plugins and the rest (and the server) carry on.
func (s *Server) setupPlugins() {
	s.pluginSettings = pluginhost.NewSettingsStore(s.db.Pool(), pluginhost.SettingsKey(s.cfg.Secret), s.logger)
	s.pluginSettingsStore = s.pluginSettings

	rt, err := pluginhost.NewRuntime(s.logger, s.hooks, s.cfg.Plugins.CacheDir)
	if err != nil {
		s.logger.Error("plugins: runtime unavailable; no plugins loaded", slog.Any("error", err))
		return
	}
	s.plugins = rt

	ctx := context.Background()
	grants := pluginhost.NewGrantStore(s.db.Pool())
	if err := grants.Load(ctx); err != nil {
		// Without the stored grants every capability would read as denied:
		// plugins still load, and nothing is granted by mistake.
		s.logger.Error("plugins: grants not loaded; all capabilities denied", slog.Any("error", err))
	}
	quotas := pluginhost.NewMailQuotaStore(s.db.Pool())
	if err := quotas.Load(ctx); err != nil {
		// Plugins fall back to the default quota rather than none.
		s.logger.Error("plugins: mail quotas not loaded; default quota applies", slog.Any("error", err))
	}
	s.mailQuotas = quotas
	pdb := pluginhost.NewPluginDB(s.db.Pool(), s.logger)
	// Plugin roles connect to the direct database config, past any pooler,
	// over TCP (never the core role's unix socket).
	pdb.SetBaseConfig(s.db.Direct().PluginConnConfig)
	pdb.AllowPublicObjects = s.cfg.Plugins.AllowPublicDBObjects
	pdb.KeepCredentials = !s.cfg.Plugins.RotateCredentials
	s.pluginDB = pdb
	pdb.WarnPublicObjects(ctx)
	var keys *pluginkey.Deriver
	if s.cfg != nil {
		keys = pluginkey.New(s.cfg.Secret) // nil without a secret: no keys
	}
	var authors *commenterIndex
	if keys != nil {
		authors = newCommenterIndex(func(ctx context.Context, since time.Time) ([]comment.CommenterStamp, error) {
			if s.comments == nil { // read at call time: plugins are set up before comments
				return nil, nil
			}
			return s.comments.CommentersSince(ctx, since)
		}, keys.Commenter)
	}
	cfg := pluginhost.Config{
		Grants:     grants,
		MailQuotas: quotas,
		ClientKeys: pluginClientKeys(s.cfg),

		CommenterSession: s.pluginCommenterSession,
		Services: pluginhost.Services{
			Entities:    s.entityService,
			Events:      s.pluginEvents,
			Paths:       pluginEntityPaths{s},
			Terms:       s.taxonomyService,
			Menus:       s.menuService,
			Media:       s.mediaService,
			MediaAccess: s.pluginMediaAccess(),
			Redirects:   s.redirectService,
			Forms:       s.formService,
			Comments:    pluginCommentReader{s: s, keys: keys, authors: authors},
			Settings:    s.pluginSettings,
			DB:          pdb,
			Fetcher:     s.pluginFetcher(),
			Packages:    packages.Inspector{}, // verdict for packages.inspect; zero Limits = packages.DefaultLimits

			FetchPerMinute: s.cfg.Plugins.FetchPerMinute,

			// Read at call time: the comment service is built after the plugins.
			CommentModerator: pluginCommentModerator{s},
			Audit:            s.pluginModerationAudit,
		},
	}
	if s.entityService != nil { // a nil *Service in the interface would not read as unavailable
		cfg.Services.EntityWrites = s.entityService
	}
	if keys != nil {
		cfg.CommenterKey = keys.Commenter
		cfg.VisitorSubject = keys.AccessSubject
		cfg.Services.CommentIdentity = pluginCommentIdentity{s: s, derive: keys.Commenter}
	}
	if s.cfg.Secret != "" { // data.seal/data.open answer unavailable without a secret
		cfg.Services.Sealer = pluginhost.NewSealer(s.cfg.Secret)
		cfg.Services.FileLinks = formlink.New(s.cfg.Secret) // forms.file_link
		cfg.Services.MediaLinks = pmlink.New(s.cfg.Secret)  // media.sign
	}
	cfg.Services.FileLinkAudit = s.pluginFileLinkAudit
	cfg.Services.MediaLinkAudit = s.pluginMediaLinkAudit
	if s.db != nil {
		cfg.Services.Groups = entity.NewGroupStore(s.db.Pool())
		cfg.Services.MediaBundles = media.NewBundleStore(s.db) // media.bundle
	}
	if s.emailService != nil {
		cfg.Services.Mail = s.emailService
	}
	if s.scheduler != nil {
		cfg.Scheduler = s.scheduler
	}
	s.setupPluginRuns(&cfg.Services)
	rt.Configure(cfg)
	s.recoverPluginRuns(ctx, rt)
}

// pluginFileLinkAudit records a plugin's form.file_link mint. Actor = the
// plugin, target = the submission id (so the drawer counts by the target index).
func (s *Server) pluginFileLinkAudit(ctx context.Context, plugin string, sub uuid.UUID, detail map[string]any) {
	s.adminAudit(ctx, admin.AuditEvent{Actor: "plugin:" + plugin, ActorKind: audit.KindPlugin,
		Action: formlink.ActionLink, Target: sub.String(), Detail: detail})
}

// pluginMediaLinkAudit records a plugin's media.sign or media.bundle mint.
func (s *Server) pluginMediaLinkAudit(ctx context.Context, plugin, action, target string, detail map[string]any) {
	s.adminAudit(ctx, admin.AuditEvent{Actor: "plugin:" + plugin, ActorKind: audit.KindPlugin,
		Action: action, Target: target, Detail: detail})
}

// pluginEntityPaths answers the entities.* host functions with the public
// site's own routing: the URL registry places an entity, the public resolver
// finds the entity at a path.
type pluginEntityPaths struct{ s *Server }

func (p pluginEntityPaths) Path(ctx context.Context, ent *entity.Entity) string {
	return locateEntity(ctx, p.s.urlSnapshot(ctx), entity.NewPostgresPublicRepository(p.s.db), ent).Path
}

func (p pluginEntityPaths) Resolve(ctx context.Context, path string, localePrefix bool) (*entity.Entity, error) {
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	snap, err := p.s.entityService.URLRegistry().Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return resolvePluginPath(ctx, entity.NewPostgresPublicRepository(p.s.db), snap, path, localePrefix)
}

// resolvePluginPath finds the published entity served at path. On a
// multi-locale site a locale-prefixed path is read in that locale, as the
// public site does; a hidden locale is not served. An unprefixed path is read
// as before (the site language). Without localePrefix (plugins built for an
// older SDK) every path is read that way.
func resolvePluginPath(ctx context.Context, repo resolveRepo, snap *entity.URLSnapshot, path string, localePrefix bool) (*entity.Entity, error) {
	if localePrefix {
		if scoped, locale, rest, prefixed := localeScope(ctx, snap, path); prefixed {
			if snap.Locales().IsHidden(locale) {
				return nil, entity.ErrEntityNotFound
			}
			ctx, path = scoped, rest
		}
	}
	res, err := resolveEntity(ctx, repo, snap, path)
	if err != nil {
		return nil, err
	}
	if res == nil || res.Kind != resolveKindEntity || res.Entity == nil {
		return nil, entity.ErrEntityNotFound
	}
	return res.Entity, nil
}

// BaseURL is the operator's or owner's configured origin, never one derived
// from a request (there is none here).
func (p pluginEntityPaths) BaseURL(ctx context.Context) string {
	if p.s.cfg != nil {
		if b := strings.TrimRight(strings.TrimSpace(p.s.cfg.PublicSite.BaseURL), "/"); b != "" {
			return b
		}
	}
	if p.s.siteConfig != nil {
		if cfg, err := p.s.siteConfig.Get(ctx); err == nil {
			return strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/")
		}
	}
	return ""
}

// URL prefixes of the groups that carry a fixed catch-all.
const (
	catchAllAdminPrefix  = "/api/v1"
	catchAllPublicPrefix = "/api/v1/public"
)

// catchAllMethods are the methods the fixed catch-alls are registered for.
// HEAD is served by GET patterns; there is no CORS, so OPTIONS is not answered.
var catchAllMethods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

// mountCatchAll registers one fixed catch-all per method at g's prefix (and at
// the bare prefix, so it is served without a redirect). Core patterns are more
// specific and win; the rest goes to h.
func mountCatchAll(g *httpx.Group, prefix string, h http.Handler, methods ...string) {
	for _, m := range methods {
		g.Handle(m+" /{rest...}", h)
		if prefix != "" {
			g.Handle(m+" /", h) // the bare prefix and "prefix/"
		}
	}
}

func notFoundHandler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
}

// pluginFetcher is the outbound HTTP client behind a plugin's http.fetch. A
// public demo has none (nil): the host function answers "unavailable".
func (s *Server) pluginFetcher() *pluginhost.Fetcher {
	if s.demoOn() {
		return nil
	}
	return pluginhost.NewFetcher()
}

// pluginMediaAccess is the media access index for the plugin host, or nil
// (not a typed nil) when there is none.
func (s *Server) pluginMediaAccess() interface {
	Get(ctx context.Context, id uuid.UUID) (entity.Access, error)
} {
	if s.mediaAccess == nil {
		return nil
	}
	return s.mediaAccess
}
