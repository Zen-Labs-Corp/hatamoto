package wpimport

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// The WordPress block editor does not write the colour of a theme's palette
// into a block: it writes a class (has-accent-2-background-color), and the page
// head of the old site says what colour that is. The class comes across with
// the text; this file reads the colours, so that importPalette can define the
// classes here (palette_css.go).

// Palette holds the palette colours and gradients of the old site, by slug,
// as literal CSS values. A value that is not a plain colour is left out.
type Palette struct {
	Colors    map[string]string `json:"colors,omitempty"`
	Gradients map[string]string `json:"gradients,omitempty"`
	// Classes holds the colour classes the old site's own stylesheet defines
	// without a palette entry, by class name.
	Classes map[string]string `json:"classes,omitempty"`
}

// corePalette and coreGradients are the presets WordPress itself brings
// (wp-includes/theme.json). They are the same on every site.
var corePalette = map[string]string{
	"black": "#000000", "cyan-bluish-gray": "#abb8c3", "white": "#ffffff", "pale-pink": "#f78da7", "vivid-red": "#cf2e2e",
	"luminous-vivid-orange": "#ff6900", "luminous-vivid-amber": "#fcb900", "light-green-cyan": "#7bdcb5", "vivid-green-cyan": "#00d084",
	"pale-cyan-blue": "#8ed1fc", "vivid-cyan-blue": "#0693e3", "vivid-purple": "#9b51e0",
}

var coreGradients = map[string]string{
	"vivid-cyan-blue-to-vivid-purple":               "linear-gradient(135deg,rgb(6,147,227) 0%,rgb(155,81,224) 100%)",
	"light-green-cyan-to-vivid-green-cyan":          "linear-gradient(135deg,rgb(122,220,180) 0%,rgb(0,208,130) 100%)",
	"luminous-vivid-amber-to-luminous-vivid-orange": "linear-gradient(135deg,rgb(252,185,0) 0%,rgb(255,105,0) 100%)",
	"luminous-vivid-orange-to-vivid-red":            "linear-gradient(135deg,rgb(255,105,0) 0%,rgb(207,46,46) 100%)",
	"very-light-gray-to-cyan-bluish-gray":           "linear-gradient(135deg,rgb(238,238,238) 0%,rgb(169,184,195) 100%)",
	"cool-to-warm-spectrum":                         "linear-gradient(135deg,rgb(74,234,220) 0%,rgb(151,120,209) 20%,rgb(207,42,186) 40%,rgb(238,44,130) 60%,rgb(251,105,98) 80%,rgb(254,248,76) 100%)",
	"blush-light-purple":                            "linear-gradient(135deg,rgb(255,206,236) 0%,rgb(152,150,240) 100%)",
	"blush-bordeaux":                                "linear-gradient(135deg,rgb(254,205,165) 0%,rgb(254,45,45) 50%,rgb(107,0,62) 100%)",
	"luminous-dusk":                                 "linear-gradient(135deg,rgb(255,203,112) 0%,rgb(199,81,192) 50%,rgb(65,88,208) 100%)",
	"pale-ocean":                                    "linear-gradient(135deg,rgb(255,245,203) 0%,rgb(182,227,212) 50%,rgb(51,167,181) 100%)",
	"electric-grass":                                "linear-gradient(135deg,rgb(202,248,128) 0%,rgb(113,206,126) 100%)",
	"midnight":                                      "linear-gradient(135deg,rgb(2,3,129) 0%,rgb(40,116,252) 100%)",
}

// paletteKind is what a colour class colours.
type paletteKind int

const (
	paletteText paletteKind = iota
	paletteBackground
	paletteBorder
	paletteGradient
)

// paletteUse is one palette class in a body.
type paletteUse struct {
	Slug string
	Kind paletteKind
}

// class is the class name WordPress writes for the use.
func (u paletteUse) class() string { return "has-" + u.Slug + paletteSuffixes[u.Kind].suffix }

// paletteSuffixes are the class endings and the properties such a class sets.
var paletteSuffixes = map[paletteKind]struct {
	suffix string
	props  []string
}{
	paletteText:       {"-color", []string{"color"}},
	paletteBackground: {"-background-color", []string{"background-color", "background"}},
	paletteBorder:     {"-border-color", []string{"border-color"}},
	paletteGradient:   {"-gradient-background", []string{"background", "background-image"}},
}

var paletteSlugRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[a-z0-9]+(?:-+[a-z0-9]+)*$`) })

// paletteUseOf reads one class name; ok is false for a class that names no
// palette entry. has-text-color, has-link-color, has-border-color and
// has-inline-color only say that a block has a colour.
func paletteUseOf(class string) (u paletteUse, ok bool) {
	name, found := strings.CutPrefix(class, "has-")
	if !found {
		return u, false
	}
	for _, k := range []paletteKind{paletteGradient, paletteBackground, paletteBorder, paletteText} {
		if slug, cut := strings.CutSuffix(name, paletteSuffixes[k].suffix); cut {
			switch slug {
			case "text", "link", "border", "inline", "background":
				return u, false
			}
			return paletteUse{slug, k}, len(slug) <= 100 && paletteSlugRe().MatchString(slug)
		}
	}
	return u, false
}

var inlineColourRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?is)<mark(\s[^>]*\bhas-inline-color\b[^>]*)>(.*?)</mark>`)
})

// inlineColours turns the <mark> WordPress puts around coloured words into a
// <span>: rich text keeps no <mark>, and with it went the colour class.
func inlineColours(body string) string {
	if !strings.Contains(body, "has-inline-color") {
		return body
	}
	return inlineColourRe().ReplaceAllString(body, "<span$1>$2</span>")
}

// paletteUses lists the palette classes of a body, sorted.
func paletteUses(body string) []paletteUse {
	if !strings.Contains(body, "has-") {
		return nil
	}
	seen := map[paletteUse]bool{}
	for _, m := range classAttrRe().FindAllStringSubmatch(body, -1) {
		for _, c := range strings.Fields(m[1] + " " + m[2]) {
			if u, ok := paletteUseOf(c); ok {
				seen[u] = true
			}
		}
	}
	out := make([]paletteUse, 0, len(seen))
	for u := range seen {
		out = append(out, u)
	}
	sortPaletteUses(out)
	return out
}

func sortPaletteUses(l []paletteUse) {
	sort.Slice(l, func(i, j int) bool {
		if l[i].Slug != l[j].Slug {
			return l[i].Slug < l[j].Slug
		}
		return l[i].Kind < l[j].Kind
	})
}

// value is the colour or gradient a class shows on the old site; ok is false
// when it is not known. It never guesses: a slug neither the site nor
// WordPress itself defines has no value.
func (p *Palette) value(u paletteUse) (string, bool) {
	own, core := map[string]string(nil), corePalette
	if u.Kind == paletteGradient {
		core = coreGradients
	}
	if p != nil {
		if own = p.Colors; u.Kind == paletteGradient {
			own = p.Gradients
		}
		if v := own[u.Slug]; v != "" {
			return v, true
		}
		if v := p.Classes[u.class()]; v != "" {
			return v, true
		}
	}
	v := core[u.Slug]
	return v, v != ""
}

// missingPalette names the palette entries of a body whose colour is not known.
func missingPalette(p *Palette, body string) []string {
	var out []string
	for _, u := range paletteUses(body) {
		if _, ok := p.value(u); !ok {
			out = appendUnique(out, u.Slug)
		}
	}
	return out
}

// merge fills the gaps of p from q.
func (p *Palette) merge(q *Palette) {
	if q == nil {
		return
	}
	for _, m := range []struct{ to, from *map[string]string }{{&p.Colors, &q.Colors}, {&p.Gradients, &q.Gradients}, {&p.Classes, &q.Classes}} {
		for k, v := range *m.from {
			if (*m.to)[k] == "" {
				if *m.to == nil {
					*m.to = map[string]string{}
				}
				(*m.to)[k] = v
			}
		}
	}
}

func (p *Palette) empty() bool {
	return p == nil || len(p.Colors)+len(p.Gradients)+len(p.Classes) == 0
}

const (
	presetColorVar    = "--wp--preset--color--"
	presetGradientVar = "--wp--preset--gradient--"
)

// paletteFromPage reads the palette from the <style> blocks of a page of the
// old site, where WordPress prints every preset as a custom property. Themes
// such as Astra and Kadence point the preset at a property of their own, which
// is followed. Only rules for the whole page count: a dark-mode or
// media-query copy of a property is another colour.
func paletteFromPage(page string) *Palette {
	var css strings.Builder
	for _, m := range styleBlockRe().FindAllStringSubmatch(page, -1) {
		if css.Len()+len(m[2]) > staticCSSMax {
			break
		}
		css.WriteString(m[2])
		css.WriteByte('\n')
	}
	root, body := map[string]string{}, map[string]string{}
	classes := map[string]string{}
	eachRule(css.String(), func(sel, decls string) {
		for _, s := range strings.Split(sel, ",") {
			s = strings.ToLower(strings.TrimSpace(s))
			var into map[string]string
			class, use := "", paletteUse{}
			switch s {
			case ":root", "html":
				into = root
			case "body":
				into = body
			default:
				c, ok := strings.CutPrefix(strings.TrimPrefix(s, ":root "), ".")
				if !ok {
					continue
				}
				if use, ok = paletteUseOf(c); !ok {
					continue
				}
				class = c
			}
			for _, d := range splitOutside(decls, ';') {
				name, v, ok := strings.Cut(d, ":")
				name, v = strings.TrimSpace(name), strings.TrimSpace(v)
				switch {
				case !ok || v == "":
				case class != "":
					if slices.Contains(paletteSuffixes[use.Kind].props, strings.ToLower(name)) {
						classes[class] = v
					}
				case strings.HasPrefix(name, "--"):
					into[name] = v
				}
			}
		}
	})
	get := func(name string) string { return firstNonEmpty(body[name], root[name]) }
	p := &Palette{Colors: map[string]string{}, Gradients: map[string]string{}, Classes: map[string]string{}}
	for _, m := range []map[string]string{root, body} {
		for name := range m {
			for _, k := range []struct {
				prefix string
				into   map[string]string
			}{{presetColorVar, p.Colors}, {presetGradientVar, p.Gradients}} {
				if slug, ok := strings.CutPrefix(name, k.prefix); ok {
					if v, ok := paletteLiteral(followVars(get(name), get)); ok {
						k.into[slug] = v
					}
				}
			}
		}
	}
	for c, v := range classes {
		if v, ok := paletteLiteral(followVars(v, get)); ok {
			p.Classes[c] = v
		}
	}
	return p
}

// eachRule calls fn for each top-level style rule of css. At-rules with a
// block (media queries, supports, keyframes) are skipped.
func eachRule(css string, fn func(selector, declarations string)) {
	css = cssCommentRe().ReplaceAllString(css, " ")
	for rules := 0; rules < staticRuleMax; rules++ {
		open := strings.IndexByte(css, '{')
		if open < 0 {
			return
		}
		sel := css[:open]
		if i := strings.LastIndexAny(sel, ";}"); i >= 0 {
			sel = sel[i+1:] // an @import or @charset before the rule, or a stray brace
		}
		depth, end := 1, open+1
		for ; end < len(css) && depth > 0; end++ {
			switch css[end] {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		if depth > 0 {
			return
		}
		if sel = strings.TrimSpace(sel); !strings.HasPrefix(sel, "@") {
			fn(sel, css[open+1:end-1])
		}
		css = css[end:]
	}
}

var cssCommentRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`(?s)/\*.*?\*/`) })

// splitOutside splits s at sep, but not inside parentheses.
func splitOutside(s string, sep byte) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case c == sep && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// followVars replaces the var() calls of a value with what they stand for,
// their fallback when the property is not set. A call that leads nowhere (or
// in circles) gives "".
func followVars(v string, get func(string) string) string {
	for hop := 0; hop < 20; hop++ {
		i := strings.Index(v, "var(")
		if i < 0 {
			return v
		}
		depth, end := 0, -1
		for j := i + 3; j < len(v); j++ {
			if v[j] == '(' {
				depth++
			} else if v[j] == ')' {
				if depth--; depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			return ""
		}
		args := splitOutside(v[i+4:end], ',')
		with := get(strings.TrimSpace(args[0]))
		if with == "" && len(args) > 1 {
			with = strings.TrimSpace(strings.Join(args[1:], ","))
		}
		if with == "" || len(v)+len(with) > 4096 {
			return ""
		}
		v = v[:i] + with + v[end+1:]
	}
	return ""
}

// paletteFuncs are the CSS functions a palette value may use: colours and
// gradients. Everything else (url(), image-set(), attr()) is refused.
var paletteFuncs = map[string]bool{
	"rgb": true, "rgba": true, "hsl": true, "hsla": true, "hwb": true, "lab": true, "lch": true, "oklab": true, "oklch": true,
	"color": true, "color-mix": true, "linear-gradient": true, "radial-gradient": true, "conic-gradient": true,
	"repeating-linear-gradient": true, "repeating-radial-gradient": true, "repeating-conic-gradient": true,
}

var (
	paletteCharsRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[a-z0-9#%.,/()+\- ]{1,1000}$`) })
	paletteFuncRe  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`([a-z-]*)\(`) })
	paletteWordRe  = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`^(?:[a-z]{3,24}|#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})|[a-z-]+\(.*\))$`)
	})
)

// paletteLiteral accepts a value that is a colour or gradient and nothing
// else, in lower case: it goes into a stylesheet of this site.
func paletteLiteral(v string) (string, bool) {
	v = strings.ToLower(strings.Join(strings.Fields(v), " "))
	v = strings.TrimSpace(strings.TrimSuffix(v, "!important"))
	if !paletteCharsRe().MatchString(v) || !paletteWordRe().MatchString(v) || strings.Count(v, "(") != strings.Count(v, ")") {
		return "", false
	}
	switch v {
	case "inherit", "initial", "unset", "revert", "none", "auto", "normal":
		return "", false
	}
	for _, m := range paletteFuncRe().FindAllStringSubmatch(v, -1) {
		if !paletteFuncs[m[1]] {
			return "", false
		}
	}
	return v, true
}

// paletteFromStyles reads the palette of theme.json-shaped global styles: the
// REST route of the theme, or a wp_global_styles item of an export file.
func paletteFromStyles(bodies ...[]byte) *Palette {
	p := &Palette{}
	for _, raw := range bodies { // stronger first
		if len(raw) == 0 {
			continue
		}
		root, err := decodeStyles(raw)
		if err != nil {
			continue
		}
		q := &Palette{}
		for _, l := range []struct {
			list, key string
			into      *map[string]string
		}{{"palette", "color", &q.Colors}, {"gradients", "gradient", &q.Gradients}} {
			for slug, v := range presetMap(dig(root, "settings", "color", l.list), l.key) {
				if v, ok := paletteLiteral(v); ok {
					if *l.into == nil {
						*l.into = map[string]string{}
					}
					(*l.into)[slug] = v
				}
			}
		}
		p.merge(q)
	}
	return p
}

// readPalette reads the old site's palette from its home page, and what the
// page does not say from the global styles. It asks nothing when no body has a
// palette class.
func readPalette(ctx context.Context, c *Client, d *Dump) {
	if len(dumpPalette(d)) == 0 {
		return
	}
	p := &Palette{}
	if c != nil {
		if body, _, err := c.Do(ctx, strings.TrimRight(firstNonEmpty(d.Site.URL, c.Base.String()), "/")+"/", designHomeMax); err == nil {
			p = paletteFromPage(string(body))
		}
	}
	if d.Design != nil {
		p.merge(paletteFromStyles(d.Design.UserStyles, d.Design.GlobalStyles))
	}
	p.merge(d.Palette) // the owner's own colours of an export file
	d.Palette, d.PaletteRead = p, true
}

// paletteLive reads the palette for an import from an export file, which does
// not hold the colours of the theme.
func (r *Runner) paletteLive(ctx context.Context) {
	if !r.dump.RawBodies || r.dump.PaletteRead {
		return
	}
	var c *Client
	if !r.opts.NoDesignLive && r.client != nil {
		c, _ = NewClient(ClientOptions{URL: r.client.Base.String(), AllowPrivate: r.opts.AllowPrivate,
			MaxRetries: 1, Timeout: designLiveTimeout, MaxTotalBytes: designHomeMax})
	}
	readPalette(ctx, c, r.dump)
}

// dumpPalette lists the palette classes of all items the import brings.
func dumpPalette(d *Dump) []paletteUse {
	seen := map[paletteUse]bool{}
	var out []paletteUse
	for _, it := range d.Items {
		if it.Status == wpTrash || it.Status == "auto-draft" {
			continue
		}
		for _, u := range paletteUses(it.Content) {
			if !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	sortPaletteUses(out)
	return out
}

// paletteReason is the note of an item with palette colours nobody could read.
func paletteReason(missing []string) string {
	return "colours of the old theme not found, set them again by hand: " + listCapped(missing, maxListedMissing)
}

// paletteNotes gives the scan its lines about palette colours: the reason of
// an item, and the site-wide warning.
func paletteNotes(d *Dump) (reason func(Item) string, warning string) {
	var missing []string
	items, uses := 0, 0
	for _, it := range d.Items {
		if it.Status == wpTrash || it.Status == "auto-draft" {
			continue
		}
		if len(paletteUses(it.Content)) > 0 {
			uses++
		}
		if m := missingPalette(d.Palette, it.Content); len(m) > 0 {
			items++
			for _, s := range m {
				missing = appendUnique(missing, s)
			}
		}
	}
	sort.Strings(missing)
	none := func(Item) string { return "" }
	switch {
	case items == 0:
		return none, ""
	case d.RawBodies && !d.PaletteRead:
		return none, fmt.Sprintf("%s colours of the old theme, which an export file does not hold. The import reads them from the old site's home page: keep the old site online until the import is done.",
			plural(uses, "item uses", "items use"))
	}
	slices.Sort(missing)
	return func(it Item) string {
		if m := missingPalette(d.Palette, it.Content); len(m) > 0 {
			return paletteReason(m)
		}
		return ""
	}, fmt.Sprintf("%s colours of the old theme that could not be read (%s): they show the colours of this site's theme. They are listed as items to review.", plural(items, "item uses", "items use"), listCapped(missing, maxListedMissing))
}

// cssRGB reads a "#rgb", "#rrggbb" or opaque rgb() value.
func cssRGB(v string) (hex string, ok bool) {
	if s, found := strings.CutPrefix(v, "#"); found {
		switch len(s) {
		case 3:
			return "#" + string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]}), true
		case 6:
			return v, true
		}
		return "", false
	}
	m := rgbRe().FindStringSubmatch(v)
	if m == nil {
		return "", false
	}
	hex = "#"
	for _, n := range m[1:] {
		x, _ := strconv.Atoi(n)
		hex += fmt.Sprintf("%02x", min(x, 255))
	}
	return hex, true
}

var rgbRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^rgba?\( ?(\d{1,3}) ?[, ] ?(\d{1,3}) ?[, ] ?(\d{1,3}) ?(?:[,/] ?(?:1|1\.0|100%) ?)?\)$`)
})
