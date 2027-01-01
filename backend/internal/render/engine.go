package render

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/menu"
)

// Options configures an Engine.
type Options struct {
	// Layers are theme file systems layered over the embedded default, highest
	// precedence first. The server passes the active theme package (loaded from
	// Postgres); none means the built-in default theme alone.
	Layers []fs.FS
	// Settings are the active theme's settings values, exposed to templates as
	// .Settings (see SetSettings).
	Settings map[string]any
	// HeadFilter optionally lets plugins add head tags (fail-open).
	HeadFilter HeadFilter
	// SiteGraphFilter optionally lets plugins extend the site graph (fail-open).
	SiteGraphFilter SiteGraphFilter
	// Data feeds the recent, terms, menu and srcset template funcs (optional).
	Data DataSource
	// ThemeName names the theme in boot fault identifiers (see SetThemeName).
	ThemeName string
	// Refs resolves ref nodes (synced blocks) and theme parts. Without it a ref
	// renders as a missing block.
	Refs RefSource
	// ExtSources resolves plugin data sources for ext.* bindings and source
	// loops, one batch per render (nil: no external data).
	ExtSources ExtSourceFunc
	// Logger receives rebuild and plugin partial diagnostics (default slog.Default()).
	Logger *slog.Logger
	// Preview marks an engine that previews a theme: its compiles never write
	// the shared record of refused plugin templates the admin lists.
	Preview bool
	// Strict makes New (and later rebuilds) refuse a theme whose templates fail the smoke
	// render, instead of serving the built-in default in its place. A caller that validates
	// and builds in one step (the as-of view of an old theme version) sets it.
	Strict bool
}

// requiredTemplates must be defined by the theme's partials.
var requiredTemplates = []string{"head", "header", "nav", "footer", "section", "scripts"}

// fixedLayouts are the layouts a theme may ship; the embedded default ships
// all of them, so the lookup always ends somewhere.
var fixedLayouts = []string{"page", "single", "home", "archive", "taxonomy", "author", "search", "404", "error", "coming-soon", "comment-confirm", "comment-signin"}

// layoutPrefixes name the family layouts: single-<schema>, archive-<schema>
// and taxonomy-<kind>.
var layoutPrefixes = []string{"single-", "archive-", "taxonomy-"}

// schemaLayoutRe is the shape of a schema slug or term kind in a layout name.
var schemaLayoutRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// layoutKey identifies one layout file: the chain layer (0 wins) it lives in
// and its name without "layouts/" and ".html".
type layoutKey struct {
	layer int
	name  string
}

// isLayoutName reports whether name is a layout the engine loads.
func isLayoutName(name string) bool {
	if slices.Contains(fixedLayouts, name) {
		return true
	}
	for _, p := range layoutPrefixes {
		if rest, ok := strings.CutPrefix(name, p); ok && schemaLayoutRe.MatchString(rest) {
			return true
		}
	}
	return false
}

// layoutCandidates is the template hierarchy for a view, most specific first:
//
//	single:   single-<schema> -> single -> page
//	home:     home -> page
//	archive:  archive-<schema> -> archive -> page
//	taxonomy: taxonomy-<kind> -> taxonomy -> page
//	author:   author -> page
//	search:   search -> page
//
// schema is the schema slug (single, archive) or the term kind (taxonomy).
func layoutCandidates(kind, schema string) []string {
	var out []string
	specific := func(prefix string) {
		if schemaLayoutRe.MatchString(schema) {
			out = append(out, prefix+schema)
		}
	}
	switch kind {
	case KindSingle:
		specific("single-")
		out = append(out, "single")
	case KindHome:
		out = append(out, "home")
	case KindArchive:
		specific("archive-")
		out = append(out, "archive")
	case KindTaxonomy:
		specific("taxonomy-")
		out = append(out, "taxonomy")
	case KindAuthor, KindSearch:
		out = append(out, kind)
	}
	return append(out, "page")
}

var sectionTypeRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Engine renders pages from a layered theme. It is safe for concurrent use.
type Engine struct {
	opts     Options
	log      *slog.Logger
	plugins  *pluginRegistry
	settings atomic.Pointer[map[string]any]
	// assetOverride (optional) lets a request be served another engine's theme
	// assets (theme preview).
	assetOverride atomic.Pointer[func(*http.Request) http.Handler]

	// partWarned dedupes the log lines of skipped theme parts.
	partWarned sync.Map

	mu    sync.RWMutex
	chain Chain // theme layers, then the embedded default; guarded by mu
	cur   *compiled
	// failedGen is the plugin generation a rebuild already failed for: the
	// previous version keeps serving and nothing recompiles per request until
	// the registry or the theme changes again.
	failedGen int
	failed    bool

	themeName atomic.Value // string: the theme being applied, for boot fault ids
}

// SetThemeName names the theme the next SetTheme applies, so a fault it
// causes has a stable identifier.
func (e *Engine) SetThemeName(name string) { e.themeName.Store(name) }

// ThemeName is the name theme.json gives the theme in effect ("" when it has
// none). It keys the theme's stored string overrides.
func (e *Engine) ThemeName() string { return e.current().theme.Name }

// faultTheme is the theme name boot fault identifiers carry.
func (e *Engine) faultTheme() string {
	if n, _ := e.themeName.Load().(string); n != "" {
		return n
	}
	return "custom"
}

// compiled is one immutable parsed template set for a theme version.
type compiled struct {
	theme      *Theme
	version    string
	pluginSize int
	layers     int // chain length
	// themeTypes are the section types the theme defines itself, set only by a
	// serving compile; commit publishes it with the templates.
	themeTypes map[string]bool
	// root is the shared base set (base, partials, sections, dispatch). It is
	// never executed, only cloned, once per layout that is first requested.
	root *template.Template
	// layerSrc holds each layout's source, read at compile time so a later
	// rewrite of the layer's files cannot change a lazily built layout.
	layerSrc map[layoutKey]string
	// readsForms: some base, partial, layout or section (other than
	// contact_form) source mentions .Forms, so
	// entity pages need the form map; false skips that query.
	readsForms bool
	// layouts is immutable after compileChain; each slot builds once.
	layouts map[layoutKey]*layoutSlot
	// builds counts on-demand layout builds of this chain (not the activation checks).
	builds  atomic.Int64
	assets  http.Handler
	cssName string
	hasJS   bool
	jsVer   string // content version of hm.js, "" when the theme has none
	// preload is the theme's <link rel="preload"> block (theme.json "preload"), "" when none.
	preload template.HTML
	// legacyBeacon: the theme's own hm.js still posts the old pageview beacon, so
	// the core hm-track.js tag is skipped (one sender, no double count).
	legacyBeacon bool
	// homeShows caches homeShowsPage per theme settings (*map[string]any).
	homeShows sync.Map
}

// layoutEntry is one built layout: a clone of the base set plus the part slot
// wrapped around its content (empty when the theme did not opt in or the
// layout is not a single*/archive* one).
type layoutEntry struct {
	tmpl *template.Template
	slot string
}

// layoutSlot builds its layout at most once, caching the result and the error.
type layoutSlot struct {
	once sync.Once
	e    *layoutEntry
	err  error
}

// buildLayout clones root, parses the layout source into the clone and wraps
// its content slot. It is the single definition of a layout, used both to
// validate a theme (result discarded) and to serve requests.
func buildLayout(root *template.Template, th *Theme, name, src string) (*layoutEntry, error) {
	clone, err := root.Clone()
	if err != nil {
		return nil, err
	}
	if _, err := clone.New("layouts/" + name + ".html").Parse(src); err != nil {
		return nil, fmt.Errorf("layouts/%s.html: %w", name, err)
	}
	if clone.Lookup("content") == nil {
		return nil, fmt.Errorf("layouts/%s.html must define \"content\"", name)
	}
	le := &layoutEntry{tmpl: clone}
	if slot := contentSlot(name); slot != "" && th.BuilderParts[slot] {
		if err := wrapPartial(clone, "content", contentWrapper); err != nil {
			return nil, fmt.Errorf("layouts/%s.html: %w", name, err)
		}
		le.slot = slot
	}
	return le, nil
}

// layout returns the built layout for k, building it on first use. ok is false
// when no such layout file exists.
func (c *compiled) layout(k layoutKey) (le *layoutEntry, ok bool, err error) {
	ls, ok := c.layouts[k]
	if !ok {
		return nil, false, nil
	}
	ls.once.Do(func() {
		c.builds.Add(1)
		ls.e, ls.err = buildLayout(c.root, c.theme, k.name, c.layerSrc[k])
	})
	return ls.e, true, ls.err
}

// New builds an Engine with chain [o.Layers..., embedded default].
func New(o Options) (*Engine, error) { return newEngine(o, defaultPlugins) }

func newEngine(o Options, p *pluginRegistry) (*Engine, error) {
	e := &Engine{opts: o, plugins: p, log: o.Logger}
	if e.log == nil {
		e.log = slog.Default()
	}
	e.SetThemeName(o.ThemeName)
	e.chain = layered(o.Layers)
	e.SetSettings(o.Settings)

	c, err := e.compile(e.chain)
	if err != nil {
		return nil, err
	}
	e.commit(c)
	return e, nil
}

// layered is [layers..., embedded default].
func layered(layers []fs.FS) Chain {
	c := make(Chain, 0, len(layers)+1)
	c = append(c, layers...)
	return append(c, DefaultFS())
}

// SetTheme switches the engine to a new set of theme layers without a restart.
// A theme that does not compile is refused and the current one keeps serving.
// A theme that compiles but cannot render is accepted like at boot (see
// compile); use CheckTheme first to learn about that.
func (e *Engine) SetTheme(layers ...fs.FS) error {
	chain := layered(layers)
	e.mu.Lock()
	defer e.mu.Unlock()
	c, err := e.compile(chain)
	if err != nil {
		return err
	}
	e.chain, e.failed = chain, false
	e.commit(c)
	return nil
}

// CheckTheme reports why layers could not serve pages: a template that does
// not parse, a missing required template, or one that fails against a fixture
// page of every layout kind. It changes nothing, the refused-template list
// included.
func (e *Engine) CheckTheme(layers ...fs.FS) error {
	chain := layered(layers)
	if _, err := e.compileChain(chain, e.opts.Data, false); err != nil {
		return err
	}
	if len(layers) > 0 {
		return e.smokeRender(chain)
	}
	return nil
}

// SetSettings replaces the theme settings templates read as .Settings.
func (e *Engine) SetSettings(m map[string]any) {
	if m == nil {
		m = map[string]any{}
	}
	e.settings.Store(&m)
}

// SectionTypes returns the section types a theme made of layers would render:
// its own, the built-in default's and installed plugins', sorted.
func (e *Engine) SectionTypes(layers ...fs.FS) ([]string, error) {
	th, err := LoadTheme(layered(layers))
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for t := range th.Sections {
		seen[t] = true
	}
	for t := range e.plugins.gated().sections {
		seen[t] = true
	}
	return sortedKeysBool(seen), nil
}

func sortedKeysBool(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Refresh compiles the template set now if the plugin registry or a plugin's
// site.scripts grant changed since the last compile, so the refused-template
// list is current without waiting for a page render. It is cheap when nothing
// changed, and a failed rebuild is not retried (see current).
func (e *Engine) Refresh() { e.current() }

// current returns the compiled set, rebuilding when the plugin registry
// changed.
func (e *Engine) current() *compiled {
	e.mu.RLock()
	c, failed, failedGen := e.cur, e.failed, e.failedGen
	e.mu.RUnlock()

	gen := e.plugins.size()
	if gen == c.pluginSize || (failed && failedGen == gen) {
		return c
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur != c { // someone else rebuilt
		return e.cur
	}
	next, err := e.compile(e.chain)
	if err != nil {
		e.log.Error("render: theme rebuild failed, keeping previous version", "error", err)
		NoteBootFault("theme-rebuild-failed:" + e.faultTheme())
		e.failed, e.failedGen = true, gen
		return c
	}
	e.failed = false
	e.commit(next)
	return next
}

// commit makes c the serving set and records its theme section types with it,
// so a refused compile leaves the previous record. Callers hold e.mu or own e.
func (e *Engine) commit(c *compiled) {
	e.cur = c
	if c.themeTypes != nil {
		e.plugins.setThemeTypes(c.themeTypes)
	}
}

// compile builds the template set for the engine's chain. A site or disk theme
// that loads but cannot render (see smokeRender) is logged and replaced by the
// embedded default templates, so a broken override never turns into a 500 on
// every page. The compiled version stays the chain's hash.
func (e *Engine) compile(chain Chain) (*compiled, error) {
	c, err := e.compileChain(chain, e.opts.Data, !e.opts.Preview)
	if err != nil { // structural errors (parse, missing templates) reject the theme
		return nil, err
	}
	if len(chain) > 1 {
		if err := e.smokeRender(chain); err != nil {
			if e.opts.Strict {
				return nil, err
			}
			e.log.Error("render: theme templates failed validation, falling back to the default theme", "error", err)
			NoteBootFault("theme-fallback:" + e.faultTheme())
			d, derr := e.compileChain(Chain{DefaultFS()}, e.opts.Data, !e.opts.Preview)
			if derr != nil {
				return nil, derr
			}
			d.version = chainHash(chain)
			return d, nil
		}
	}
	return c, nil
}

// compileChain builds the template set for chain. Only the serving compile
// passes record: smoke, theme-check and preview compiles leave the shared
// refused-template list alone.
func (e *Engine) compileChain(chain Chain, ds DataSource, record bool) (*compiled, error) {
	th, err := LoadTheme(chain)
	if err != nil {
		return nil, err
	}
	var themeTypes map[string]bool
	if record {
		themeTypes = sectionSet(th.Sections) // before plugin sections join th.Sections
	}
	funcs := baseFuncs()
	maps.Copy(funcs, dataFuncs(ds))
	size := e.plugins.size() // before the snapshot: a later grant change rebuilds
	snap := e.plugins.gated()
	maps.Copy(funcs, snap.funcs)
	funcs["t"] = newTFunc(th.Strings) // after the copy: the snapshot carries the generic one
	funcs["hlrich"] = hlrich          // after the copy: a plugin func cannot shadow it
	funcs["asset"] = newAssetFunc(chain)
	// Compile-set only: the plugin snapshot never carries it, so plugin source cannot call it.
	funcs[rangeBudgetFunc] = func(plugin, tmpl string) *rangeHandle { return newRangeHandle(e.log, plugin, tmpl) }

	baseSrc, err := chain.ReadFile("layouts/base.html")
	if err != nil {
		return nil, fmt.Errorf("theme has no layouts/base.html: %w", err)
	}
	readsForms := mentionsForms(string(baseSrc))
	root, err := template.New("base").Funcs(funcs).Parse(string(baseSrc))
	if err != nil {
		return nil, fmt.Errorf("layouts/base.html: %w", err)
	}

	partials, err := chain.Glob("partials/*.html")
	if err != nil {
		return nil, err
	}
	for _, p := range partials {
		b, err := chain.ReadFile(p)
		if err != nil {
			return nil, err
		}
		if _, err := root.New(p).Parse(string(b)); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		readsForms = readsForms || mentionsForms(string(b))
	}
	// Plugin templates are vetted in scratch sets first (they may only define
	// names of their own) and only the vetted ones join the theme's set, so a
	// plugin can neither replace a theme template nor stop the theme compiling.
	pPartials, pSections, vetWhy := snap.vet(th.Sections, e.log)
	// refused feeds the admin list of templates that are not registered.
	refused := map[string][]string{}
	for plugin, why := range vetWhy {
		refused[plugin] = append(refused[plugin], why)
	}
	names := make([]string, 0, len(pPartials))
	for n := range pPartials {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		readsForms = readsForms || mentionsForms(pPartials[n])
		if _, err := root.New(n).Parse(pPartials[n]); err != nil {
			e.log.Warn("render: skipping plugin partial", "partial", n, "error", err) // fail-open
			p := snap.owner["p:"+n]
			refused[p] = append(refused[p], "partial "+n+": "+err.Error())
			continue
		}
		rewritePluginRanges(root, n, pPartials[n], snap.owner["p:"+n])
	}

	// Plugin section packs sit below the theme: a theme section of the same
	// type wins, the rest are added (vet already skipped the former).
	for typ, src := range pSections {
		th.Sections[typ] = &SectionDef{Type: typ, Template: src}
	}

	var dispatch strings.Builder
	dispatch.WriteString(`{{define "section-dispatch"}}`)
	types := make([]string, 0, len(th.Sections))
	for typ := range th.Sections {
		types = append(types, typ)
	}
	sort.Strings(types)
	skipSection := func(typ, reason string) {
		p := snap.owner["s:"+typ]
		refused[p] = append(refused[p], "section "+typ+": "+reason)
	}
	first := true
	for _, typ := range types {
		if !sectionTypeRe.MatchString(typ) {
			return nil, fmt.Errorf("invalid section type name %q (want [a-z][a-z0-9_]*)", typ)
		}
		_, fromPlugin := pSections[typ]
		if _, err := root.New("sections/" + typ + ".html").Parse(th.Sections[typ].Template); err != nil {
			if fromPlugin { // fail-open: a plugin section never breaks the theme
				e.log.Warn("render: skipping plugin section", "type", typ, "error", err)
				skipSection(typ, err.Error())
				continue
			}
			return nil, fmt.Errorf("sections/%s.html: %w", typ, err)
		}
		if root.Lookup("section-"+typ) == nil {
			if fromPlugin {
				e.log.Warn("render: skipping plugin section", "type", typ, "error", "does not define its section template")
				skipSection(typ, "does not define its section template")
				continue
			}
			return nil, fmt.Errorf("sections/%s.html must define \"section-%s\"", typ, typ)
		}
		if fromPlugin {
			rewritePluginRanges(root, "sections/"+typ+".html", th.Sections[typ].Template, snap.owner["s:"+typ])
			if err := escapeProbe(root, typ); err != nil { // fail-open, as for a parse error
				e.log.Warn("render: skipping plugin section", "type", typ, "error", err)
				skipSection(typ, err.Error())
				continue
			}
		}
		// A section that reads .Page.Forms needs the form map too. contact_form
		// is left out: the server loads its form by slug, and counting it would
		// switch the query on for every theme (the embedded default ships it).
		if typ != "contact_form" {
			readsForms = readsForms || mentionsForms(th.Sections[typ].Template)
		}
		kw := "else if"
		if first {
			kw, first = "if", false
		}
		fmt.Fprintf(&dispatch, `{{%s eq .Type %q}}{{template "section-%s" .}}`, kw, typ, typ)
	}
	if !first {
		dispatch.WriteString(`{{end}}`)
	}
	dispatch.WriteString(`{{end}}`)
	if record {
		e.plugins.noteCompileRefused(slices.Compact(slices.Sorted(maps.Values(snap.owner))), refused)
	}
	if _, err := root.New("section-dispatch").Parse(dispatch.String()); err != nil {
		return nil, fmt.Errorf("section dispatch: %w", err)
	}

	for _, n := range requiredTemplates {
		if root.Lookup(n) == nil {
			return nil, fmt.Errorf("theme must define template %q (usually in partials/%s.html)", n, n)
		}
	}
	// Opted-in header and footer slots: wrap before the layouts are cloned.
	for slot, wrapper := range map[string]string{builder.SlotHeader: headerWrapper, builder.SlotFooter: footerWrapper} {
		if th.BuilderParts[slot] {
			if err := wrapPartial(root, slot, wrapper); err != nil {
				return nil, err
			}
		}
	}

	c := &compiled{
		theme:      th,
		version:    chainHash(chain),
		pluginSize: size,
		themeTypes: themeTypes,
		layers:     len(chain),
		root:       root,
		layerSrc:   map[layoutKey]string{},
		readsForms: readsForms,
		layouts:    map[layoutKey]*layoutSlot{},
	}
	// Every layer's layouts are parsed, not only the winning copy of each name:
	// the hierarchy falls through a theme's own files before the default's.
	for layer, fsys := range chain {
		files, err := fs.Glob(fsys, "layouts/*.html")
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			name := strings.TrimSuffix(path.Base(f), ".html")
			if !isLayoutName(name) {
				if name == "base" {
					continue
				}
				e.log.Warn("render: layout file is not read; rename it (single-<schema>.html, archive-<schema>.html, taxonomy-<kind>.html or a fixed layout name)", "file", f)
				continue
			}
			src, err := fs.ReadFile(fsys, f)
			if err != nil {
				return nil, err
			}
			// Validate now (parse errors, missing content), keep nothing: one
			// throwaway clone alive at a time. Requests rebuild from the source.
			if _, err := buildLayout(root, th, name, string(src)); err != nil {
				return nil, err
			}
			k := layoutKey{layer, name}
			c.layerSrc[k] = string(src)
			c.readsForms = c.readsForms || mentionsForms(string(src))
			c.layouts[k] = &layoutSlot{}
		}
	}
	for _, name := range []string{"page", "404", "error"} {
		if !c.has(name) {
			return nil, fmt.Errorf("theme has no layouts/%s.html", name)
		}
	}

	_, js, cssName := buildBundle(th)
	c.cssName, c.hasJS = cssName, len(js) > 0
	c.preload = themePreloadHead(chain, th.Preload)
	if c.hasJS {
		c.jsVer = assetVersion(js)
	}
	c.legacyBeacon = hasLegacyBeacon(js)
	c.assets = th.AssetHandler()
	return c, nil
}

// mentionsForms reports whether template source reads .Forms.
func mentionsForms(src string) bool { return strings.Contains(src, ".Forms") }

// ReadsForms reports whether any layout or partial of the serving theme reads
// .Forms; when not, entity pages need not load the form definitions.
func (e *Engine) ReadsForms() bool { return e.current().readsForms }

// pageData is the dot of every layout: the PageView plus derived render data.
type pageData struct {
	PageView
	Head headView
	// Blocks are the prepared (ordered, visible, sanitised) sections.
	Blocks []preparedSection
	// Body is attributes.content sanitised with the rich-text policy at render
	// time; empty when the entity has none.
	Body template.HTML

	// PluginHead and PluginBody are the plugin public-asset slots: markup the
	// host inserts just before </head> and </body> through the "plugin-head" and
	// "plugin-body" partials. They carry the stylesheet and script links of
	// installed plugin packages (their assets/plugin.css and assets/plugin.js).
	PluginHead, PluginBody template.HTML

	// Settings are the active theme's settings (its settings_schema values,
	// defaults merged), read-only.
	Settings map[string]any

	// Strings are the resolved theme strings (defaults with the request's
	// overrides on top), read by the "t" func.
	Strings map[string]string

	// Part is the markup of the active theme parts; zero unless the theme opted
	// in and the owner assigned a part (see parts.go).
	Part partOut

	CSSHref    string
	JSHref     string
	Tokens     cssTokens
	Status     int
	StatusText string
}

// pick returns the layout for the first candidate any layer has, trying every
// candidate in the highest-precedence layer before the next layer.
// The layout is built on first use; a build error is returned with ok true.
func (c *compiled) pickEntry(candidates ...string) (*layoutEntry, bool, error) {
	for layer := range c.layers {
		for _, name := range candidates {
			if _, ok := c.layouts[layoutKey{layer, name}]; ok {
				return c.layout(layoutKey{layer, name})
			}
		}
	}
	return nil, false, nil
}

// has reports whether any layer ships the layout, without building it.
func (c *compiled) has(name string) bool {
	for layer := range c.layers {
		if _, ok := c.layouts[layoutKey{layer, name}]; ok {
			return true
		}
	}
	return false
}

// pick is pickEntry for callers that only need the template; a layout that
// cannot be built counts as absent.
func (c *compiled) pick(candidates ...string) (*template.Template, bool) {
	le, ok, err := c.pickEntry(candidates...)
	if !ok || err != nil {
		return nil, false
	}
	return le.tmpl, true
}

// escapeProbe runs html/template's contextual escaping on the section alone, in
// a throwaway clone, without executing anything. A section the escaper refuses
// (say, a tag left open) must not reach the shared dispatch: a failed escape
// leaves the template half rewritten and a later Execute of it can panic.
func escapeProbe(root *template.Template, typ string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("escape panic: %v", r)
		}
	}()
	probe, err := root.Clone()
	if err != nil {
		return err
	}
	if _, err := probe.New("escape-probe").Parse(fmt.Sprintf(`{{if false}}{{template "section-%s" .}}{{end}}`, typ)); err != nil {
		return err
	}
	var te *template.Error
	if err := probe.ExecuteTemplate(io.Discard, "escape-probe", nil); errors.As(err, &te) {
		return err
	}
	return nil
}

func (e *Engine) execute(w io.Writer, candidates []string, v *PageView, status int) error {
	return e.executeWith(e.current(), w, candidates, v, status)
}

func (e *Engine) executeWith(c *compiled, w io.Writer, candidates []string, v *PageView, status int) error {
	f := enterRangeFunnel()
	defer f.exit()
	le, ok, err := c.pickEntry(candidates...)
	if !ok {
		return fmt.Errorf("render: no layout among %v", candidates)
	}
	if err != nil {
		return fmt.Errorf("render %s: %w", candidates[0], err)
	}
	tmpl := le.tmpl
	settings := *e.settings.Load()
	v.Site.Dir = siteDir(v.Site.Language)
	v.strs = resolveStrings(c.theme.Strings, v.StringOverrides)
	localizeHomeCrumb(v)
	e.setFactRoot(v)
	d := &pageData{
		PageView:   *v,
		CSSHref:    AssetPrefix + c.cssName,
		Tokens:     sanitizeTokens(v.Site.Tokens),
		Status:     status,
		StatusText: http.StatusText(status),
		Settings:   settings,
		Strings:    v.strs,
	}
	var docCSS builderCSS
	v.anchors, v.formIsland = newAnchorSet(), false
	if v.Doc != nil {
		d.Blocks, docCSS = e.docBlocks(c, v)
	} else {
		d.Blocks = prepareSectionsFor(c.theme, v.Sections, v.Canvas, v)
		if c.theme.BuilderTokens {
			docCSS = newBuilderCSS(c, v, false)
		}
	}
	// Body is expanded here, before the form island decision below.
	d.Body = template.HTML(RewriteEntityLinks(string(e.entryBody(c, tmpl, v, settings)), v.EntityLinks)) // #nosec G203 -- sanitised, only href replaced
	docCSS.markFormSections(d.Blocks, v.Forms)
	if parts, pc := e.renderParts(c, le, v); pc != nil {
		d.Part = parts
		docCSS.merge(*pc)
		docCSS.compilePresets(v.Site.Design)
	}
	if v.formIsland {
		if docCSS.kinds == nil {
			docCSS.kinds = map[string]bool{}
		}
		docCSS.kinds["form"] = true
	}
	if lp := v.loopPaged; lp != nil {
		d.Head = e.pagedHead(v, lp)
	} else {
		d.Head = e.headView(v)
	}
	// Editor frames (preview and canvas) run no page scripts: no plugin
	// site.scripts, island, hm.js or head-filter script tag, so nothing in the
	// frame can drive the editor. Stylesheets and JSON-LD data blocks stay.
	// Exceptions the gate cannot cover: sanitiser gaps and scripts a third-party
	// theme hardcodes; the sandbox CSP and the bridge port are the backstop.
	framed := v.Preview || v.Canvas
	editor := framed || v.Access != nil || v.CommentConfirm != nil || v.CommentSignIn != nil // access, comment-confirm and comment-signin pages run no plugin or page scripts
	d.PluginHead, d.PluginBody = pluginAssetMarkup(!editor)
	builderHead := docCSS.head()
	d.PluginHead += builderHead
	var islands template.HTML
	if !editor {
		islands = docCSS.islands(v.Localizer)
	} else {
		d.Head.Ext = dropScriptSrc(d.Head.Ext)
	}
	d.PluginBody += islands
	var track template.HTML
	if !editor && !v.PreviewSite && !c.legacyBeacon {
		track = trackTag
		d.PluginBody += track
	}
	var consent template.HTML
	if cfg, ok := consentConfig(ctxOrBackground(v.Ctx), v.Localizer.Locale()); ok && !editor && !v.PreviewSite {
		consent = consentTag(cfg)
	}
	var tagsHTML template.HTML
	if cfg, ok := tagsConfig(ctxOrBackground(v.Ctx)); ok && !editor && !v.PreviewSite {
		tagsHTML = tagsMarkup(cfg)
		d.PluginBody += tagsHTML
	}
	if d.Related == nil {
		// Views with no entity (404, error, archive) still let a shared partial
		// `call .Related` safely.
		d.Related = func(int) []RelatedItem { return nil }
	}
	if d.Series == nil {
		d.Series = func() *SeriesView { return nil }
	}
	if d.PostsByAuthor == nil {
		d.PostsByAuthor = func(_, page int) PostsPage { return PostsPage{Page: max(page, 1), Pages: 1} }
	}
	if d.PageNum < 1 {
		d.PageNum = 1
	}
	for i := range d.Blocks {
		finishBlock(&d.Blocks[i], v, d.Settings, d.Strings)
	}
	// Legacy hm.js carries its own pageview beacon.
	if c.hasJS && !editor && !(v.PreviewSite && c.legacyBeacon) {
		d.JSHref = AssetPrefix + "hm.js?" + versionParam + "=" + c.jsVer
	}
	e.isolateSections(v.Ctx, tmpl, d.Blocks)
	// The trial render must not use up the page's range budget.
	f.reset()
	var buf bytes.Buffer // render fully first so a template error never emits a partial page
	if err := safeExecute(&buf, tmpl, "base", d); err != nil {
		return fmt.Errorf("render %s: %w", candidates[0], err)
	}
	out := buf.Bytes()
	if builderHead != "" && !bytes.Contains(out, []byte(docCSS.marker())) {
		out = spliceHead(out, builderHead) // the theme never printed plugin-head
	}
	if c.preload != "" {
		out = spliceHead(out, c.preload) // theme.json "preload": core adds the links, no theme template needed
	}
	if fh := fontHead(v.Site.Fonts, v.Site.FontPreload); fh != "" {
		out = spliceHead(out, fh) // owner fonts: core adds them, no theme template needed
	}
	if !editor { // the builder canvas and preview keep both rows visible for the owner
		if dh := deviceHideHead(out); dh != "" {
			out = spliceHead(out, dh)
		}
	}
	if v.Site.CustomCSSName != "" {
		out = spliceHead(out, customLink(v.Site.CustomCSSName)) // last in <head>, so after the theme's stylesheet
	}
	if islands != "" && !bytes.Contains(out, []byte(islands)) {
		out = spliceBody(out, islands) // the theme never printed plugin-body
	}
	if track != "" && !bytes.Contains(out, []byte(track)) {
		out = spliceBody(out, track) // the theme never printed plugin-body
	}
	if tagsHTML != "" && !bytes.Contains(out, []byte(tagsHTML)) {
		out = spliceBody(out, tagsHTML) // the theme never printed plugin-body
	}
	if consent != "" {
		out = spliceHeadStart(out, consent) // first in <head>: the Consent Mode defaults precede every other script
	}
	if !editor && !c.theme.NoPrefetch && !bytes.Contains(out, []byte(`type="speculationrules"`)) {
		out = spliceHead(out, speculationRules())
	}
	out = plainHeadRefs(out) // "I'm", not "I&#39;m", for scrapers that show the raw <title> and og:title
	out = markPreviewChanges(out, v)
	out = markDraftBanner(out, v)
	if !framed && !v.Site.EmailPlain { // access notices are public, so they are protected too
		out = protectEmails(out) // last: later steps must not add literal addresses
	}
	_, err = w.Write(out)
	return err
}

// dropScriptSrc returns tags without the external script tags, as a new slice
// (the head view may be shared).
func dropScriptSrc(tags []extTag) []extTag {
	out := make([]extTag, 0, len(tags))
	for _, t := range tags {
		if t.Kind != "script-src" {
			out = append(out, t)
		}
	}
	return out
}

// hlrich highlights code blocks in rich text for theme templates. A
// template.HTML value is already trusted and only highlighted; a string is
// sanitised first; anything else gives "".
func hlrich(v any) template.HTML {
	switch s := v.(type) {
	case template.HTML:
		return template.HTML(highlightRichCode(string(s))) // #nosec G203 -- trusted input, only escaped text added
	case string:
		return template.HTML(highlightRichCode(entity.SanitizeRichText(s))) // #nosec G203 -- sanitised, only escaped text added
	}
	return ""
}

// entryBody is the entry body for the layout: sanitised, split at the cut
// marker, shortcodes expanded on each piece. Without EntryAccess, or for a
// public entry, the marker is just removed. For a gated entry a granted reader
// gets the part after the cut inside <div class="hm-gated">; any other reader
// gets nothing after the cut (the server already swapped in the teaser) and the
// access provider's gate section at the cut. A gate type with no definition
// renders nothing.
func (e *Engine) entryBody(c *compiled, tmpl *template.Template, v *PageView, settings map[string]any) template.HTML {
	html := entity.SanitizeRichText(strVal(v.Attrs["content"]))
	if c.theme.HighlightCode {
		html = highlightRichCode(html)
	}
	a := v.EntryAccess
	if a == nil || !a.Gated {
		if entity.CountCuts(html) == 0 {
			return expandShortcodes(html, v)
		}
		before, after, _ := entity.SplitAtCut(html)
		return expandShortcodes(before+after, v)
	}
	before, after, cut := entity.SplitAtCut(html)
	if a.Granted {
		if !cut {
			return expandShortcodes(before, v)
		}
		return expandShortcodes(before, v) + `<div class="hm-gated">` + expandShortcodes(after, v) + `</div>` // #nosec G203 -- constant markup around sanitised pieces
	}
	return expandShortcodes(before, v) + e.gateMarkup(c, tmpl, v, settings, a)
}

// gateMarkup renders the access provider's gate section for a reader who is
// not granted the full body ("" when there is no gate type, no definition, or
// the section fails).
func (e *Engine) gateMarkup(c *compiled, tmpl *template.Template, v *PageView, settings map[string]any, a *EntryAccessView) template.HTML {
	if a.GateType == "" {
		return ""
	}
	p, ok := prepareBlock(c, v, Section{ID: "entry-gate", Type: a.GateType, Content: a.GateContent}, v.Canvas, settings)
	if !ok || p.Comment != "" {
		return ""
	}
	var buf bytes.Buffer
	if err := execDispatch(tmpl, &buf, p); err != nil {
		e.log.ErrorContext(v.Ctx, "render: entry gate section failed", "type", a.GateType, "error", err)
		return ""
	}
	return template.HTML(buf.String()) // #nosec G203 -- rendered by an html/template section
}

// finishBlock completes a prepared section with the page-level context its
// template reads: entity links resolved, form/submit state, theme settings.
func finishBlock(p *preparedSection, v *PageView, settings map[string]any, strs map[string]string) {
	p.Content, _ = rewriteLinksIn(p.Content, v.EntityLinks).(map[string]any)
	p.Page = sectionPage{Forms: v.Forms, Path: v.Path, Submitted: v.Submitted, FormError: v.FormError, PageNum: v.PageNum, Params: v.Params, Strings: strs, Localizer: v.Localizer, Links: v.LocaleLinks(), Site: &v.Site, Kind: pageKind(v)}
	p.Settings = settings
}

// prepareBlock prepares one section outside a page render (a component node).
// ok is false when the section renders nothing (hidden, blank content).
func prepareBlock(c *compiled, v *PageView, s Section, canvas bool, settings map[string]any) (p preparedSection, ok bool) {
	s.IsVisible = nil
	v.Site.Dir = siteDir(v.Site.Language)
	out := prepareSectionsFor(c.theme, []Section{s}, canvas, v)
	if len(out) == 0 {
		return p, false
	}
	p = out[0]
	if v.strs == nil { // outside a page render (editor canvas): resolve once per view
		v.strs = resolveStrings(c.theme.Strings, v.StringOverrides)
	}
	finishBlock(&p, v, settings, v.strs)
	return p, true
}

// safeExecute is ExecuteTemplate that turns a template panic into an error, so
// one section cannot take the process down.
// Callers run inside a range funnel (see enterRangeFunnel): plugin ranges bind
// their budget to it.
func safeExecute(w io.Writer, t *template.Template, name string, data any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("template panic: %v", r)
		}
	}()
	return t.ExecuteTemplate(w, name, data)
}

// SectionFailedMarker prefixes the HTML comment a failed section degrades to.
// Callers use it to avoid caching a degraded page.
const SectionFailedMarker = "<!-- section render failed"

// isolateSections trial-renders every section so one that fails (malformed
// stored content) degrades to an HTML comment instead of failing the page.
func (e *Engine) isolateSections(ctx context.Context, t *template.Template, blocks []preparedSection) {
	if ctx == nil {
		ctx = context.Background()
	}
	for i := range blocks {
		if blocks[i].Comment != "" {
			continue
		}
		if err := safeExecute(io.Discard, t, "section", blocks[i]); err != nil {
			e.log.ErrorContext(ctx, "render: section failed, rendered empty", "type", blocks[i].Type, "id", blocks[i].ID, "error", err)
			blocks[i].Comment = "section render failed: " + commentSafe(blocks[i].Type)
		}
	}
}

// pageKind is v.Kind, or KindSingle for an entity page (EntityID set) and
// KindPage otherwise when v.Kind is empty.
func pageKind(v *PageView) string {
	if v.Kind != "" {
		return v.Kind
	}
	if v.EntityID != "" {
		return KindSingle
	}
	return KindPage
}

// RenderPage renders the layout the template hierarchy picks for v (see
// layoutCandidates). A view with no Kind is a single page when it has an
// entity (v.EntityID set) and a plain page otherwise.
//
// The homepage the owner chose (v.ChosenHome) is shown at "/" whatever the
// theme: when the theme's home layout leaves that page out (a blog theme that
// lists the latest posts there), the page renders like any other page instead,
// as WordPress does for "Your homepage displays: A static page".
func (e *Engine) RenderPage(w io.Writer, v *PageView) error {
	c := e.current()
	kind := pageKind(v)
	if kind == KindHome && v.ChosenHome && hasPageContent(v) && !e.homeShowsPage(c, v) {
		kind, v.Kind = KindSingle, KindSingle
	}
	key := v.SchemaSlug
	if kind == KindTaxonomy && v.Term != nil {
		key = v.Term.Kind
	}
	return e.executeWith(c, w, layoutCandidates(kind, key), v, http.StatusOK)
}

// hasPageContent reports whether the page of v has a body or sections to show.
func hasPageContent(v *PageView) bool {
	if v.Doc != nil && len(v.Doc.Nodes) > 0 || len(v.Sections) > 0 {
		return true
	}
	return strings.TrimSpace(strVal(v.Attrs["content"])) != ""
}

// homeShowsPage reports whether the home layout of c shows the page it is
// given: whether the output of its content block changes when the page has a
// body, or a section. A home layout that lists posts in place of the page does
// not; one that prints the page (the default theme's, or one that does so only
// when a theme setting says) does. A layout that fails, or whose output differs
// between two runs for another reason, counts as showing the page, so the
// theme's home layout is kept. The answer is kept per theme version (c) and
// theme settings.
func (e *Engine) homeShowsPage(c *compiled, v *PageView) bool {
	settings := e.settings.Load()
	if got, ok := c.homeShows.Load(settings); ok {
		return got.(bool)
	}
	shows := e.probeHome(c, v, *settings)
	c.homeShows.Store(settings, shows)
	return shows
}

// homeProbe is the body and section the probe gives the page.
const homeProbe = "hm-home-probe"

func (e *Engine) probeHome(c *compiled, v *PageView, settings map[string]any) bool {
	var key layoutKey
	found := false
	for layer := 0; layer < c.layers && !found; layer++ {
		for _, name := range layoutCandidates(KindHome, "") {
			if _, ok := c.layouts[layoutKey{layer, name}]; ok {
				key, found = layoutKey{layer, name}, true
				break
			}
		}
	}
	if !found || key.name != "home" {
		return true // the page layout prints the page
	}
	le, _, err := c.layout(key)
	if err != nil || le == nil {
		return true
	}
	f := enterRangeFunnel()
	defer f.exit()
	strs := resolveStrings(c.theme.Strings, v.StringOverrides)
	run := func(body template.HTML, blocks []preparedSection) (string, bool) {
		f.reset()
		pv := *v
		pv.strs, pv.anchors = strs, newAnchorSet()
		d := &pageData{PageView: pv, Settings: settings, Strings: strs, Body: body, Blocks: blocks}
		if d.Related == nil {
			d.Related = func(int) []RelatedItem { return nil }
		}
		if d.Series == nil {
			d.Series = func() *SeriesView { return nil }
		}
		if d.PostsByAuthor == nil {
			d.PostsByAuthor = func(_, page int) PostsPage { return PostsPage{Page: max(page, 1), Pages: 1} }
		}
		if d.PageNum < 1 {
			d.PageNum = 1
		}
		var buf bytes.Buffer
		if err := safeExecute(&buf, le.tmpl, "content", d); err != nil {
			return "", false
		}
		return buf.String(), true
	}
	none, ok := run("", nil)
	if !ok {
		return true
	}
	if out, ok := run(template.HTML("<p>"+homeProbe+"</p>"), nil); !ok || out != none { // #nosec G203 -- constant markup
		return true
	}
	block := preparedSection{Section: Section{ID: homeProbe, Type: homeProbe}, Comment: nativeSentinel, Native: template.HTML("<div>" + homeProbe + "</div>"), Settings: settings} // #nosec G203 -- constant markup
	if out, ok := run("", []preparedSection{block}); !ok || out != none {
		return true
	}
	return false
}

// RenderNotFound renders layouts/404.html (noindex, no sections).
func (e *Engine) RenderNotFound(w io.Writer, v *PageView) error {
	nv := *v
	nv.Sections, nv.Doc = nil, nil
	nv.Kind = KindNotFound
	nv.Site.ContactFloat = ContactFloat{}
	nv.Page.NoIndex, nv.Page.RobotsRaw = true, ""
	if nv.Page.Title == "" {
		nv.Page.Title = localizerOf(&nv).T(idPageNotFound)
	}
	err := e.execute(w, []string{"404"}, &nv, http.StatusNotFound)
	// A loop in a theme part caps the cache age on the copy; hand it back.
	if nv.MaxCacheAge > 0 && (v.MaxCacheAge <= 0 || nv.MaxCacheAge < v.MaxCacheAge) {
		v.MaxCacheAge = nv.MaxCacheAge
	}
	return err
}

// RenderAccess renders layouts/coming-soon.html (noindex, no sections) for a
// site access notice: coming soon, maintenance or the password form. It runs
// no plugin, tracking or page scripts. v.Access must be set.
func (e *Engine) RenderAccess(w io.Writer, v *PageView, status int) error {
	nv := *v
	nv.Sections, nv.Doc = nil, nil
	nv.Kind = KindPage
	nv.Page.NoIndex, nv.Page.RobotsRaw = true, ""
	// The notice stands in for a site the visitor may not see: no menus, header
	// button, social links, feeds or theme parts that could list its content.
	nv.NoParts = true
	nv.Site.ContactFloat = ContactFloat{}
	nv.Site.Nav, nv.Site.FooterNav, nv.Site.SocialLinks = nil, nil, nil
	nv.Site.HeaderCTA, nv.Site.Feeds = nil, nil
	if nv.Access == nil {
		nv.Access = &AccessView{}
	}
	if nv.Page.Title == "" {
		nv.Page.Title = nv.Site.Name
	}
	return e.execute(w, []string{"coming-soon"}, &nv, status)
}

// RenderError renders layouts/error.html for an HTTP error status.
func (e *Engine) RenderError(w io.Writer, v *PageView, status int) error {
	nv := *v
	nv.Sections, nv.Doc = nil, nil // a failing component must not render again on the error page
	nv.Site.ContactFloat = ContactFloat{}
	nv.Page.NoIndex, nv.Page.RobotsRaw = true, ""
	if nv.Page.Title == "" {
		nv.Page.Title = http.StatusText(status)
	}
	return e.execute(w, []string{"error"}, &nv, status)
}

// SectionInfo describes one section type for the admin schema form.
type SectionInfo struct {
	Type        string         `json:"type"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Schema      jsontext.Value `json:"schema,omitzero"`
}

// ThemeInfo is the GET /api/v1/render/theme payload.
type ThemeInfo struct {
	Name           string         `json:"name"`
	Version        string         `json:"version"`
	Sections       []SectionInfo  `json:"sections"`
	SettingsSchema jsontext.Value `json:"settings_schema,omitzero"`
}

// ThemeInfo returns the theme name, content-hash version and the schema of
// every section type, sorted by type.
func (e *Engine) ThemeInfo() ThemeInfo {
	c := e.current()
	info := ThemeInfo{Name: c.theme.Name, Version: c.version, SettingsSchema: c.theme.Settings, Sections: []SectionInfo{}}
	for typ, def := range c.theme.Sections {
		title := def.Meta.Title
		if title == "" {
			title = typ
		}
		info.Sections = append(info.Sections, SectionInfo{Type: typ, Title: title, Description: def.Meta.Description, Schema: def.Schema})
	}
	sort.Slice(info.Sections, func(i, j int) bool { return info.Sections[i].Type < info.Sections[j].Type })
	return info
}

// BuilderTokens reports whether the live theme opted in to the site design
// tokens (theme.json builder.tokens).
func (e *Engine) BuilderTokens() bool { return e.current().theme.BuilderTokens }

// StrictScripts reports whether the live theme opted in to the public policy
// without inline scripts (theme.json csp.strictScripts).
func (e *Engine) StrictScripts() bool { return e.current().theme.StrictScripts }

// ThemeCSPHosts are the origins the live theme adds to style-src and font-src
// (theme.json csp.styleHosts / csp.fontHosts); nil when none. Callers must not
// modify them.
func (e *Engine) ThemeCSPHosts() (style, font []string) {
	t := e.current().theme
	return t.StyleHosts, t.FontHosts
}

// Prefetch reports whether the live theme keeps the public link prefetch
// rules (theme.json prefetch, on unless set to false).
func (e *Engine) Prefetch() bool { return !e.current().theme.NoPrefetch }

// BuilderParts lists the layout slots the live theme opted in to render
// builder parts for (theme.json builder.parts), in display order.
func (e *Engine) BuilderParts() []string {
	var out []string
	for _, slot := range builder.PartSlots() {
		if e.current().theme.BuilderParts[slot] {
			out = append(out, slot)
		}
	}
	return out
}

// MenuDecl is what the live theme declares for menu items (theme.json
// "menu"); the zero value when it declares nothing.
func (e *Engine) MenuDecl() MenuDecl { return e.current().theme.Menu }

// MenuLocations are the menu locations the live theme declares (theme.json
// "menus"); nil when it declares none.
func (e *Engine) MenuLocations() []menu.DeclLocation { return e.current().theme.MenuLocations }

// Version is the content hash of the effective theme files; it keys the HTML cache.
func (e *Engine) Version() string { return e.current().version }

// OverrideAssets lets pick return another handler for a request's theme
// assets (nil from pick: serve the engine's own). Used by the theme preview.
func (e *Engine) OverrideAssets(pick func(*http.Request) http.Handler) { e.assetOverride.Store(&pick) }

// AssetHandler serves /theme/assets/* for the current theme version.
func (e *Engine) AssetHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f := e.assetOverride.Load(); f != nil {
			if h := (*f)(r); h != nil {
				h.ServeHTTP(w, r)
				return
			}
		}
		e.current().assets.ServeHTTP(w, r)
	})
}

// requestCtx is the view's request context, or Background for views built
// outside a request.
func requestCtx(v *PageView) context.Context {
	if v.Ctx != nil {
		return v.Ctx
	}
	return context.Background()
}

// headView builds the head of v with the engine's plugin filters.
func (e *Engine) headView(v *PageView) headView {
	return buildHeadViewWith(requestCtx(v), v, e.opts.HeadFilter, e.opts.SiteGraphFilter)
}
