package wpimport

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/designprofile"
	"hatamoto.dev/core/internal/jsonx"
)

// globalStylesMax caps one global styles body before it is decoded.
const globalStylesMax = 1 << 20

var (
	presetVarRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`^var\(\s*--wp--preset--([a-z-]+?)--([a-z0-9_-]+)\s*\)$`)
	})
	presetPipeRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^var:preset\|([a-z-]+)\|([a-z0-9_-]+)$`) })
	cssLengthRe  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*(px|rem|em)?$`) })
)

// ProfileFromGlobalStyles reads theme.json-shaped global styles: the theme's own
// values, with the site owner's layer (user, may be nil) on top. Values it cannot
// resolve are dropped with a note; malformed or oversized JSON is an error, and the
// caller then falls back to the static read.
func ProfileFromGlobalStyles(theme, user []byte) (designprofile.Profile, []string, error) {
	var p designprofile.Profile
	var userNotes []string
	root, err := decodeStyles(theme)
	if err != nil {
		return p, nil, fmt.Errorf("global styles: %w", err)
	}
	if len(user) > 0 {
		layer, err := decodeStyles(user)
		if err != nil {
			userNotes = append(userNotes, "the site's own style changes could not be read")
		} else {
			root = mergeStyles(root, layer)
		}
	}
	g := globalStyles{
		colors: presetMap(dig(root, "settings", "color", "palette"), "color"),
		fonts:  presetMap(dig(root, "settings", "typography", "fontFamilies"), "fontFamily"),
		faces:  fontFaceSlugs(dig(root, "settings", "typography", "fontFamilies")),
	}
	styles := dig(root, "styles")

	p.Colors.Text = g.color(dig(styles, "color", "text"))
	p.Colors.Background = g.color(dig(styles, "color", "background"))
	p.Colors.Primary = g.color(dig(styles, "elements", "button", "color", "background"))
	if p.Colors.Primary == "" {
		p.Colors.Primary = g.color("var(--wp--preset--color--primary)")
	}
	p.Colors.Accent = firstNonEmpty(g.color("var(--wp--preset--color--accent)"), g.color("var(--wp--preset--color--secondary)"),
		g.color(dig(styles, "elements", "link", "color", "text")))
	p.Dark = p.Colors.Background != "" && luminance(p.Colors.Background) < 0.4

	p.BodyFont = g.font(dig(styles, "typography", "fontFamily"))
	p.HeadingFont = g.font(dig(styles, "elements", "heading", "typography", "fontFamily"))
	if p.HeadingFont == (designprofile.Font{}) {
		p.HeadingFont = g.font(dig(styles, "elements", "h1", "typography", "fontFamily"))
	}

	if r, ok := str(dig(styles, "elements", "button", "border", "radius")); ok {
		if px, ok := cssPx(r); ok {
			p.ButtonRadiusPx, p.ButtonRadiusSet = px, true
		}
	}
	for _, key := range []string{"wideSize", "contentSize"} {
		if s, ok := str(dig(root, "settings", "layout", key)); ok {
			if px, ok := cssPx(s); ok && px > 0 {
				p.ContainerPx = px
				break
			}
		}
	}
	return p, append(userNotes, g.notes...), nil
}

func decodeStyles(raw []byte) (map[string]any, error) {
	if len(raw) > globalStylesMax {
		return nil, errors.New("too large")
	}
	var m map[string]any
	if err := jsonx.Unmarshal(raw, &m, remoteOpts); err != nil {
		return nil, err
	}
	return m, nil
}

// mergeStyles lays over on top of base: objects merge key by key, anything else is replaced.
func mergeStyles(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		if ov, ok := v.(map[string]any); ok {
			if bv, ok := out[k].(map[string]any); ok {
				out[k] = mergeStyles(bv, ov)
				continue
			}
		}
		out[k] = v
	}
	return out
}

func dig(v any, path ...string) any {
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func str(v any) (string, bool) {
	s, ok := v.(string)
	return strings.TrimSpace(s), ok && strings.TrimSpace(s) != ""
}

// originOrder lists the palette origins from the strongest: the owner's, the theme's, the core default.
var originOrder = []string{"default", "theme", "custom"}

// presetMap flattens a palette or font list into slug -> value. The list is either a flat
// array or an object keyed by origin (theme, default, custom); stronger origins win.
func presetMap(v any, valueKey string) map[string]string {
	out := map[string]string{}
	add := func(list any) {
		items, _ := list.([]any)
		for _, it := range items {
			slug, _ := str(dig(it, "slug"))
			val, _ := str(dig(it, valueKey))
			if slug != "" && val != "" {
				out[slug] = val
			}
		}
	}
	if m, ok := v.(map[string]any); ok {
		for _, origin := range originOrder {
			add(m[origin])
		}
		return out
	}
	add(v)
	return out
}

// fontFaceSlugs lists the font slugs that ship their own font files.
func fontFaceSlugs(v any) map[string]bool {
	out := map[string]bool{}
	var lists []any
	if m, ok := v.(map[string]any); ok {
		for _, l := range m {
			lists = append(lists, l)
		}
	} else {
		lists = append(lists, v)
	}
	for _, l := range lists {
		items, _ := l.([]any)
		for _, it := range items {
			if faces, ok := dig(it, "fontFace").([]any); ok && len(faces) > 0 {
				slug, _ := str(dig(it, "slug"))
				out[slug] = true
			}
		}
	}
	return out
}

type globalStyles struct {
	colors, fonts map[string]string
	faces         map[string]bool
	notes         []string
}

// ref returns the preset kind and slug of a "var(--wp--preset--…)" or "var:preset|…" reference.
func presetRef(s string) (kind, slug string, ok bool) {
	for _, re := range []*regexp.Regexp{presetVarRe(), presetPipeRe()} {
		if m := re.FindStringSubmatch(s); m != nil {
			return m[1], m[2], true
		}
	}
	return "", "", false
}

func (g *globalStyles) note(format string, a ...any) {
	n := fmt.Sprintf(format, a...)
	for _, have := range g.notes {
		if have == n {
			return
		}
	}
	g.notes = append(g.notes, n)
}

// color resolves a colour value or palette reference to "#rrggbb"; "" when absent or unresolvable.
func (g *globalStyles) color(v any) string {
	s, ok := str(v)
	if !ok {
		return ""
	}
	if kind, slug, ok := presetRef(s); ok {
		c := g.colors[slug]
		if kind != "color" || c == "" {
			// A palette slug the theme does not define is common (core defaults): not worth a note.
			return ""
		}
		s = c
	}
	if hex := designprofile.NormalizeHex(s); hex != "" {
		return hex
	}
	g.note("a colour value could not be read and was left out")
	return ""
}

// font resolves a font stack or font preset reference.
func (g *globalStyles) font(v any) designprofile.Font {
	s, ok := str(v)
	if !ok {
		return designprofile.Font{}
	}
	provider := ""
	if kind, slug, ok := presetRef(s); ok {
		stack := g.fonts[slug]
		if kind != "font-family" || stack == "" {
			g.note("a font reference could not be resolved and was left out")
			return designprofile.Font{}
		}
		s = stack
		if g.faces[slug] {
			provider = "self"
		}
	}
	family := firstFamily(s)
	if family == "" {
		return designprofile.Font{}
	}
	return designprofile.Font{Family: family, Provider: provider}
}

// firstFamily is the first family of a CSS font stack, unquoted and capped.
func firstFamily(stack string) string {
	first, _, _ := strings.Cut(stack, ",")
	f := strings.TrimSpace(strings.Trim(strings.TrimSpace(first), `"'`))
	if r := []rune(f); len(r) > 60 {
		f = string(r[:60])
	}
	return f
}

// cssPx reads a length in px, rem or em (16px per rem); a bare number counts as px.
func cssPx(s string) (int, bool) {
	m := cssLengthRe().FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil || n > 10000 {
		return 0, false
	}
	if m[2] == "rem" || m[2] == "em" {
		n *= 16
	}
	return int(n + 0.5), true
}

// luminance is the relative brightness (0..1) of a "#rrggbb" colour.
func luminance(hex string) float64 {
	if len(hex) != 7 {
		return 1
	}
	var c [3]float64
	for i := range c {
		n, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return 1
		}
		c[i] = float64(n) / 255
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}
