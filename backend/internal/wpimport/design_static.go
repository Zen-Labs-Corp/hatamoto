package wpimport

import (
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/designprofile"
)

// Bounds for the static read: the input is capped before anything is parsed, so a
// hostile page costs time proportional to these, never more.
const (
	staticHTMLMax     = 2 << 20
	staticCSSMax      = 1 << 20
	staticStylesheets = 4
	staticRegionMax   = 256 << 10
	staticRuleMax     = 20000
	staticVarHops     = 3
	fontNameMax       = 60
)

var (
	styleBlockRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)<style\b([^>]*)>(.*?)</style>`) })
	coreStyleRe  = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`(?i)\bid\s*=\s*["'](?:classic-theme-styles|wp-block-library(?:-[a-z0-9-]+)?)-inline-css["']`)
	})
	imgTagRe      = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)<img\s+[^>]*>`) })
	classAttrRe   = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?is)\bclass\s*=\s*(?:"([^"]*)"|'([^']*)')`) })
	secondaryIDRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)\bid\s*=\s*["']secondary["']`) })
	themePathRe   = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`/wp-content/themes/([A-Za-z0-9_-]+)/`) })
	templateHdrRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?im)^\s*\*?\s*Template:\s*([A-Za-z0-9_-]+)`) })
	colorTokenRe  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)#[0-9a-f]{3,6}\b|rgba?\([^)]*\)`) })
	varCallRe     = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?i)^var\(\s*(--[a-z0-9_-]+)\s*(?:,\s*(.*))?\)$`) })
)

// designPresetNote starts the note that says gaps were filled from a known theme's defaults.
const designPresetNote = "some values come from the defaults of "

// StaticPage is what the homepage markup says about the look. It holds no values
// copied from the site beyond names and URLs.
type StaticPage struct {
	ThemeSlug, ThemeTemplate string
	// Stylesheets are the same-origin stylesheet URLs, theme styles first (at most 4).
	Stylesheets []string
	// Fonts are the families named by Google Fonts links.
	Fonts []designprofile.Font
	// Adobe is true when the page loads Adobe Fonts (Typekit).
	Adobe            bool
	LogoURL, IconURL string
	// InlineStyles are the bodies of the page's <style> blocks, in page order and
	// capped to staticCSSMax bytes together. Classic themes print their Customizer
	// colours there. The compatibility blocks of WordPress core are left out.
	InlineStyles []string

	// order lists the linked sheets (index into Stylesheets) and inline blocks (index
	// into InlineStyles) in document order, which is the order of the cascade.
	order []styleRef

	headerClasses, footerClasses []string
	diviNote                     string // the Divi Theme Builder layouts the page shows, as a report note
	sidebar                      bool
}

// styleRef points at one stylesheet of a page: a linked one (sheet >= 0, an index into
// Stylesheets) or an inline block (sheet < 0, inline indexes InlineStyles).
type styleRef struct{ sheet, inline int }

// ParseHomepage reads the homepage markup. base is the page's own URL: relative links
// are resolved against it and stylesheets of other origins are ignored.
func ParseHomepage(page []byte, base *url.URL) StaticPage {
	if len(page) > staticHTMLMax {
		page = page[:staticHTMLMax]
	}
	doc := string(page)
	var pg StaticPage
	if m := themePathRe().FindStringSubmatch(doc); m != nil {
		pg.ThemeSlug = strings.ToLower(m[1])
	}

	// Linked sheets and inline blocks, merged in document order.
	type found struct {
		pos           int
		url, body     string
		theme, inline bool
	}
	var items []found
	for _, loc := range linkTagRe().FindAllStringIndex(doc, -1) {
		a := attrsOf(doc[loc[0]:loc[1]])
		rel, href := strings.ToLower(a["rel"]), strings.TrimSpace(a["href"])
		if href == "" {
			continue
		}
		u := resolveRef(base, href)
		switch {
		case strings.Contains(rel, "stylesheet"):
			if u == nil {
				continue
			}
			switch strings.ToLower(u.Hostname()) {
			case "fonts.googleapis.com":
				pg.Fonts = append(pg.Fonts, googleFamilies(u)...)
			case "use.typekit.net":
				pg.Adobe = true
			default:
				if sameOrigin(u, base) {
					u.Fragment = ""
					items = append(items, found{pos: loc[0], url: u.String(), theme: themePathRe().MatchString(u.Path)})
				}
			}
		case strings.Contains(rel, "icon") && !strings.Contains(rel, "apple-touch"):
			if u != nil && pg.IconURL == "" {
				pg.IconURL = u.String()
			}
		}
	}
	left := staticCSSMax
	for _, m := range styleBlockRe().FindAllStringSubmatchIndex(doc, -1) {
		if left <= 0 {
			break
		}
		if coreStyleRe().MatchString(doc[m[2]:m[3]]) {
			continue
		}
		body := doc[m[4]:m[5]]
		if len(body) > left {
			body = body[:left]
		}
		left -= len(body)
		items = append(items, found{pos: m[0], body: body, inline: true})
	}
	slices.SortStableFunc(items, func(x, y found) int { return x.pos - y.pos })

	// Theme sheets are fetched first, so they survive the cap on linked sheets.
	var themeSheets, sheets []string
	for _, it := range items {
		switch {
		case it.inline:
		case it.theme:
			themeSheets = append(themeSheets, it.url)
		default:
			sheets = append(sheets, it.url)
		}
	}
	pg.Stylesheets = append(slices.Clone(themeSheets), sheets...)
	if len(pg.Stylesheets) > staticStylesheets {
		pg.Stylesheets = pg.Stylesheets[:staticStylesheets]
	}
	for _, it := range items {
		if it.inline {
			pg.order = append(pg.order, styleRef{sheet: -1, inline: len(pg.InlineStyles)})
			pg.InlineStyles = append(pg.InlineStyles, it.body)
		} else if i := slices.Index(pg.Stylesheets, it.url); i >= 0 {
			pg.order = append(pg.order, styleRef{sheet: i})
		}
	}
	if pg.ThemeSlug == "" && len(themeSheets) > 0 {
		if m := themePathRe().FindStringSubmatch(themeSheets[0]); m != nil {
			pg.ThemeSlug = strings.ToLower(m[1])
		}
	}

	for _, tag := range imgTagRe().FindAllString(doc, -1) {
		a := attrsOf(tag)
		if !strings.Contains(" "+strings.ToLower(a["class"])+" ", " custom-logo ") {
			continue
		}
		if u := resolveRef(base, a["src"]); u != nil {
			pg.LogoURL = u.String()
			break
		}
	}

	pg.diviNote = diviThemeBuilderNote(doc)
	lower := strings.ToLower(doc)
	header := region(doc, lower, strings.Index(lower, "<header"), "</header>")
	pg.headerClasses = classTokens(header)
	body := doc
	if i := strings.LastIndex(lower, "<footer"); i >= 0 {
		pg.footerClasses = classTokens(region(doc, lower, i, "</footer>"))
		body = doc[:i]
	}
	pg.sidebar = secondaryIDRe().MatchString(body)
	for _, c := range classTokens(body) {
		if strings.Contains(c, "sidebar") || strings.Contains(c, "widget-area") {
			pg.sidebar = true
			break
		}
	}
	return pg
}

func resolveRef(base *url.URL, ref string) *url.URL {
	u, err := url.Parse(strings.TrimSpace(ref))
	if err != nil || base == nil {
		return nil
	}
	u = base.ResolveReference(u)
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	return u
}

// googleFamilies reads the family names of a Google Fonts css or css2 link.
func googleFamilies(u *url.URL) []designprofile.Font {
	var out []designprofile.Font
	// url.Query drops pairs holding ';' (wght@400;700), so split the raw query by hand.
	for _, pair := range strings.Split(u.RawQuery, "&") {
		k, raw, _ := strings.Cut(pair, "=")
		v, err := url.QueryUnescape(raw)
		if k != "family" || err != nil {
			continue
		}
		for _, fam := range strings.Split(v, "|") {
			name, _, _ := strings.Cut(fam, ":")
			if name = strings.TrimSpace(name); name != "" && len(out) < 8 {
				out = append(out, designprofile.Font{Family: capRunes(name, fontNameMax), Provider: "google"})
			}
		}
	}
	return out
}

func capRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// region returns the markup from start to the closing tag (or the cap).
func region(doc, lower string, start int, closing string) string {
	if start < 0 {
		return ""
	}
	end := len(doc)
	if i := strings.Index(lower[start:], closing); i >= 0 {
		end = start + i
	}
	if end-start > staticRegionMax {
		end = start + staticRegionMax
	}
	return doc[start:end]
}

// classTokens returns the class attribute value of every element in markup, lower-cased.
func classTokens(markup string) []string {
	var out []string
	for _, m := range classAttrRe().FindAllStringSubmatch(markup, -1) {
		out = append(out, strings.ToLower(html.UnescapeString(m[1]+m[2])))
	}
	return out
}

// layoutUtilityPrefixes start the class names of generic layout utilities ("text-center",
// "items-center"), which say nothing about the header layout.
var layoutUtilityPrefixes = map[string]bool{"text": true, "items": true, "justify": true, "content": true, "align": true,
	"self": true, "place": true, "flex": true, "mx": true, "my": true, "m": true}

// hasMarker reports whether a class token names one of the markers as whole words: a
// marker is a run of words in the token, split at '-' and '_' ("header-center" holds
// "center", "ast-builder-grid-row-no-center" does not). A negated marker ("no-center",
// "not-center"), a layout utility ("text-center") and a text or content alignment
// ("has-text-align-center", "is-content-justification-center") never count.
func hasMarker(classes []string, markers ...string) bool {
	for _, c := range classes {
		for _, tok := range strings.Fields(c) {
			words := strings.FieldsFunc(tok, func(r rune) bool { return r == '-' || r == '_' })
			if len(words) == 0 || layoutUtilityPrefixes[words[0]] {
				continue
			}
			for _, m := range markers {
				if wordRun(words, strings.Split(m, "-")) {
					return true
				}
			}
		}
	}
	return false
}

// wordRun reports whether run occurs in words, not directly after a negation.
func wordRun(words, run []string) bool {
	for i := 0; i+len(run) <= len(words); i++ {
		if !slices.Equal(words[i:i+len(run)], run) {
			continue
		}
		if i > 0 && (words[i-1] == "no" || words[i-1] == "not" || words[i-1] == "non") {
			continue
		}
		if slices.ContainsFunc(words[:i], func(w string) bool { return w == "align" || w == "justification" || w == "justify" }) {
			continue
		}
		return true
	}
	return false
}

// countContaining is the number of elements whose class contains frag.
func countContaining(classes []string, frag string) int {
	n := 0
	for _, c := range classes {
		if strings.Contains(c, frag) {
			n++
		}
	}
	return n
}

// ProfileFromStatic builds a profile from the homepage markup and its stylesheets
// (css holds the bodies of the linked sheets, one per pg.Stylesheets entry; they and the
// inline blocks follow the order of the page, later ones winning), then fills the gaps from the preset of the
// detected theme. Values read from the site always win over the preset.
func ProfileFromStatic(pg StaticPage, css []string) (designprofile.Profile, []string) {
	var p designprofile.Profile
	var notes []string
	p.ThemeSlug = pg.ThemeSlug

	// css holds the body of each linked sheet, index for index with pg.Stylesheets ("" for
	// one that could not be read). The sheets are read last one first, so the first to set
	// a value wins and the last in the document wins, as in the browser.
	var all []string
	for _, ref := range pg.order {
		switch {
		case ref.sheet < 0:
			all = append(all, pg.InlineStyles[ref.inline])
		case ref.sheet < len(css):
			all = append(all, css[ref.sheet])
		}
	}
	if len(pg.order) == 0 {
		all = css
	}
	sheets := make([]cssSheet, 0, len(all))
	for _, c := range all {
		if len(c) > staticCSSMax {
			c = c[:staticCSSMax]
		}
		if m := templateHdrRe().FindStringSubmatch(headComment(c)); m != nil && pg.ThemeTemplate == "" {
			pg.ThemeTemplate = strings.ToLower(m[1])
		}
		sheets = append(sheets, parseCSS(c))
	}
	slices.Reverse(sheets)
	preset, hasPreset := designprofile.PresetFor(firstNonEmpty(pg.ThemeTemplate, pg.ThemeSlug))

	// Header layout.
	switch {
	case hasMarker(pg.headerClasses, "center", "centered", "centre", "centred"):
		p.Header = "centered"
	case hasMarker(pg.headerClasses, "top-bar", "topbar", "above-header"):
		p.Header = "topbar"
	case hasMarker(pg.headerClasses, "transparent"):
		p.Header = "transparent"
	case hasMarker(pg.headerClasses, "site-branding", "custom-logo", "site-logo"):
		p.Header = "logo-left"
	}

	// Footer columns.
	frags := preset.FooterSelectors
	if len(frags) == 0 {
		frags = []string{"footer-widget", "widget-area", "footer-col"}
	}
	for _, f := range frags {
		p.FooterColumns = max(p.FooterColumns, countContaining(pg.footerClasses, f))
	}
	p.FooterColumns = min(p.FooterColumns, 4)
	p.Sidebar = pg.sidebar

	// Colours from the custom properties the theme is known to use, then from the rules.
	vars := map[string]string{}
	for _, s := range sheets {
		for k, v := range s.vars {
			if _, ok := vars[k]; !ok {
				vars[k] = v
			}
		}
	}
	targets := map[string]*string{"primary": &p.Colors.Primary, "accent": &p.Colors.Accent, "text": &p.Colors.Text,
		"background": &p.Colors.Background, "header_bg": &p.Colors.HeaderBG, "footer_bg": &p.Colors.FooterBG}
	for field, names := range preset.Vars {
		dst := targets[field]
		for _, n := range names {
			if dst != nil && *dst == "" {
				*dst = colorOf(vars[n], vars)
			}
		}
	}
	setColor := func(dst *string, v string) {
		if *dst == "" {
			*dst = colorOf(v, vars)
		}
	}
	setFont := func(dst *designprofile.Font, v string) {
		if *dst == (designprofile.Font{}) {
			*dst = pg.fontOf(resolveVars(v, vars))
		}
	}
	for _, s := range sheets {
		for _, r := range s.rules {
			for _, sel := range r.selectors {
				switch sel {
				case "body", "html":
					setColor(&p.Colors.Text, r.decl["color"])
					setColor(&p.Colors.Background, firstNonEmpty(r.decl["background-color"], r.decl["background"]))
					setFont(&p.BodyFont, r.decl["font-family"])
				case "a":
					setColor(&p.Colors.Accent, r.decl["color"])
				case "button", ".button", ".wp-block-button__link":
					setColor(&p.Colors.Primary, firstNonEmpty(r.decl["background-color"], r.decl["background"]))
					if px, ok := cssPx(resolveVars(r.decl["border-radius"], vars)); ok && !p.ButtonRadiusSet {
						p.ButtonRadiusPx, p.ButtonRadiusSet = px, true
					}
				case "h1", "h2", "h3", "h4", "h5", "h6":
					setFont(&p.HeadingFont, r.decl["font-family"])
				case ".site-header", "#masthead":
					setColor(&p.Colors.HeaderBG, firstNonEmpty(r.decl["background-color"], r.decl["background"]))
				case ".site-footer", "#colophon":
					setColor(&p.Colors.FooterBG, firstNonEmpty(r.decl["background-color"], r.decl["background"]))
				case ".container", ".site-content", ".ast-container", ".grid-container":
					if px, ok := cssPx(resolveVars(r.decl["max-width"], vars)); ok && p.ContainerPx == 0 && px > 0 {
						p.ContainerPx = px
					}
				}
			}
		}
	}
	// Without a font rule, the fonts the page loads from Google are the best guess.
	if p.BodyFont == (designprofile.Font{}) && len(pg.Fonts) > 0 {
		p.BodyFont = pg.Fonts[0]
	}
	if p.HeadingFont == (designprofile.Font{}) && len(pg.Fonts) > 1 {
		p.HeadingFont = pg.Fonts[1]
	}
	p.Dark = p.Colors.Background != "" && luminance(p.Colors.Background) < 0.4

	if hasPreset {
		before := p
		p.Fill(preset.Profile)
		if p != before {
			notes = append(notes, designPresetNote+preset.Name)
		}
	}
	if pg.diviNote != "" {
		notes = append(notes, pg.diviNote)
	}
	return p, notes
}

var systemFamilies = map[string]bool{
	"sans-serif": true, "serif": true, "monospace": true, "system-ui": true, "-apple-system": true,
	"blinkmacsystemfont": true, "arial": true, "helvetica": true, "helvetica neue": true, "georgia": true,
	"times new roman": true, "verdana": true, "tahoma": true, "segoe ui": true,
}

// fontOf names the first family of a font-family value and says where it is served from.
func (pg StaticPage) fontOf(v string) designprofile.Font {
	if strings.EqualFold(strings.TrimSpace(v), "inherit") {
		return designprofile.Font{}
	}
	fam := firstFamily(v)
	if fam == "" || strings.HasPrefix(fam, "var(") {
		return designprofile.Font{}
	}
	f := designprofile.Font{Family: fam}
	key := strings.ToLower(fam)
	for _, g := range pg.Fonts {
		if strings.EqualFold(g.Family, fam) {
			f.Provider = "google"
			return f
		}
	}
	switch {
	case systemFamilies[key]:
		f.Provider = "system"
	case pg.Adobe:
		f.Provider = "adobe"
	}
	return f
}

// resolveVars follows var(--name, fallback) up to a few hops.
func resolveVars(v string, vars map[string]string) string {
	v = strings.TrimSpace(v)
	for range staticVarHops {
		m := varCallRe().FindStringSubmatch(v)
		if m == nil {
			return v
		}
		next, ok := vars[m[1]]
		if !ok {
			next = m[2]
		}
		v = strings.TrimSpace(next)
	}
	return v
}

// colorOf finds the first colour in a CSS value (after resolving var()) as "#rrggbb".
func colorOf(v string, vars map[string]string) string {
	v = resolveVars(v, vars)
	if v == "" {
		return ""
	}
	if hex := designprofile.NormalizeHex(v); hex != "" {
		return hex
	}
	for _, tok := range colorTokenRe().FindAllString(v, 4) {
		if hex := designprofile.NormalizeHex(tok); hex != "" {
			return hex
		}
	}
	return ""
}

type cssRule struct {
	selectors []string
	decl      map[string]string
}

type cssSheet struct {
	rules []cssRule
	vars  map[string]string
}

// headComment returns the first comment of a stylesheet (the theme header).
func headComment(css string) string {
	s := strings.TrimSpace(css)
	if !strings.HasPrefix(s, "/*") {
		return ""
	}
	if i := strings.Index(s[2:], "*/"); i >= 0 {
		return s[2 : 2+i]
	}
	return ""
}

// stripComments removes /* … */ in one pass; an unterminated comment drops the rest.
func stripComments(css string) string {
	var b strings.Builder
	for {
		i := strings.Index(css, "/*")
		if i < 0 {
			b.WriteString(css)
			return b.String()
		}
		b.WriteString(css[:i])
		j := strings.Index(css[i+2:], "*/")
		if j < 0 {
			return b.String()
		}
		css = css[i+2+j+2:]
	}
}

// parseCSS is a small tolerant reader: it keeps style rules (also inside @media and the
// like), custom properties and the declarations, and skips @font-face and @keyframes.
func parseCSS(css string) cssSheet {
	css = stripComments(css)
	sheet := cssSheet{vars: map[string]string{}}
	for len(css) > 0 && len(sheet.rules) < staticRuleMax {
		open := strings.IndexByte(css, '{')
		if open < 0 {
			break
		}
		prelude := strings.TrimSpace(css[:open])
		if k := strings.LastIndexAny(prelude, ";}"); k >= 0 {
			prelude = strings.TrimSpace(prelude[k+1:])
		}
		rest := css[open+1:]
		if strings.HasPrefix(prelude, "@") {
			name := strings.ToLower(prelude)
			if strings.HasPrefix(name, "@font-face") || strings.Contains(name, "keyframes") || strings.HasPrefix(name, "@page") {
				css = skipBlock(rest)
				continue
			}
			css = rest // @media, @supports, @layer: read what is inside
			continue
		}
		end := strings.IndexByte(rest, '}')
		if end < 0 {
			break
		}
		body := rest[:end]
		css = rest[end+1:]
		r := cssRule{decl: map[string]string{}}
		for _, sel := range strings.Split(prelude, ",") {
			if sel = strings.ToLower(strings.TrimSpace(sel)); sel != "" {
				r.selectors = append(r.selectors, sel)
			}
		}
		for _, d := range strings.Split(body, ";") {
			prop, val, ok := strings.Cut(d, ":")
			if !ok {
				continue
			}
			prop = strings.TrimSpace(prop)
			val = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(val), "!important"))
			if strings.HasPrefix(prop, "--") {
				if _, dup := sheet.vars[prop]; !dup {
					sheet.vars[prop] = val
				}
				continue
			}
			prop = strings.ToLower(prop)
			if _, dup := r.decl[prop]; !dup {
				r.decl[prop] = val
			}
		}
		sheet.rules = append(sheet.rules, r)
	}
	return sheet
}

// skipBlock returns what follows the block whose opening brace was just consumed.
func skipBlock(s string) string {
	depth := 1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return s[i+1:]
			}
		}
	}
	return ""
}
