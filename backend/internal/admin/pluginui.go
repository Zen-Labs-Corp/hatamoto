package admin

import (
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/jsonx"
)

// Plugin admin pages. A plugin that declares ui in its manifest ships a page in
// its package's ui/ directory. The page runs in <iframe sandbox="allow-scripts">
// (no allow-same-origin: an opaque origin, no cookies, no admin DOM), is served
// from /plugin-ui/<plugin>/ with a strict CSP (no network of its own), and
// reaches the host only through a postMessage bridge the admin page relays:
//
//	iframe --postMessage--> pluginframe.js --POST /admin/plugins/<p>/bridge--> host
//
// The bridge endpoint runs as the signed-in user (a role the plugin's ui.roles
// allows) and offers four operations:
//
//   - route: call one of the plugin's own routes (the same registry as
//     /api/v1/p/<plugin>, with each route's role check). Every role the page is
//     open to may do this.
//   - host: call a host function the plugin's granted permissions allow. The
//     owner granted those permissions to the plugin's code, not to everyone who
//     can open its page, and a host call carries no per-user check, so this is
//     for the owner only. An editor's page reaches the same data through the
//     plugin's own routes, which carry per-route roles and the plugin's checks.
//   - admin.open: move the admin window to one fixed core screen (a form
//     submission or an entity's edit screen). Core checks that the item exists
//     and that the signed-in user may open it, and answers the address to the
//     frame host only; the page never sees it. Every role the page is open to
//     may ask; the per-item check is the gate.
//   - download: run one of the plugin's own routes with GET (the same checks as
//     route) and answer its file as a download: CSV, PDF or JSON, as an
//     attachment, within the output cap. Every other answer is one refusal.

const (
	uiCSP = "sandbox allow-scripts; default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
		"font-src 'self'; connect-src 'none'; form-action 'none'; base-uri 'none'; frame-ancestors 'self'"
	maxBridgeBody = 1 << 20
)

// mountPluginUIRoot registers the path the iframe loads from, outside /admin so
// the admin's own headers never apply to plugin code.
func (a *Admin) mountPluginUIRoot(r *httpx.Group) {
	r.HandleFunc("GET /plugin-ui/_sdk/bridge.js", a.handlePluginSDK)
	r.HandleFunc("GET /plugin-ui/{plugin}/{file...}", a.handlePluginUIFile)
}

// mountPluginUIScreens registers the old /ui redirect and the bridge endpoint.
func (a *Admin) mountPluginUIScreens(authed *httpx.Group) {
	g := authed.Group("", a.RequireCan(authz.ActionPluginUIAccess))
	g.HandleFunc("GET /plugins/{name}/ui", a.handlePluginUIRedirect)
	g.HandleFunc("POST /plugins/{name}/bridge", a.handlePluginBridge)
}

func uiRoles(u *PluginUIInfo) []string {
	if len(u.Roles) == 0 {
		return []string{"owner"}
	}
	return u.Roles
}

// uiAllows reports whether p's UI is loaded and open to role.
func uiAllows(p PluginInfo, role string) bool {
	return p.Loaded && p.UI != nil && slices.Contains(uiRoles(p.UI), role)
}

// pluginHomeTab is the tab a plugin page opens on: its own screen ("app")
// when role may open the UI, else "settings".
func pluginHomeTab(p PluginInfo, role string, manage, uiAccess bool) string {
	if uiAllows(p, role) && (manage || uiAccess) {
		return "app"
	}
	return "settings"
}

// mayOpenScreen reports whether the signed-in user may open p's screen tab.
func (a *Admin) mayOpenScreen(ctx context.Context, p PluginInfo) bool {
	obj := pluginObject(p.Name)
	return pluginHomeTab(p, userFrom(ctx).Role, a.canObj(ctx, authz.ActionPluginManage, obj), a.canObj(ctx, authz.ActionPluginUIAccess, obj)) == "app"
}

// coreTabLabels are the labels of the tabs core adds next to the screen tab.
var coreTabLabels = []string{"Settings", "Permissions", "Runs", "Automatic updates"}

// screenLabel names the screen tab: ui.title, else the plugin name. A title
// that reads like one of core's own tabs would give two tabs the same name, so
// it falls back to the plugin name too.
func screenLabel(p PluginInfo) string {
	if p.UI != nil {
		if t := strings.TrimSpace(p.UI.Title); t != "" && !slices.ContainsFunc(coreTabLabels, func(l string) bool { return strings.EqualFold(l, t) }) {
			return t
		}
	}
	return p.Name
}

// firstUIPlugin is the name of the first plugin whose UI role may open, or "".
func (a *Admin) firstUIPlugin(role string) string {
	pa := a.deps.Growth.Plugins
	if pa == nil {
		return ""
	}
	for _, p := range pa.Plugins() {
		if uiAllows(p, role) {
			return p.Name
		}
	}
	return ""
}

// uiPlugin finds a loaded plugin with a page the role may open.
func (a *Admin) uiPlugin(name, role string) (PluginInfo, bool) {
	pa := a.deps.Growth.Plugins
	if pa == nil {
		return PluginInfo{}, false
	}
	for _, p := range pa.Plugins() {
		if p.Name == name && uiAllows(p, role) {
			return p, true
		}
	}
	return PluginInfo{}, false
}

type pluginUIData struct {
	Name, Title, Src, Bridge, Functions string
	// Camera: the manifest asks for ui.allow camera and the owner granted it.
	// The page then carries data-camera and core's capture dialog.
	Camera bool
	// Zone is the site time zone (IANA name), handed to the page as ready.timeZone.
	Zone string
	// Runs is a JSON list of the runs the owner may start from the page
	// ([{name,title,inputs,start}]); empty for anyone else.
	Runs string
}

// pageRun is one entry of pluginUIData.Runs.
type pageRun struct {
	Name   string   `json:"name"`
	Title  string   `json:"title"`
	Inputs []string `json:"inputs"`
	Start  string   `json:"start"`
	Host   string   `json:"host"` // the one host a page-started run may reach, "" for none
}

// pluginPagePolicy is the Permissions-Policy of a granted plugin page: the
// global value (geolocation, camera and microphone off) with the camera open
// to the admin origin itself, so core's dialog can use it. The plugin's
// sandboxed frame has an opaque origin and never gets it.
const pluginPagePolicy = "geolocation=(), camera=(self), microphone=()"

// setCameraPolicy opens the camera to the admin page, only when ui has the
// camera granted. Any other page keeps the global header.
func setCameraPolicy(w http.ResponseWriter, ui *pluginUIData) {
	if ui != nil && ui.Camera {
		w.Header().Set("Permissions-Policy", pluginPagePolicy)
	}
}

// pluginUIFor is the plugin's admin UI frame for role, or nil when it has none,
// role may not open it, or the request has no session to bind the frame to. The
// frame URL carries a one-time ticket (frameticket.go) for the signed-in
// session of r.
func (a *Admin) pluginUIFor(r *http.Request, p PluginInfo, role string) *pluginUIData {
	if !uiAllows(p, role) {
		return nil
	}
	entry := p.UI.Entry
	if entry == "" {
		entry = "index.html"
	}
	_, sess, ok := a.cachedAuth(r)
	if !ok || sess == nil {
		return nil
	}
	tok := a.tickets.mint(ticketPluginUI, sess.ID, p.Name+"/"+entry, nil)
	if tok == "" {
		return nil
	}
	d := &pluginUIData{Camera: p.UI.Camera, Name: p.Name, Title: screenLabel(p), Src: "/plugin-ui/" + p.Name + "/" + entry + "?t=" + tok, Bridge: a.adminPath + "/plugins/" + p.Name + "/bridge", Zone: a.siteLocation(r.Context()).String()}
	if a.canObj(r.Context(), authz.ActionPluginUIHost, pluginObject(p.Name)) { // host functions are the owner's (see handlePluginBridge)
		d.Functions = strings.Join(p.UI.Functions, ",")
	}
	if len(p.Runs) > 0 && a.can(r.Context(), authz.ActionPluginManage) { // the gate of the owner group that mounts runs/{run}/start
		list := make([]pageRun, 0, len(p.Runs))
		host := ""
		if h := fixedRunHosts(p); len(h) > 0 {
			host = h[0]
		}
		for _, run := range p.Runs {
			names := make([]string, 0, len(run.Inputs))
			for _, in := range run.Inputs {
				names = append(names, in.Name)
			}
			list = append(list, pageRun{Name: run.Name, Title: run.Title, Inputs: names, Start: a.pluginURL(p.Name, "runs/"+run.Name+"/start"), Host: host})
		}
		if b, err := jsonx.Marshal(list); err == nil {
			d.Runs = string(b)
		}
	}
	return d
}

// handlePluginUIRedirect keeps the old /ui address working: the UI now lives on
// the plugin's first tab, /app (Settings for a plugin without a page the user
// may open). It is a 302: the target depends on the session and the plugin's
// state, and a browser keeps a 301 for good.
func (a *Admin) handlePluginUIRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, a.pluginHome(r, r.PathValue("name")), http.StatusFound)
}

// handlePluginUIFile serves ui/<file> of the plugin's package. An HTML document
// needs a signed-in user the plugin's page is open to and the one-time ticket
// (?t=) that page minted for this session and file; every miss is the admin
// refusal. Scripts, styles and images are public static files (a sandboxed
// frame sends no cookies for them).
func (a *Admin) handlePluginUIFile(w http.ResponseWriter, r *http.Request) {
	pk := a.deps.Growth.Packages
	plugin, file := r.PathValue("plugin"), r.PathValue("file")
	if pk == nil {
		http.NotFound(w, r)
		return
	}
	if isUIDocument(file) {
		u, sess, ok := a.authenticate(r)
		if !ok || sess == nil {
			a.refuse(w, r)
			return
		}
		if _, ok := a.uiPlugin(plugin, string(u.Role)); !ok {
			a.refuse(w, r)
			return
		}
		if _, ok := a.tickets.consume(ticketPluginUI, r.URL.Query().Get("t"), sess.ID, plugin+"/"+file); !ok {
			a.refuse(w, r)
			return
		}
	}
	h := w.Header()
	h.Set("Vary", "Cookie")
	// The frame is embedded by the admin page (frame-ancestors 'self' in the
	// CSP); say so for browsers and proxies that read X-Frame-Options, and drop
	// the site-wide report-only policy that would flag the embedding.
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Del("Content-Security-Policy-Report-Only")
	cache := "no-cache"
	if isUIDocument(file) {
		cache = "private, no-cache"
	}
	if !pk.UIFile(w, r, plugin, "ui/"+file, uiCSP, cache) {
		http.NotFound(w, r)
	}
}

// isUIDocument reports whether a ui/ file is an HTML or XHTML document (by
// extension, whatever its case, or by its resolved content type): those need a
// signed-in user. Scripts, styles and images stay public: a sandboxed frame
// sends no cookies for them (so an SVG used as an image must stay public too).
func isUIDocument(file string) bool {
	switch strings.ToLower(path.Ext(file)) {
	case ".html", ".htm", ".xhtml", ".xht":
		return true
	}
	ct := mime.TypeByExtension(path.Ext(file))
	return strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "application/xhtml")
}

// handlePluginSDK serves the small client a plugin page includes to talk to the
// bridge: <script src="/plugin-ui/_sdk/bridge.js"></script>.
func (a *Admin) handlePluginSDK(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(a.adminFS, "js/pluginsdk.js")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=300")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(b)
}

type bridgeRequest struct {
	Op     string         `json:"op"`
	Method string         `json:"method"`
	Path   string         `json:"path"`
	Query  map[string]any `json:"query"`
	Body   string         `json:"body"`
	Fn     string         `json:"fn"`
	Args   jsontext.Value `json:"args"`
	Screen string         `json:"screen"`
	ID     string         `json:"id"`
}

// openRefusal is one answer for a missing, malformed or forbidden target, so a
// role that may not see an item cannot learn whether it exists.
const openRefusal = "That item no longer exists or you cannot open it."

// adminTarget is the admin address of a fixed core screen, after the existence
// and role checks. known is false for a screen outside the closed list; ok is
// false for a target that is missing, malformed or not the user's to open.
func (a *Admin) adminTarget(ctx context.Context, screen, id string) (u string, known, ok bool) {
	switch screen {
	case "form.submission":
		sid, err := uuid.Parse(id)
		fs := a.deps.Growth.Forms
		if err != nil || fs == nil || !a.can(ctx, authz.ActionFormSubmissionRead) {
			return "", true, false
		}
		s, err := fs.GetSubmission(ctx, sid)
		if err != nil {
			if !errors.Is(err, form.ErrSubmissionNotFound) {
				a.logger().Error("open submission failed", "err", err)
			}
			return "", true, false
		}
		f, err := fs.GetForm(ctx, s.FormID)
		if err != nil {
			if !errors.Is(err, form.ErrFormNotFound) {
				a.logger().Error("open submission form failed", "err", err)
			}
			return "", true, false
		}
		return a.tabURL(f.ID, "", "", 1, s.ID.String()), true, true
	case "entity.edit":
		eid, err := uuid.Parse(id)
		es := a.deps.Content.Entities
		if err != nil || es == nil {
			return "", true, false
		}
		e, err := es.GetEntity(ctx, eid)
		if err != nil {
			if !errors.Is(err, entity.ErrEntityNotFound) {
				a.logger().Error("open entity failed", "err", err)
			}
			return "", true, false
		}
		if !a.canEntity(ctx, authz.ActionEntityUpdate, e) {
			return "", true, false
		}
		return a.adminPath + "/entities/" + e.ID.String() + "/edit", true, true
	}
	return "", false, false
}

type bridgeRouteReply struct {
	Status      int    `json:"status"`
	ContentType string `json:"content_type"`
	Body        string `json:"body"`
	Encoding    string `json:"encoding,omitempty"`
}

// validBridgePath is the path rule of the bridge ops that call a plugin route.
func validBridgePath(p string) bool {
	return strings.HasPrefix(p, "/") && len(p) <= 2048 && !strings.ContainsAny(p, "?#\\")
}

func bridgeQuery(in map[string]any) url.Values {
	q := url.Values{}
	for k, v := range in {
		q.Set(k, toString(v))
	}
	return q
}

func (a *Admin) handlePluginBridge(w http.ResponseWriter, r *http.Request) {
	pk := a.deps.Growth.Packages
	cu := userFrom(r.Context())
	p, ok := a.uiPlugin(r.PathValue("name"), cu.Role)
	if pk == nil || !ok {
		a.writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if !a.bridgeLimit.allow(cu.ID + "/" + p.Name) {
		w.Header().Set("Retry-After", "1")
		a.writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many requests"})
		return
	}
	var req bridgeRequest
	if status, _ := jsonx.DecodeRequest(w, r, &req, maxBridgeBody); status != 0 {
		a.writeJSON(w, status, map[string]string{"error": "bad request"})
		return
	}
	switch req.Op {
	case "route":
		if !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE"}, req.Method) || !validBridgePath(req.Path) {
			a.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad route"})
			return
		}
		q := bridgeQuery(req.Query)
		res := pk.CallRoute(r.Context(), p.Name, req.Method, strings.TrimPrefix(req.Path, "/"), q, []byte(req.Body), *cu)
		rep := bridgeRouteReply{Status: res.Status, ContentType: res.ContentType}
		if utf8.Valid(res.Body) {
			rep.Body = string(res.Body)
		} else {
			rep.Body, rep.Encoding = base64.StdEncoding.EncodeToString(res.Body), "base64"
		}
		a.writeJSON(w, http.StatusOK, rep)
	case "download":
		a.bridgeDownload(w, r, pk, p.Name, cu, req)
	case "host":
		if !a.canObj(r.Context(), authz.ActionPluginUIHost, pluginObject(p.Name)) {
			a.writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": map[string]string{"code": "permission_denied", "message": "host functions are available to the owner only; use the plugin's own routes"}})
			return
		}
		if !slices.Contains(p.UI.Functions, req.Fn) {
			a.writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": map[string]string{"code": "permission_denied", "message": req.Fn + " is not available to this plugin's page"}})
			return
		}
		out := pk.CallHost(r.Context(), p.Name, req.Fn, req.Args)
		h := w.Header()
		h.Set("Content-Type", "application/json; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		_, _ = w.Write(out)
	case "admin.open":
		u, known, ok := a.adminTarget(r.Context(), req.Screen, req.ID)
		switch {
		case !known:
			a.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown screen"})
		case !ok:
			a.writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": map[string]string{"code": "permission_denied", "message": openRefusal}})
		default:
			a.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": u})
		}
	default:
		a.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown op"})
	}
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	default:
		b, _ := jsonx.Marshal(x)
		return string(b)
	}
}

// bridgeLimiter is a token bucket per user and plugin: a looping page or a
// scripted editor cannot occupy the plugin's wasm pool.
type bridgeLimiter struct {
	mu sync.Mutex
	m  map[string]*bridgeBucket
}

type bridgeBucket struct {
	l    *rate.Limiter
	seen time.Time
}

const (
	bridgeRate  = 30 // calls per second
	bridgeBurst = 60
)

func (b *bridgeLimiter) allow(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string]*bridgeBucket{}
	}
	now := time.Now()
	if len(b.m) > 1024 {
		for k, v := range b.m {
			if now.Sub(v.seen) > 5*time.Minute {
				delete(b.m, k)
			}
		}
	}
	e := b.m[key]
	if e == nil {
		e = &bridgeBucket{l: rate.NewLimiter(bridgeRate, bridgeBurst)}
		b.m[key] = e
	}
	e.seen = now
	return e.l.Allow()
}
