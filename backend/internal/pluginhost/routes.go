package pluginhost

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/logutil"
	"hatamoto.dev/core/internal/wasmhost"
	"hatamoto.dev/sdk"
)

// Plugin routes are declared in the manifest and served by two fixed
// catch-alls in the server (/api/v1/p/{plugin}/{rest...} behind auth and CSRF,
// /p/{plugin}/{rest...} public and rate limited). Each plugin has its own small
// router; the routers live in an immutable map behind an atomic pointer, so
// adding, replacing or removing a plugin's routes is one pointer swap and the
// request path takes no lock. Core routes are never shadowed: the plugin's
// path is only ever looked up below its fixed prefix.

// Limits of a plugin HTTP exchange.
const (
	maxRouteBodyBytes = 1 << 20
	routeExport       = "http_handle"
)

// Headers forwarded to and from the plugin.
var (
	requestHeaders  = []string{"Accept", "Accept-Language", "Content-Type", "User-Agent", "Referer", "Origin", "X-Request-Id"}
	responseHeaders = []string{"Content-Type", "Cache-Control", "Location", "Content-Disposition", "Etag"}
)

// pluginSandboxCSP is set on every plugin response: HTML a plugin returns runs
// without scripts and in an opaque origin, so it cannot act as the site or the
// admin.
const pluginSandboxCSP = "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src https: data:"

// Caller runs an export of a plugin (wasmhost.Host.Call).
type Caller func(ctx context.Context, plugin, export string, in []byte) ([]byte, error)

type pluginRouter struct {
	mux    *http.ServeMux
	routes map[string]sdk.Route // by "METHOD /path" pattern
	// m is the plugin's manifest: its declared request headers and cookies.
	m sdk.Manifest
}

// RouteRegistry holds the per-plugin routers of one mount (admin or public).
type RouteRegistry struct {
	call   Caller
	log    *slog.Logger
	public bool
	// keys returns a plugin's client.key visitor keys for a request context.
	keys func(ctx context.Context, plugin string) (addrKey, netKey string)
	// keyed reports whether a plugin holds client.key: its public responses
	// are per visitor whether or not this request produced a key.
	keyed func(plugin string) bool
	// keyFor derives the plugin's commenter key for a public request; nil on
	// the admin registry and when no keys are configured.
	keyFor func(ctx context.Context, plugin string) string
	// identity reports whether a plugin holds comments.identity; session
	// applies its commenter_session (see routes_session.go).
	identity func(plugin string) bool
	session  CommenterSessionFunc
	m        atomic.Pointer[map[string]*pluginRouter]
}

// NewRouteRegistry returns a registry serving either the admin or the public
// routes of the plugins.
func NewRouteRegistry(call Caller, public bool, log *slog.Logger) *RouteRegistry {
	if log == nil {
		log = slog.Default()
	}
	g := &RouteRegistry{call: call, log: log, public: public}
	empty := map[string]*pluginRouter{}
	g.m.Store(&empty)
	return g
}

// Set replaces plugin's router with one built from m's routes (only the routes
// of this registry's mount are used) and its declared request headers. A nil
// manifest, or one without routes here, removes it. It is safe to call while
// requests are being served.
func (g *RouteRegistry) Set(plugin string, m *sdk.Manifest) {
	var pr *pluginRouter
	var routes []sdk.Route
	if m != nil {
		routes = m.Routes
	}
	for _, r := range routes {
		if r.Public != g.public {
			continue
		}
		if pr == nil {
			pr = &pluginRouter{mux: http.NewServeMux(), routes: map[string]sdk.Route{}, m: *m}
		}
		pattern := r.Method + " " + r.Path
		pr.mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }) // matcher only; validated by the manifest
		pr.routes[pattern] = r
	}
	for {
		old := g.m.Load()
		next := make(map[string]*pluginRouter, len(*old)+1)
		for k, v := range *old {
			next[k] = v
		}
		if pr == nil {
			delete(next, plugin)
		} else {
			next[plugin] = pr
		}
		if g.m.CompareAndSwap(old, &next) {
			return
		}
	}
}

// Plugins lists the plugins that have routes here, sorted.
func (g *RouteRegistry) Plugins() []string {
	var out []string
	for k := range *g.m.Load() {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = jsonx.Encode(w, map[string]string{"error": msg})
}

// Serve handles the request for plugin; rest is the path below the mount
// (without the leading slash). user is nil on the public mount.
func (g *RouteRegistry) Serve(w http.ResponseWriter, r *http.Request, plugin, rest string, user *sdk.HTTPUser) {
	pr := (*g.m.Load())[plugin]
	if pr == nil {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	path := "/" + rest
	// The path that is authorised is the path the plugin receives, byte for
	// byte: anything the mux would clean or redirect (".." segments, "//",
	// a missing trailing slash) is a 404, never a different route.
	if cleanRoutePath(path) != path {
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	probe := r.Clone(r.Context())
	probe.URL.Path, probe.URL.RawPath, probe.RequestURI = path, "", path
	pw := &probeWriter{h: http.Header{}}
	pr.mux.ServeHTTP(pw, probe)
	switch pw.status {
	case http.StatusNoContent: // a route handler ran
	case http.StatusMethodNotAllowed:
		if allow := pw.h.Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	default: // not found, or the mux wants to redirect to another path
		writeJSONError(w, http.StatusNotFound, "not found")
		return
	}
	pattern := probe.Pattern
	route := pr.routes[pattern]
	if !g.public {
		roles := route.Roles
		if len(roles) == 0 {
			roles = []string{"owner"}
		}
		if user == nil || !slices.Contains(roles, user.Role) {
			writeJSONError(w, http.StatusForbidden, "forbidden")
			return
		}
		// The manifest list narrows who may call this route; the authorizer
		// must agree as well.
		ok, err := authz.Can(r.Context(), authzsubject.ForSession(user.ID, user.Role),
			authz.ActionPluginRouteInvoke, authz.Object{Kind: "plugin", ID: plugin})
		if err != nil || !ok {
			if err != nil {
				slog.WarnContext(r.Context(), "authz check failed", "plugin", plugin, "err", err)
			}
			writeJSONError(w, http.StatusForbidden, "forbidden")
			return
		}
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRouteBodyBytes))
	if err != nil {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	req := sdk.HTTPRequest{Method: r.Method, Path: path, Pattern: route.Path, PathValues: pathValues(route.Path, probe),
		Query: r.URL.Query(), Headers: map[string]string{}, User: user}
	for _, h := range append(slices.Clone(requestHeaders), pr.m.RequestHeaders...) {
		if v := r.Header.Get(h); v != "" {
			req.Headers[strings.ToLower(h)] = v
		}
	}
	if g.public {
		req.Cookies = routeCookies(r, pr.m)
		if g.keys != nil {
			req.AddrKey, req.NetKey = g.keys(r.Context(), plugin)
		}
		if g.keyFor != nil {
			req.CommenterKey = g.keyFor(r.Context(), plugin)
		}
	}
	if utf8.Valid(body) {
		req.Body = string(body)
	} else {
		req.BodyB64 = base64.StdEncoding.EncodeToString(body)
	}
	in, _ := jsonx.MarshalPinned(req)
	ctx := r.Context()
	var scope *visitorScope
	if g.public {
		// access.visitor answers only here: the plugin's own public route.
		ctx, scope = withVisitorScope(ctx, plugin, func(name string) (string, bool) {
			c, err := r.Cookie(name)
			if err != nil {
				return "", false
			}
			return c.Value, true
		})
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		// A safe method may be run again on a new instance if the guest traps.
		ctx = wasmhost.WithRetrySafe(ctx)
	}
	out, err := g.call(ctx, plugin, routeExport, in)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, wasmhost.ErrCircuitOpen) || errors.Is(err, wasmhost.ErrSaturated) || errors.Is(err, wasmhost.ErrNotLoaded) {
			status = http.StatusServiceUnavailable
		}
		g.log.Warn("plugin route failed", slog.String("plugin", plugin), slog.String("route", logutil.CapField(route.Path)), slog.Any("error", err))
		writeJSONError(w, status, "plugin error")
		return
	}
	var res sdk.HTTPResponse
	if err := jsonx.UnmarshalPinned(out, &res); err != nil {
		g.log.Warn("plugin route: bad response", slog.String("plugin", plugin), slog.Any("error", err))
		writeJSONError(w, http.StatusBadGateway, "plugin error")
		return
	}
	// A response built from a visitor key (client.key or commenter_key) is per
	// visitor even when the key came from this request alone.
	keyed := g.public && (req.CommenterKey != "" || g.keyed != nil && g.keyed(plugin))
	g.writeRouteResponse(w, r, res, pr.m, keyed, scope.Used())
}

func (g *RouteRegistry) writeRouteResponse(w http.ResponseWriter, r *http.Request, res sdk.HTTPResponse, m sdk.Manifest, keyed, visitor bool) {
	status := res.Status
	if status == 0 {
		status = http.StatusOK
	}
	if status < 200 || status > 599 {
		writeJSONError(w, http.StatusBadGateway, "plugin error")
		return
	}
	if len(res.SetCookies) > 0 && !g.public {
		g.log.Warn("plugin route: set_cookies on an admin route", slog.String("plugin", m.Name))
		writeJSONError(w, http.StatusBadGateway, "plugin error")
		return
	}
	if err := checkSetCookies(m, res.SetCookies); err != nil {
		g.log.Warn("plugin route: bad set_cookies", slog.String("plugin", m.Name), slog.Any("error", err))
		writeJSONError(w, http.StatusBadGateway, "plugin error")
		return
	}
	body := []byte(res.Body)
	if res.BodyB64 != "" {
		var err error
		if body, err = base64.StdEncoding.DecodeString(res.BodyB64); err != nil {
			writeJSONError(w, http.StatusBadGateway, "plugin error")
			return
		}
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	for _, name := range responseHeaders {
		for k, v := range res.Headers {
			if strings.EqualFold(k, name) && !hasControlByte(v) {
				h.Set(name, v)
			}
		}
	}
	if loc := h.Get("Location"); loc != "" && !safeLocation(loc) &&
		!(g.public && redirectStatus(status) && declaredRedirect(loc, m)) {
		// A redirect leaves for another origin only through the plugin's own
		// code paths (http.fetch), or from a public route to a host the
		// manifest declares in redirect_hosts; the site never does it on its
		// behalf.
		g.log.Warn("plugin route: Location is not allowed", slog.String("plugin", m.Name), slog.String("location", loc))
		h.Del("Location")
		writeJSONError(w, http.StatusBadGateway, "plugin error")
		return
	}
	if loc := h.Get("Location"); loc != "" && !safeLocation(loc) {
		// A declared external redirect is often per visitor (a checkout
		// URL): whatever the plugin sent, no cache may keep it.
		h.Set("Cache-Control", "no-store")
	}
	if len(res.SetCookies) > 0 {
		h.Set("Cache-Control", "no-store") // a response that sets a cookie is never cached
	}
	perVisitor := len(m.Cookies) > 0 && len(routeCookies(r, m)) > 0
	if !g.public || perVisitor || keyed {
		// Admin responses are per user, and so is a public response of a
		// plugin that reads cookies or was given visitor keys: never
		// shared-cacheable.
		if cc := strings.ToLower(h.Get("Cache-Control")); strings.Contains(cc, "public") || strings.Contains(cc, "s-maxage") {
			h.Set("Cache-Control", "no-store")
		} else if !strings.Contains(cc, "private") && !strings.Contains(cc, "no-store") {
			h.Set("Cache-Control", "private, "+h.Get("Cache-Control"))
		}
	}
	if g.public && len(m.Cookies) > 0 {
		// Anonymous answers of a plugin that reads cookies are cacheable, but
		// only for requests without them.
		h.Add("Vary", "Cookie")
	}
	if visitor {
		// The answer depended on the visitor's cookies: whatever the plugin
		// sent, no shared cache may keep it.
		h.Set("Cache-Control", "private, no-cache, no-store")
		if !slices.Contains(h.Values("Vary"), "Cookie") {
			h.Add("Vary", "Cookie")
		}
	}
	if h.Get("Content-Type") == "" && len(body) > 0 {
		h.Set("Content-Type", "text/plain; charset=utf-8")
	}
	if notModified(w, r, status, body, len(res.SetCookies) > 0) {
		return
	}
	h.Set("Content-Security-Policy", pluginSandboxCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	for i := range res.SetCookies {
		res.SetCookies[i].Name = PluginCookieName(m.Name, res.SetCookies[i].Name)
	}
	if res.CommenterSession != nil && !g.applySession(w, r, m.Name, res.CommenterSession) {
		return
	}
	WriteSetCookies(w, r, res.SetCookies)
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// cleanRoutePath is p as the mux would clean it, keeping a trailing slash.
func cleanRoutePath(p string) string {
	c := path.Clean(p)
	if strings.HasSuffix(p, "/") && c != "/" {
		c += "/"
	}
	return c
}

// safeLocation allows only a same-site path: "/x", not "//host" or "/\host".
// Browsers strip tabs and newlines before resolving a URL, so any control or
// space byte is refused outright ("/\t/evil.example" would become "//evil.example").
func safeLocation(l string) bool {
	for i := 0; i < len(l); i++ {
		if l[i] <= 0x20 || l[i] == 0x7f {
			return false
		}
	}
	if !strings.HasPrefix(l, "/") || strings.HasPrefix(l, "//") || strings.HasPrefix(l, "/\\") {
		return false
	}
	u, err := url.Parse(l)
	return err == nil && u.Scheme == "" && u.Host == "" && u.Opaque == "" && strings.HasPrefix(u.Path, "/")
}

// redirectStatus reports whether s is a status a declared redirect may use.
func redirectStatus(s int) bool {
	return s == http.StatusFound || s == http.StatusSeeOther || s == http.StatusTemporaryRedirect
}

// declaredRedirect reports whether l is https://<host>[/...][?...][#...] for a
// host listed in both m.RedirectHosts and m.AllowedHosts. The raw string is
// checked (browsers strip tabs and newlines and read "\" as "/"); the
// authority must equal a validated entry byte for byte, so userinfo, ports,
// percent-encoding, upper case and trailing dots never match.
func declaredRedirect(l string, m sdk.Manifest) bool {
	if len(m.RedirectHosts) == 0 {
		return false
	}
	for i := 0; i < len(l); i++ {
		if l[i] <= 0x20 || l[i] == 0x7f || l[i] == '\\' {
			return false
		}
	}
	rest, ok := strings.CutPrefix(l, "https://")
	if !ok {
		return false
	}
	host := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host = rest[:i]
	}
	if !slices.Contains(m.RedirectHosts, host) || !slices.Contains(m.AllowedHosts, host) {
		return false
	}
	u, err := url.Parse(l)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Host == host && u.Opaque == ""
}

// probeWriter records what the matcher mux answered. A matched route's
// handler writes 204; anything else (404, 405, a 301/308 redirect) is the
// mux's own.
type probeWriter struct {
	h      http.Header
	status int
}

func (p *probeWriter) Header() http.Header         { return p.h }
func (p *probeWriter) Write(b []byte) (int, error) { return len(b), nil }
func (p *probeWriter) WriteHeader(code int) {
	if p.status == 0 {
		p.status = code
	}
}

var wildcardRe = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)(\.\.\.)?\}`)

// pathValues returns the wildcard values of the matched route pattern.
func pathValues(routePath string, r *http.Request) map[string]string {
	var out map[string]string
	for _, m := range wildcardRe.FindAllStringSubmatch(routePath, -1) {
		if out == nil {
			out = map[string]string{}
		}
		out[m[1]] = r.PathValue(m[1])
	}
	return out
}

// hasControlByte reports a CR, LF, tab or other control byte, none of which
// belongs in a header value a plugin supplies.
func hasControlByte(v string) bool {
	for i := 0; i < len(v); i++ {
		if v[i] < 0x20 && v[i] != '\t' || v[i] == 0x7f {
			return true
		}
	}
	return false
}

// routeCookies returns the request cookies the plugin declared, by their short
// names, read from the namespaced browser cookies hmp_<plugin>_<name>. No
// other cookie is ever passed.
func routeCookies(r *http.Request, m sdk.Manifest) map[string]string {
	var out map[string]string
	for _, name := range m.Cookies {
		if c, err := r.Cookie(PluginCookieName(m.Name, name)); err == nil {
			if out == nil {
				out = map[string]string{}
			}
			out[name] = c.Value
		}
	}
	return out
}

// notModified answers 304 when the request's If-None-Match matches the
// response's ETag, and reports whether it did. A cacheable answer without an
// ETag of its own gets one from its body. Only a plain GET or HEAD 200 that
// sets no cookie takes part.
func notModified(w http.ResponseWriter, r *http.Request, status int, body []byte, setsCookie bool) bool {
	if status != http.StatusOK || setsCookie || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	h := w.Header()
	tag := h.Get("Etag")
	if tag == "" {
		cc := strings.ToLower(h.Get("Cache-Control"))
		if cc == "" || strings.Contains(cc, "no-store") || strings.Contains(cc, "private") || strings.Contains(cc, "no-cache") {
			return false
		}
		sum := sha256.Sum256(body)
		tag = `"` + hex.EncodeToString(sum[:16]) + `"`
		h.Set("Etag", tag)
	}
	if !etagMatches(r.Header.Get("If-None-Match"), tag) {
		return false
	}
	h.Del("Content-Type")
	h.Del("Content-Length")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNotModified)
	return true
}

// etagMatches is the weak comparison of RFC 9110 for an If-None-Match list.
func etagMatches(header, tag string) bool {
	tag = strings.TrimPrefix(tag, "W/")
	for _, c := range strings.Split(header, ",") {
		c = strings.TrimSpace(c)
		if c == "*" || strings.TrimPrefix(c, "W/") == tag {
			return true
		}
	}
	return false
}
