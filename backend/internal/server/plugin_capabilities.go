package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/clientkey"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/middleware"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/pluginkey"
	"hatamoto.dev/core/internal/statichost"
	"hatamoto.dev/sdk"
)

// Mount points of plugin routes. The patterns are fixed: a plugin's own paths
// are only ever looked up below them, so they cannot shadow a core route.
const (
	pluginAdminMount  = "/p/{plugin}/{rest...}" // under /api/v1, behind auth and CSRF
	pluginPublicMount = "/p/{plugin}/{rest...}" // at the root, anonymous and rate limited
	// pluginSlugPath is one segment, so it is not a plugin mount: stored
	// redirects (e.g. imported /p/<slug> addresses) answer here.
	pluginSlugPath = "/p/{slug}"
)

// mountPluginAdminRoutes registers the fixed catch-all for plugin routes in
// the authenticated /api/v1 group.
func (s *Server) mountPluginAdminRoutes(r *httpx.Group) {
	for _, m := range catchAllMethods {
		r.HandleFunc(m+" "+pluginAdminMount, s.handlePluginAdminRoute)
	}
}

// pluginPublicLimiter is the per-address limiter of public plugin routes:
// HATAMOTO_PLUGIN_PUBLIC_RATE and _BURST, the defaults when unset (zero). A 304
// answer is free.
func pluginPublicLimiter(c config.PluginConfig) *middleware.RateLimiter {
	rps, burst := c.PublicRate, c.PublicBurst
	if rps <= 0 {
		rps = config.DefaultPluginPublicRate
	}
	if burst <= 0 {
		burst = config.DefaultPluginPublicBurst
	}
	return middleware.NewRateLimiter(rps, burst).SkipNotModified()
}

// mountPluginPublicRoutes registers the fixed catch-all for public plugin
// routes: anonymous, so limited per client address.
func (s *Server) mountPluginPublicRoutes(r *httpx.Group) {
	limiter := pluginPublicLimiter(s.cfg.Plugins)
	if c := s.cfg.Plugins; c.PublicRate > 0 && c.PublicBurst > 0 &&
		(c.PublicRate != config.DefaultPluginPublicRate || c.PublicBurst != config.DefaultPluginPublicBurst) {
		s.logger.Info("public plugin routes limited per client address", "rate", c.PublicRate, "burst", c.PublicBurst)
	}
	g := r.Group("", limiter.Middleware)
	for _, m := range catchAllMethods {
		g.HandleFunc(m+" "+pluginPublicMount, s.handlePluginPublicRoute)
	}
}

func (s *Server) handlePluginAdminRoute(w http.ResponseWriter, r *http.Request) {
	if s.plugins == nil {
		notFoundHandler(w, r)
		return
	}
	var user *sdk.HTTPUser
	if c, ok := middleware.GetClaims(r.Context()); ok {
		user = &sdk.HTTPUser{ID: c.UserID.String(), Role: c.Role}
	}
	s.plugins.AdminRoutes().Serve(w, r, r.PathValue("plugin"), r.PathValue("rest"), user)
}

// withVisitorIP puts the client address in the request context; only a plugin
// holding client.key gets keys derived from it. Synthetic renders (static
// export, page preload, smoke pass) have no visitor, so they carry no address.
func withVisitorIP(r *http.Request) context.Context {
	ctx := r.Context()
	if statichost.IsExport(ctx) || refreshRequested(ctx) || isSmokeRequest(ctx) {
		return ctx
	}
	return clientkey.WithIP(ctx, middleware.GetClientIP(r))
}

// publicPluginKnown reports whether name is an installed plugin package or has
// public routes.
func (s *Server) publicPluginKnown(name string) bool {
	if s.packages != nil && s.packages.PluginPackage(name) != nil {
		return true
	}
	return s.plugins != nil && slices.Contains(s.plugins.PublicRoutes().Plugins(), name)
}

func (s *Server) handlePluginPublicRoute(w http.ResponseWriter, r *http.Request) {
	// Not a plugin: a stored redirect may own the address, else the HTML 404.
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && s.renderHandlers != nil && !s.publicPluginKnown(r.PathValue("plugin")) {
		s.renderHandlers.handleRenderCatchAll(w, r)
		return
	}
	if s.plugins == nil {
		notFoundHandler(w, r)
		return
	}
	plugin, rest := r.PathValue("plugin"), r.PathValue("rest")
	// assets/ is the plugin package's public file slot (plugin.css, plugin.js,
	// images); the plugin's own routes cannot shadow it.
	if file, ok := strings.CutPrefix(rest, "assets/"); ok && s.packages != nil {
		if pkg := s.packages.PluginPackage(plugin); pkg != nil {
			packages.ServeFile(w, r, pkg, "assets/"+file, "public, max-age=300", "")
			return
		}
	}
	r = r.WithContext(withVisitorIP(r))
	// The commenter is looked up only if the route's plugin holds comments.read.
	r = r.WithContext(pluginkey.WithCommenterResolver(r.Context(), func(context.Context) (uuid.UUID, bool) { return s.commentDevice(r) }))
	s.plugins.PublicRoutes().Serve(w, r, plugin, rest, nil)
}

// handleGrantPlugin sets the capabilities the owner allows a plugin:
// POST /api/v1/plugins/{name}/grant {"permissions": ["kv", ...]}. The list
// replaces the earlier grant; it must be a subset of what the plugin's
// manifest requests.
func (s *Server) handleGrantPlugin(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var body struct {
		Permissions []string `json:"permissions"`
	}
	if err := parseJSON(r, &body); err != nil || body.Permissions == nil {
		writeError(w, http.StatusBadRequest, `body must be {"permissions": [...]}`)
		return
	}
	if s.plugins == nil {
		writeError(w, http.StatusNotFound, "plugin not found")
		return
	}
	before := s.plugins.Grants().Granted(name)
	_, err := s.plugins.Grant(r.Context(), name, body.Permissions)
	if err == nil && s.packages != nil {
		s.packages.Audit(packages.WithActor(r.Context(), packages.Actor{Email: "api"}), "package.grants", "plugin:"+name, map[string]any{"from": before, "to": body.Permissions})
	}
	if err == nil {
		// As the admin form does: pages cached under the old grants (a script
		// link a revoke must remove) are dropped.
		if s.packages != nil {
			s.packages.Reconcile(r.Context())
		}
		s.invalidateRendered(r.Context())
	}
	if err != nil {
		switch {
		case errors.Is(err, pluginhost.ErrCommunityScripts):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, pluginhost.ErrNotRequested), errors.Is(err, pluginhost.ErrUnknownPermission):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, pluginhost.ErrPluginNotFound):
			writeError(w, http.StatusNotFound, "plugin not found")
		default:
			s.logger.Error("grant plugin permissions", "plugin", name, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to save grants")
		}
		return
	}
	for _, v := range s.pluginViews() {
		if v.Name == name {
			writeJSON(w, http.StatusOK, v)
			return
		}
	}
	writeError(w, http.StatusNotFound, "plugin not found")
}

// fireFormSubmitted announces a stored submission to plugins granted
// forms.read. Visitor metadata (address, user agent) is not part of the event.
func (s *Server) fireFormSubmitted(ctx context.Context, f *form.Form, sub *form.FormSubmission, data map[string]any, meta submitMeta) {
	if s.hooks == nil {
		return
	}
	s.hooks.Fire(ctx, sdk.FormSubmitted.Name, sdk.FormSubmittedEvent{
		FormID: f.ID.String(), FormSlug: f.Slug, SubmissionID: sub.ID.String(),
		Fields: data, SourcePath: meta.PageURL, SubmittedAt: sub.CreatedAt,
		Attribution: formAttributionEvent(sub.Attribution),
	})
}

// formAttributionEvent maps the stored attribution to the hook payload; nil
// stays nil so the key is omitted.
func formAttributionEvent(a *form.Attribution) *sdk.FormAttribution {
	if a == nil {
		return nil
	}
	conv := func(t *form.Touch) *sdk.FormTouch {
		if t == nil {
			return nil
		}
		return &sdk.FormTouch{Channel: t.Channel, Source: t.Source, Medium: t.Medium, Campaign: t.Campaign, Landing: t.Landing}
	}
	return &sdk.FormAttribution{First: conv(a.First), Last: conv(a.Last)}
}
