package entity

import (
	"bytes"
	"encoding/json/jsontext"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"

	"hatamoto.dev/core/internal/jsonx"
)

// EmbedHostsEnv names the environment variable that lists the hosts an iframe
// may embed (comma-separated host names, no scheme or port).
const EmbedHostsEnv = "HATAMOTO_EMBED_HOSTS"

// defaultEmbedPaths gives the stock hosts the one path prefix their player
// lives under, for hosts named in HATAMOTO_EMBED_HOSTS. A host that is not
// here may be embedded at any path.
var defaultEmbedPaths = map[string]string{
	"www.youtube.com":          "/embed/",
	"youtube.com":              "/embed/",
	"www.youtube-nocookie.com": "/embed/",
	"youtube-nocookie.com":     "/embed/",
	"player.vimeo.com":         "/video/",
}

// embedHostRE is a plausible DNS name with at least one dot. Anything else
// (a scheme, a port, a path, a wildcard, userinfo) is not a host.
var embedHostRE = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
})

// compileEmbedRE builds the iframe src allowlist from the enabled providers
// and the value of HATAMOTO_EMBED_HOSTS. Each provider contributes its player
// template; the legacy aliases keep stored YouTube iframes valid. The env
// hosts are added on top (a stock host under its player path, any other host
// at any path). The result matches only https URLs whose host is listed
// exactly (the host is followed by "/", so userinfo, a port or a look-alike
// suffix never matches). Alternatives are sorted so the pattern is stable.
// With nothing allowed the result never matches, so every iframe is stripped.
func compileEmbedRE(providers []EmbedProvider, env string) *regexp.Regexp {
	re, err := tryCompileEmbedRE(providers, env)
	if err != nil {
		slog.Warn("embed providers: allowlist did not compile, embeds are off", "err", err)
		return regexp.MustCompile(`[^\s\S]`)
	}
	return re
}

// tryCompileEmbedRE is compileEmbedRE that reports a pattern that does not
// compile instead of panicking (a stored template can come from any process).
func tryCompileEmbedRE(providers []EmbedProvider, env string) (*regexp.Regexp, error) {
	set := map[string]struct{}{}
	for _, p := range providers {
		if !p.Enabled {
			continue
		}
		pat := playerPattern(p.Player)
		if pat == "" {
			continue
		}
		set[pat] = struct{}{}
		if u, err := url.Parse(strings.TrimSpace(p.Player)); err == nil {
			for _, alias := range embedHostAliases[strings.ToLower(u.Host)] {
				set[regexp.QuoteMeta(alias+"/embed/")] = struct{}{}
			}
		}
	}
	for h := range strings.SplitSeq(env, ",") {
		h = strings.ToLower(strings.TrimSpace(h))
		switch {
		case h == "":
		case !embedHostRE().MatchString(h):
			slog.Warn("ignoring invalid host in "+EmbedHostsEnv, "host", h)
		default:
			path := defaultEmbedPaths[h]
			if path == "" {
				path = "/"
			}
			set[regexp.QuoteMeta(h+path)] = struct{}{}
		}
	}
	if len(set) == 0 {
		return regexp.MustCompile(`[^\s\S]`), nil
	}
	alts := slices.Sorted(maps.Keys(set))
	return regexp.Compile(`^https://(` + strings.Join(alts, "|") + `)`)
}

// embedState is one consistent set of allowlist, policies and providers. It is
// replaced as a whole, never edited: a live bluemonday policy is not safe to
// change while requests use it.
type embedState struct {
	re        *regexp.Regexp
	rich, sec *bluemonday.Policy
	providers []EmbedProvider
}

var embedCur atomic.Pointer[embedState]

func currentEmbed() *embedState {
	if s := embedCur.Load(); s != nil {
		return s
	}
	st, _ := buildEmbedState(DefaultEmbedProviders())
	embedCur.CompareAndSwap(nil, st)
	return embedCur.Load()
}

func buildEmbedState(ps []EmbedProvider) (*embedState, error) {
	re, err := tryCompileEmbedRE(ps, os.Getenv(EmbedHostsEnv))
	if err != nil {
		re = regexp.MustCompile(`[^\s\S]`) // only reached for the defaults, which compile
	}
	return &embedState{re: re, rich: newRichTextPolicy(re), sec: newHTMLSectionPolicy(re), providers: slices.Clone(ps)}, err
}

// SetEmbedProviders swaps the embed allowlist and both policies without a
// restart. When the compiled pattern is unchanged the policies are kept and
// only the provider list is replaced. A list whose allowlist does not compile
// is refused: the previous state stays and a warning is logged.
func SetEmbedProviders(ps []EmbedProvider) {
	cur := currentEmbed()
	next, err := buildEmbedState(ps)
	if err != nil {
		slog.Warn("embed providers: list refused, keeping the previous one", "err", err)
		return
	}
	if next.re.String() == cur.re.String() {
		next.re, next.rich, next.sec = cur.re, cur.rich, cur.sec
	}
	embedCur.Store(next)
}

// EmbedProviders returns a copy of the current list, enabled and disabled.
func EmbedProviders() []EmbedProvider {
	return slices.Clone(currentEmbed().providers)
}

// IframeSrcAllowed reports whether src is an iframe source the sanitiser
// policies keep.
func IframeSrcAllowed(src string) bool {
	return currentEmbed().re.MatchString(strings.TrimSpace(src))
}

// Long-form block ids: footnote markers and notes on links and list items.
// Headings and plain wrappers also keep an anchor, the target of an in-page
// link or a table of contents: letters and digits of any script, no spaces.
var (
	footnoteIDRE   = regexp.MustCompile(`^fn(ref)?-\d{1,4}$`)
	audioControlRE = regexp.MustCompile(`^(controls)?$`)
	audioPreloadRE = regexp.MustCompile(`^(none|metadata|auto)$`)
)

// newRichTextPolicy builds the bluemonday policy that is the server boundary
// for rich text: a fixed tag set, a `style` attribute that keeps only a
// literal text or background colour, and iframe `src` restricted to the embed
// host allowlist. It is applied at the write boundary so malicious HTML never
// reaches storage even if it bypassed the client.
func newRichTextPolicy(iframeSrc *regexp.Regexp) *bluemonday.Policy {
	p := bluemonday.NewPolicy()

	p.AllowElements(
		"h1", "h2", "h3", "h4", "h5", "h6",
		"p", "br", "hr", "div", "span",
		"ul", "ol", "li",
		"strong", "em", "b", "i", "u", "s",
		"blockquote", "code", "pre",
		"figure", "figcaption",
		"details", "summary",
	)
	p.AllowAttrs("open").OnElements("details")
	p.AllowLists()
	p.AllowTables()

	// Long-form blocks: footnote markers, footnote ids, the audio player.
	p.AllowElements("sup", "audio")
	p.AllowAttrs("id").Matching(footnoteIDRE).OnElements("a", "li")
	p.AllowAttrs("id").Matching(anchorIDRE()).OnElements("h1", "h2", "h3", "h4", "h5", "h6", "div", "span", "figure", "table")
	p.AllowAttrs("controls").Matching(audioControlRE).OnElements("audio")
	p.AllowAttrs("preload").Matching(audioPreloadRE).OnElements("audio")
	p.AllowAttrs("src").OnElements("audio")

	// Fact embeds: an empty span naming an entry and a field; the renderer fills in the value.
	p.AllowAttrs(FactEntryAttr).Matching(factEntryRE).OnElements("span")
	p.AllowAttrs(FactFieldAttr).Matching(factFieldRE).OnElements("span")

	// class is used throughout (prose, entity-link, embed wrappers).
	p.AllowAttrs("class").Globally()

	// A colour picked with a custom picker (WordPress's block editor and the
	// classic editor write style="background-color:#f4ead8;color:#2f4a3a").
	// Only these two properties with a literal colour are kept; every other
	// declaration of a style attribute is dropped, and an attribute left with
	// none goes too.
	p.AllowStyles("color", "background-color").Matching(richColourRE()).Globally()

	// Links. Relative (internal) and standard schemes only; no javascript:.
	p.AllowAttrs("href", "target", "rel", "title").OnElements("a")
	// v2 linker bridge attributes.
	p.AllowAttrs("data-entity-id", "data-target-slug", "data-target-schema").OnElements("a")

	// Images.
	p.AllowAttrs("src", "alt", "title", "width", "height", "loading").OnElements("img")

	// Iframes: only srcs of an enabled embed provider survive.
	p.AllowAttrs("src").Matching(iframeSrc).OnElements("iframe")
	p.AllowAttrs("width", "height", "frameborder", "allow", "allowfullscreen", "loading", "title").OnElements("iframe")

	// Include tel:/sms: so phone links in editor content survive the save.
	p.AllowURLSchemes("http", "https", "mailto", "tel", "sms")
	p.AllowRelativeURLs(true)
	p.RequireNoFollowOnLinks(false)

	return p
}

// anchorIDRE is built on first use. The bounded repeat of a Unicode class is
// what makes it big: Go keeps a second, "one-pass" copy of the program for a
// pattern that has a single way to match, and for this class that copy was
// about 3 MiB. The last character is therefore a separate optional class: the
// two repeats can both take the same character, so the pattern is not one-pass
// and only the small program is kept. It accepts the same strings as
// ^[\p{L}\p{N}][\p{L}\p{M}\p{N}_.:-]{0,127}$ (TestAnchorIDPattern).
var anchorIDRE = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{M}\p{N}_.:-]{0,126}[\p{L}\p{M}\p{N}_.:-]?$`)
})

// richColourRE matches the colour values rich text keeps in a style attribute
// (bluemonday lower-cases the value first): #rgb, #rgba, #rrggbb, #rrggbbaa,
// and rgb(), rgba(), hsl() and hsla() with plain numbers, in comma or space
// syntax. No names, var(), url() or any other function.
var richColourRE = sync.OnceValue(func() *regexp.Regexp {
	n := `\d{1,3}(?:\.\d{1,4})?%?`
	h := `\d{1,3}(?:\.\d{1,4})?(?:deg)?`
	a := `(?:0|1|0?\.\d{1,4}|\d{1,3}%)`
	return regexp.MustCompile(`^(?:#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})` +
		`|rgba?\(\s*` + n + `\s*,\s*` + n + `\s*,\s*` + n + `\s*(?:,\s*` + a + `\s*)?\)` +
		`|rgba?\(\s*` + n + `\s+` + n + `\s+` + n + `\s*(?:/\s*` + a + `\s*)?\)` +
		`|hsla?\(\s*` + h + `\s*,\s*` + n + `\s*,\s*` + n + `\s*(?:,\s*` + a + `\s*)?\)` +
		`|hsla?\(\s*` + h + `\s+` + n + `\s+` + n + `\s*(?:/\s*` + a + `\s*)?\))$`)
})

// AnchorID reports whether the rich-text sanitiser keeps id as an anchor.
func AnchorID(id string) bool { return anchorIDRE().MatchString(id) }

var (
	inlinePolicy     *bluemonday.Policy
	inlinePolicyOnce sync.Once
)

// newInlinePolicy builds the profile of the heading/text `html` prop: inline
// marks and links only. rel is never taken from input (SanitizeInlineHTML
// regenerates it), and there is no class, style, id or event handler.
func newInlinePolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("strong", "em", "b", "i", "u", "s", "code", "br", "a")
	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.AllowURLSchemes("http", "https", "mailto", "tel", "sms")
	p.AllowRelativeURLs(true)
	p.RequireParseableURLs(true)
	p.RequireNoFollowOnLinks(false)
	return p
}

func inlineText() *bluemonday.Policy {
	inlinePolicyOnce.Do(func() { inlinePolicy = newInlinePolicy() })
	return inlinePolicy
}

// styleBackstop is the regexp handed to bluemonday (which only accepts a
// positive regexp): no CSS escapes and no tag breakouts. The real policy is
// styleAllowed, applied by dropUnsafeStyles before bluemonday runs.
var styleBackstop = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[^\\<>]*$`) })

var (
	styleDeniedRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)expression\s*\(|javascript:|vbscript:|@import|-moz-binding|(?:^|[;{\s])behavior\s*:`)
	})
	styleURLRe    = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)url\(`) })
	styleURLArgRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)^url\(\s*(?:"([^"]*)"|'([^']*)'|([^"'()\s]*))\s*\)`)
	})
	styleSchemeRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.\-]*:`) })
	styleDataRe   = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)^data:image/(?:png|jpe?g|gif|webp)[;,]`) })
)

// styleAllowed is the inline-`style` policy for html sections (denylist; the
// frontend isSafeStyle in lib/sanitize.ts implements the same rules and both
// are checked against testdata/style-cases.json). Any CSS function is fine
// except the dangerous ones. Rejected: backslashes (CSS escapes), angle
// brackets, expression(), javascript:, vbscript:, @import, -moz-binding, a
// `behavior:` property, and url() whose target is not http(s), root-relative,
// relative or a raster data:image (png/jpeg/gif/webp; svg+xml is excluded).
func styleAllowed(v string) bool {
	if !styleBackstop().MatchString(v) || styleDeniedRe().MatchString(v) {
		return false
	}
	rest := v
	for {
		loc := styleURLRe().FindStringIndex(rest)
		if loc == nil {
			return true
		}
		m := styleURLArgRe().FindStringSubmatch(rest[loc[0]:])
		if m == nil {
			return false
		}
		if !styleURLTargetAllowed(m[1] + m[2] + m[3]) {
			return false
		}
		rest = rest[loc[0]+len(m[0]):]
	}
}

func styleURLTargetAllowed(t string) bool {
	t = strings.TrimSpace(t)
	for _, r := range t {
		if r < 0x20 || r == 0x7f { // browsers strip tabs/newlines inside URLs
			return false
		}
	}
	lower := strings.ToLower(t)
	switch {
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"), strings.HasPrefix(t, "/"):
		return true
	case styleDataRe().MatchString(t):
		return true
	}
	return !styleSchemeRe().MatchString(t)
}

// dropUnsafeStyles removes every style attribute that fails styleAllowed,
// leaving all other bytes untouched (token-level rewrite, no tree rebuild).
// bluemonday drops a whole attribute on mismatch but cannot express a denylist.
func dropUnsafeStyles(src string) string {
	if !strings.Contains(strings.ToLower(src), "style") {
		return src
	}
	var out strings.Builder
	z := html.NewTokenizer(strings.NewReader(src))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return out.String()
		}
		raw := string(z.Raw())
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			out.WriteString(raw)
			continue
		}
		tok := z.Token()
		kept := tok.Attr[:0:0]
		for _, a := range tok.Attr {
			if strings.EqualFold(a.Key, "style") && !styleAllowed(a.Val) {
				continue
			}
			kept = append(kept, a)
		}
		if len(kept) == len(tok.Attr) {
			out.WriteString(raw)
			continue
		}
		tok.Attr = kept
		out.WriteString(tok.String())
	}
}

// newHTMLSectionPolicy is the rich policy for page_sections[type=html]
// content.body: semantic containers, details/summary, buttons, inline SVG, id/role/style,
// data-* and a fixed set of aria-* attributes. Never script, style blocks,
// forms, event handlers or javascript: URLs. (bluemonday has no attribute-name
// wildcard, so aria-* is an explicit list.)
func newHTMLSectionPolicy(iframeSrc *regexp.Regexp) *bluemonday.Policy {
	p := bluemonday.NewPolicy()

	p.AllowElements(
		"h1", "h2", "h3", "h4", "h5", "h6",
		"p", "br", "hr", "div", "span",
		"strong", "em", "b", "i", "u", "s",
		"blockquote", "code", "pre",
		"figure", "figcaption",
		"section", "aside", "article", "header", "footer", "nav",
		"details", "summary", "button",
		"small", "sup", "sub", "mark", "time",
		"svg", "g", "path", "circle", "rect", "line", "polyline", "polygon", "defs",
	)
	p.AllowLists()
	p.AllowTables()
	p.AllowDataAttributes()

	p.AllowAttrs("class", "id", "role").Globally()
	p.AllowAttrs("style").Matching(styleBackstop()).Globally()
	p.AllowAttrs(
		"aria-label", "aria-labelledby", "aria-describedby", "aria-hidden", "aria-expanded",
		"aria-controls", "aria-current", "aria-live", "aria-haspopup", "aria-selected",
		"aria-pressed", "aria-checked", "aria-disabled", "aria-level", "aria-valuenow",
		"aria-valuemin", "aria-valuemax", "aria-atomic", "aria-busy", "aria-modal",
	).Globally()

	p.AllowAttrs("type").Matching(regexp.MustCompile(`^(button|submit|reset)$`)).OnElements("button")
	p.AllowAttrs("open").OnElements("details")
	p.AllowAttrs("datetime").OnElements("time")

	p.AllowAttrs("href", "target", "rel", "title").OnElements("a")
	p.AllowAttrs("src", "alt", "title", "width", "height", "loading").OnElements("img")
	p.AllowAttrs("src").Matching(iframeSrc).OnElements("iframe")
	p.AllowElements("iframe")
	p.AllowAttrs("width", "height", "frameborder", "allow", "allowfullscreen", "loading", "title").OnElements("iframe")

	svgEls := []string{"svg", "g", "path", "circle", "rect", "line", "polyline", "polygon", "defs"}
	p.AllowAttrs(
		"viewBox", "xmlns", "width", "height", "d", "fill", "stroke", "stroke-width",
		"stroke-linecap", "stroke-linejoin", "cx", "cy", "r", "x", "y", "x1", "y1", "x2", "y2",
		"points", "transform", "fill-rule", "clip-rule",
	).OnElements(svgEls...)

	p.AllowURLSchemes("http", "https", "mailto", "tel", "sms")
	p.AllowRelativeURLs(true)
	p.RequireNoFollowOnLinks(false)

	return p
}

// sanitizeHTMLBody applies the html-section policy to one content.body.
func sanitizeHTMLBody(body string) string {
	return htmlSection().Sanitize(dropUnsafeStyles(body))
}

func htmlSection() *bluemonday.Policy { return currentEmbed().sec }

func richText() *bluemonday.Policy { return currentEmbed().rich }

// maxSanitizeDepth bounds recursion into attribute JSON. Anything deeper is
// left as-is (pathological nesting, not real editor content).
const maxSanitizeDepth = 64

// sanitizeAttributes sanitizes every rich-text `content` string inside an
// attributes blob (create path: all input is new). See sanitizeAttributesAgainst.
func sanitizeAttributes(raw jsontext.Value) (jsontext.Value, error) {
	return sanitizeAttributesAgainst(raw, nil)
}

// SanitizeAttributesAgainst is the exported form of sanitizeAttributesAgainst
// for write paths outside this package (the render tests use it).
func SanitizeAttributesAgainst(raw, stored jsontext.Value) (jsontext.Value, error) {
	return sanitizeAttributesAgainst(raw, stored)
}

// sanitizeAttributesAgainst sanitizes the rich-text `content` strings and
// html-section bodies of raw that differ from the stored blob at the same JSON
// path (sections: matched by `id`, else by index). Values equal to the stored
// ones were accepted when they were written and are left alone, so an
// unchanged save never rewrites legacy content; new or changed input is always
// sanitized. A nil/empty stored blob sanitizes everything.
//
// It decodes once, mutates in place (O(size), not O(depth*size)), and
// re-marshals only if something changed, so an unchanged blob returns
// byte-identical (no spurious entity version diff). Numbers are preserved
// exactly (jsonx.ExactNumbers).
func sanitizeAttributesAgainst(raw, stored jsontext.Value) (jsontext.Value, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return raw, nil
	}
	v, ok := decodeJSON(raw)
	if !ok {
		return raw, nil // malformed: leave to schema validation, don't corrupt
	}
	var old any
	if len(bytes.TrimSpace(stored)) > 0 {
		old, _ = decodeJSON(stored)
	}
	// page_doc is sanitised by SanitizeDocComponents against the stored doc and
	// sections (see normalizeDoc); a path walk here has no baseline for it.
	root, _ := v.(map[string]any)
	doc, hasDoc := root[keyDoc]
	delete(root, keyDoc)
	changed := false
	sanitizeValue(v, old, 0, &changed)
	sanitizeHTMLSections(v, old, &changed)
	sanitizeSchemaFields(v, old, &changed)
	if hasDoc {
		root[keyDoc] = doc
	}
	if !changed {
		return raw, nil
	}
	out, err := jsonx.Marshal(v, jsonx.HTMLSafe) // v1 escaped < > & here; kept so stored bytes do not change
	if err != nil {
		return raw, nil
	}
	return out, nil
}

func decodeJSON(raw []byte) (any, bool) {
	var v any
	// Duplicate names are accepted (last wins, as in jsonb): a decode failure
	// here would return the attributes unsanitised.
	if err := jsonx.Unmarshal(raw, &v, jsonx.ExactNumbersLoose); err != nil {
		return nil, false
	}
	return v, true
}

// sanitizeValue walks a decoded JSON value in place, sanitizing the string
// value of any key named "content" unless old (the stored value at the same
// path, nil when absent) holds the identical string. Maps/slices are
// reference types, so in-place mutation is visible to the caller.
func sanitizeValue(v, old any, depth int, changed *bool) {
	if depth > maxSanitizeDepth {
		return
	}
	switch t := v.(type) {
	case map[string]any:
		oldMap, _ := old.(map[string]any)
		for k, child := range t {
			if s, ok := child.(string); ok && k == "content" {
				if prev, same := oldMap[k].(string); same && prev == s {
					continue
				}
				if clean := richText().Sanitize(s); clean != s {
					t[k] = clean
					*changed = true
				}
				continue
			}
			sanitizeValue(child, oldMap[k], depth+1, changed)
		}
	case []any:
		// Array elements are never treated as content strings (avoids escaping a
		// plain-text string array that happens to sit under a "content" key).
		oldArr, _ := old.([]any)
		for i, child := range t {
			var oc any
			if i < len(oldArr) {
				oc = oldArr[i]
			}
			sanitizeValue(child, oc, depth+1, changed)
		}
	}
}

// htmlSectionAliasesEnv lists extra section types (comma separated) that are
// stored as html but not literally typed "html" (e.g. legacy types a plugin
// aliases to html on the frontend). Default empty. The backend has no view of
// the frontend alias registry, so this is its schema-independent equivalent.
const htmlSectionAliasesEnv = "HTML_SECTION_TYPE_ALIASES"

// isHTMLSectionType reports whether sections of this type carry html in
// content.body: "html" itself or a type listed in HTML_SECTION_TYPE_ALIASES.
func isHTMLSectionType(t string) bool {
	if t == "html" {
		return true
	}
	for a := range strings.SplitSeq(os.Getenv(htmlSectionAliasesEnv), ",") {
		if a = strings.TrimSpace(a); a != "" && a == t {
			return true
		}
	}
	return false
}

// sanitizeHTMLSections applies the rich html-section policy to
// content.body of every attributes.page_sections[] element whose type is
// "html" or listed in HTML_SECTION_TYPE_ALIASES. The generic walk above never
// touches `body` (only keys named "content"), so this is the only
// sanitisation those bodies get on save.
func sanitizeHTMLSections(v, old any, changed *bool) {
	root, ok := v.(map[string]any)
	if !ok {
		return
	}
	sections, ok := root["page_sections"].([]any)
	if !ok {
		return
	}
	var oldSections []any
	if oldRoot, ok := old.(map[string]any); ok {
		oldSections, _ = oldRoot["page_sections"].([]any)
	}
	for i, item := range sections {
		sec, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if typ, _ := sec["type"].(string); !isHTMLSectionType(typ) {
			continue
		}
		content, ok := sec["content"].(map[string]any)
		if !ok {
			continue
		}
		body, ok := content["body"].(string)
		if !ok {
			continue
		}
		if prev, same := storedSectionBody(oldSections, sec, i); same && prev == body {
			continue
		}
		if clean := sanitizeHTMLBody(body); clean != body {
			content["body"] = clean
			*changed = true
		}
	}
}

// storedSectionBody returns the stored html body of the section matching sec:
// the one with the same `id`, else the one at the same index. The match only
// counts when the stored section was itself an html-type section: bodies of
// other types are never sanitised on save, so they are no baseline for "unchanged".
func storedSectionBody(oldSections []any, sec map[string]any, index int) (string, bool) {
	match := matchStoredSection(oldSections, sec, index)
	if typ, _ := match["type"].(string); !isHTMLSectionType(typ) {
		return "", false
	}
	oc, _ := match["content"].(map[string]any)
	body, ok := oc["body"].(string)
	return body, ok
}

// matchStoredSection returns the stored section matching sec: the one with the
// same `id`, else the one at the same index (nil when none).
func matchStoredSection(oldSections []any, sec map[string]any, index int) map[string]any {
	if id, _ := sec["id"].(string); id != "" {
		for _, o := range oldSections {
			if om, ok := o.(map[string]any); ok && om["id"] == id {
				return om
			}
		}
	}
	if index < len(oldSections) {
		m, _ := oldSections[index].(map[string]any)
		return m
	}
	return nil
}
