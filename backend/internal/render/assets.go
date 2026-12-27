package render

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func init() {
	// Not in Go's built-in table; the embedded Geist fonts need the right type.
	_ = mime.AddExtensionType(".woff2", "font/woff2")
	_ = mime.AddExtensionType(".ico", "image/x-icon")
}

// publicAPIPrefix, when set, replaces /api/v1/public (and /api/v1/track) in the
// served hm.js. Set once at boot, before the engine is built.
var publicAPIPrefix atomic.Pointer[string]

// SetPublicAPIPrefix makes hm.js call prefix instead of /api/v1/public, and
// prefix+"/track" instead of /api/v1/track. "" restores the defaults.
func SetPublicAPIPrefix(prefix string) {
	if prefix == "" {
		publicAPIPrefix.Store(nil)
		return
	}
	publicAPIPrefix.Store(&prefix)
}

// rewriteAPIPrefix points the default API paths in hm.js at the configured prefix.
func rewriteAPIPrefix(js []byte) []byte {
	p := publicAPIPrefix.Load()
	if p == nil {
		return js
	}
	js = bytes.ReplaceAll(js, []byte("/api/v1/public/"), []byte(*p+"/"))
	return bytes.ReplaceAll(js, []byte("/api/v1/track"), []byte(*p+"/track"))
}

// trackEngagementFn reports whether the served beacon may send engagement
// events; nil means yes.
var trackEngagementFn atomic.Pointer[func() bool]

// SetTrackEngagement installs the engagement opt-out: when f returns false the
// served hm-track.js is rendered without engagement events. The script is
// generated per request (5 minute cache), so a change shows within the cache
// lifetime. nil restores the default (engagement on).
func SetTrackEngagement(f func() bool) {
	if f == nil {
		trackEngagementFn.Store(nil)
		return
	}
	trackEngagementFn.Store(&f)
}

func trackEngagement() bool {
	if f := trackEngagementFn.Load(); f != nil {
		return (*f)()
	}
	return true
}

// hasLegacyBeacon reports whether a theme's hm.js (after the API prefix
// rewrite) still posts the pre-core pageview beacon.
func hasLegacyBeacon(js []byte) bool {
	if bytes.Contains(js, []byte("/api/v1/track")) {
		return true
	}
	p := publicAPIPrefix.Load()
	return p != nil && bytes.Contains(js, []byte(*p+"/track"))
}

// AssetPrefix is the URL prefix under which AssetHandler serves theme assets.
const AssetPrefix = "/theme/assets/"

// IconDir is the theme asset directory holding the site icons the server also
// answers at the site root (/favicon.ico, /apple-icon.png, ...). A theme
// overrides them by shipping its own files there.
const IconDir = "icons/"

// RootIcons are the root paths served from IconDir, without the leading slash.
var RootIcons = []string{"favicon.ico", "favicon-16.png", "favicon-32.png", "apple-icon.png", "icon-192.png", "icon-512.png"}

const (
	cacheImmutable = "public, max-age=31536000, immutable"
	cacheShort     = "public, max-age=300"
	// cacheIcons is for the unfingerprinted site icons: they change rarely,
	// and the ETag revalidates them when they do.
	cacheIcons = "public, max-age=2592000"
)

// buildBundle concatenates assets/css/base.css, the other sorted
// assets/css/*.css (wp-compat.css, blog.css, ...) and the sorted
// assets/css/sections/*.css into one fingerprinted stylesheet, and returns the
// JS entry point assets/js/hm.js. The CSS is minified (comments and the
// whitespace that carries no meaning go; the hash is of the served bytes).
// cssName is theme.<hash>.css. A theme that opts out of the default theme's
// CSS (NoDefaultCSS) gets only the stylesheets of its own layers: the chain
// without its last layer, the embedded default theme (see layered).
func buildBundle(t *Theme) (css []byte, js []byte, cssName string) {
	styles := t.chain
	if t.NoDefaultCSS && len(styles) > 1 {
		styles = styles[:len(styles)-1]
	}
	if b, err := styles.ReadFile("assets/css/base.css"); err == nil {
		css = append(css, b...)
		css = append(css, '\n')
	}
	extra, _ := styles.Glob("assets/css/*.css")
	sections, _ := styles.Glob("assets/css/sections/*.css")
	for _, names := range [][]string{extra, sections} {
		for _, n := range names {
			if n == "assets/css/base.css" {
				continue
			}
			if b, err := styles.ReadFile(n); err == nil {
				css = append(css, b...)
				css = append(css, '\n')
			}
		}
	}
	css = []byte(minifyCSS(string(css)))
	css = versionCSSURLs(css, t.chain)
	js, _ = t.chain.ReadFile("assets/js/hm.js")
	js = rewriteAPIPrefix(js)
	sum := sha256.Sum256(css)
	return css, js, "theme." + hex.EncodeToString(sum[:])[:12] + ".css"
}

// versionParam is the query parameter that carries a file's content version.
const versionParam = "v"

// assetVersion is the version of a file's bytes: the first 12 hex characters of
// their SHA-256, the same length the bundle names use.
func assetVersion(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])[:12]
}

// versionedAssetURL returns the address of a file under AssetPrefix with its
// content version attached ("/theme/assets/fonts/a.woff2?v=0123456789ab"), or
// the plain address when the chain has no such file. name is relative to
// AssetPrefix.
func versionedAssetURL(c Chain, name string) string {
	name = strings.TrimPrefix(name, "/")
	if !fs.ValidPath(name) {
		return AssetPrefix + name
	}
	b, err := c.ReadFile("assets/" + name)
	if err != nil {
		return AssetPrefix + name
	}
	return AssetPrefix + name + "?" + versionParam + "=" + assetVersion(b)
}

// newAssetFunc is the asset template function for one compiled chain. The
// chain does not change during a compile, so each name is read and hashed once
// and the answer, including the plain address for a missing file, is kept for
// every later page render.
func newAssetFunc(c Chain) func(string) string {
	var memo sync.Map // cleaned name -> URL
	return func(name string) string {
		name = strings.TrimPrefix(name, "/")
		if u, ok := memo.Load(name); ok {
			return u.(string)
		}
		u, _ := memo.LoadOrStore(name, versionedAssetURL(c, name))
		return u.(string)
	}
}

// cssURLRE matches one url(...) token: group 1 is the opening quote (or
// empty), group 2 the target.
var cssURLRE = regexp.MustCompile(`url\(\s*(["']?)([^"')\s]+)(["']?)\s*\)`)

// versionCSSURLs gives every url() in the bundle that points at a file of the
// theme's assets a ?v=<content hash> query, so the browser may cache the file
// for a year: the bundle's own name changes with these hashes. Targets
// outside /theme/assets/, data: URIs, absolute URLs, and targets that already
// carry a query, or name no file in the chain, are left as written. A relative
// target is resolved against /theme/assets/, where the bundle is served.
func versionCSSURLs(css []byte, c Chain) []byte {
	return cssURLRE.ReplaceAllFunc(css, func(m []byte) []byte {
		sub := cssURLRE.FindSubmatch(m)
		target := string(sub[2])
		if strings.ContainsAny(target, "?\\") || strings.HasPrefix(target, "//") || strings.Contains(target, ":") {
			return m
		}
		frag := ""
		if i := strings.IndexByte(target, '#'); i >= 0 {
			target, frag = target[:i], target[i:]
		}
		var abs string
		if strings.HasPrefix(target, "/") {
			abs = path.Clean(target)
		} else {
			abs = path.Join(AssetPrefix, target)
		}
		name, ok := strings.CutPrefix(abs, AssetPrefix)
		if !ok || name == "" {
			return m
		}
		v := versionedAssetURL(c, name)
		if !strings.Contains(v, "?") {
			return m
		}
		return []byte("url(" + string(sub[1]) + v + frag + string(sub[3]) + ")")
	})
}

// AssetHandler serves the theme's assets under AssetPrefix: the fingerprinted
// CSS bundle (immutable cache), hm.js and any other file below assets/ from
// the lookup chain (5 minute cache, or immutable when the request carries the
// file's current ?v= content version). Unknown paths and directories are 404.
func (t *Theme) AssetHandler() http.Handler {
	css, js, cssName := buildBundle(t)
	return &assetHandler{theme: t, css: css, js: js, cssName: cssName}
}

type assetHandler struct {
	theme   *Theme
	css, js []byte
	cssName string
}

func (h *assetHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, AssetPrefix)
	name = strings.TrimPrefix(name, "/")
	if name == "" || !fs.ValidPath(name) {
		http.NotFound(w, r)
		return
	}
	switch {
	case name == h.cssName:
		h.serve(w, r, name, h.css, cacheImmutable)
	case name == TrackScriptName:
		h.serve(w, r, name, trackScript(trackEngagement()), cacheShort)
	case name == LiveScriptName:
		h.serve(w, r, name, hmLiveSrc, cacheShort)
	case name == ConsentScriptName:
		cfg, ok := consentConfig(r.Context(), r.URL.Query().Get("l"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		h.serve(w, r, name, consentScript(cfg), cacheShort)
	case name == TagsScriptName:
		cfg, ok := tagsConfig(r.Context())
		if !ok {
			http.NotFound(w, r)
			return
		}
		h.serve(w, r, name, tagsScript(cfg), cacheShort)
	case isCustomCSSName(name):
		body, cur, ok := customCSS(r.Context())
		if !ok || name != cur {
			http.NotFound(w, r)
			return
		}
		h.serve(w, r, name, body, cacheImmutable)
	case name == "hm.js" && len(h.js) > 0:
		h.serve(w, r, name, h.js, versionedCache(r, h.js, cacheShort))
	case strings.HasPrefix(name, IslandPrefix):
		js, ok := widgets().islandByName(strings.TrimPrefix(name, IslandPrefix))
		if !ok {
			http.NotFound(w, r)
			return
		}
		h.serve(w, r, name, js, cacheImmutable)
	default:
		b, err := h.theme.chain.ReadFile("assets/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		cc := cacheShort
		if strings.HasPrefix(name, IconDir) {
			cc = cacheIcons
		}
		h.serve(w, r, name, b, versionedCache(r, b, cc))
	}
}

// versionedCache is the Cache-Control for an unfingerprinted file: immutable
// when the request names the file's current content version (?v=), otherwise
// fallback. A stale or made-up version never earns a long lifetime, so a file
// that changes under the same name is picked up as soon as a page links the
// new version.
func versionedCache(r *http.Request, body []byte, fallback string) string {
	if v := r.URL.Query().Get(versionParam); v != "" && v == assetVersion(body) {
		return cacheImmutable
	}
	return fallback
}

func (h *assetHandler) serve(w http.ResponseWriter, r *http.Request, name string, body []byte, cacheControl string) {
	sum := sha256.Sum256(body)
	hdr := w.Header()
	hdr.Set("ETag", `"`+hex.EncodeToString(sum[:])[:16]+`"`)
	hdr.Set("Cache-Control", cacheControl)
	hdr.Set("X-Content-Type-Options", "nosniff")
	// Public static files; the sandboxed canvas iframe has an opaque origin
	// and needs CORS to load fonts.
	hdr.Set("Access-Control-Allow-Origin", "*")
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		hdr.Set("Content-Type", ct)
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
}
