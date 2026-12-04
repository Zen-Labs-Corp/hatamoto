package designprofile

import (
	_ "embed"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/jsonx"
)

//go:embed contract.json
var contractJSON []byte

// Key is one setting of the contract: its schema shape plus where the value comes from.
type Key struct {
	Key       string   `json:"key"`
	Type      string   `json:"type"`
	Default   any      `json:"default"`
	Enum      []string `json:"enum,omitempty"`
	Min       int      `json:"min,omitempty"`
	Max       int      `json:"max,omitempty"`
	Pattern   string   `json:"pattern,omitempty"`
	Source    string   `json:"source"`    // Profile field, "" for none
	Transform string   `json:"transform"` // mode|enum|clamp|bool|hex|font|width|radius|default
}

type themeInfo struct {
	Title string `json:"title"`
	Kind  string `json:"kind"`
}

type contractFile struct {
	Keys   []Key                `json:"keys"`
	Themes map[string]themeInfo `json:"themes"`
}

var loadContract = sync.OnceValue(func() contractFile {
	var c contractFile
	if err := jsonx.Unmarshal(contractJSON, &c); err != nil {
		panic("designprofile: contract.json: " + err.Error())
	}
	for i, k := range c.Keys {
		// JSON numbers decode as float64; the contract's integers are whole.
		if f, ok := k.Default.(float64); ok && k.Type == "integer" {
			c.Keys[i].Default = int(f)
		}
	}
	return c
})

// Contract returns the settings keys, in contract order.
func Contract() []Key { return slices.Clone(loadContract().Keys) }

// Starter returns the name and display title of the theme that implements the contract
// out of the box.
func Starter() (name, title string) {
	c := loadContract()
	for _, n := range slices.Sorted(maps.Keys(c.Themes)) {
		if c.Themes[n].Kind == "starter" {
			return n, c.Themes[n].Title
		}
	}
	return "", ""
}

// Supports reports whether a theme settings schema declares every contract key, so the
// theme can be configured from a profile. Any theme may declare them.
func Supports(schema []byte) bool {
	var s struct {
		Properties map[string]any `json:"properties"`
	}
	if jsonx.Unmarshal(schema, &s, jsonx.StoredLoose) != nil {
		return false
	}
	for _, k := range loadContract().Keys {
		if _, ok := s.Properties[k.Key]; !ok {
			return false
		}
	}
	return true
}

// Map returns a value for every contract key. A profile value that is missing or invalid
// falls back to the key default. Approximations (inexact or non-free fonts, clamped
// columns) come back as notes.
func Map(p Profile) (map[string]any, []string) {
	out := map[string]any{}
	var notes []string
	note := func(s string) {
		if !slices.Contains(notes, s) {
			notes = append(notes, s)
		}
	}
	for _, k := range loadContract().Keys {
		out[k.Key] = k.apply(p, note)
	}
	return out, notes
}

// MapDetected is Map limited to the keys the profile has a value for. A key the old site
// did not show (a colour that was not read, the density) is left out, so merging the result
// over the stored settings keeps whatever the owner already has there.
func MapDetected(p Profile) (map[string]any, []string) {
	all, notes := Map(p)
	out := map[string]any{}
	for _, k := range loadContract().Keys {
		if k.detected(p) {
			out[k.Key] = all[k.Key]
		}
	}
	return out, notes
}

// detected reports whether the profile holds a value for the key's source.
func (k Key) detected(p Profile) bool {
	switch k.Transform {
	case "default":
		return false
	case "mode":
		return p.Colors.Background != ""
	case "enum":
		return slices.Contains(k.Enum, k.str(p))
	case "clamp", "width":
		return k.number(p) > 0
	case "bool":
		return p.Sidebar
	case "hex":
		return NormalizeHex(k.str(p)) != ""
	case "font":
		return p.fontOf(k.Source).Family != ""
	case "radius":
		return p.ButtonRadiusSet
	}
	return false
}

func (k Key) apply(p Profile, note func(string)) any {
	switch k.Transform {
	case "default":
		return k.Default
	case "mode":
		if p.Dark {
			return "dark"
		}
		return "light"
	case "enum":
		if v := k.str(p); slices.Contains(k.Enum, v) {
			return v
		}
		return k.Default
	case "clamp":
		n := k.number(p)
		if n <= 0 {
			return k.Default
		}
		if c := min(max(n, k.Min), k.Max); c != n {
			note(fmt.Sprintf("%d footer columns approximated as %d", n, c))
			return c
		}
		return n
	case "bool":
		return p.Sidebar
	case "hex":
		return NormalizeHex(k.str(p))
	case "font":
		f := p.fontOf(k.Source)
		if f.Family == "" {
			return k.Default
		}
		m := NearestFont(f.Family, f.Provider)
		if (m.NonFree || !m.Exact) && !genericFamilies[strings.ToLower(m.From)] {
			note(fontNote(f, m))
		}
		return m.Slug
	case "width":
		switch n := k.number(p); {
		case n <= 0:
			return k.Default
		case n <= 1040:
			return "narrow"
		case n <= 1300:
			return "normal"
		default:
			return "wide"
		}
	case "radius":
		if !p.ButtonRadiusSet {
			return k.Default
		}
		switch n := p.ButtonRadiusPx; {
		case n <= 1:
			return "square"
		case n <= 11:
			return "soft"
		default:
			return "round"
		}
	}
	panic("designprofile: unknown transform " + k.Transform)
}

// str and number read the profile field named by the key's Source.
func (k Key) str(p Profile) string {
	switch k.Source {
	case "header":
		return p.Header
	case "colors.primary":
		return p.Colors.Primary
	case "colors.accent":
		return p.Colors.Accent
	case "colors.text":
		return p.Colors.Text
	case "colors.background":
		return p.Colors.Background
	case "colors.header_bg":
		return p.Colors.HeaderBG
	case "colors.footer_bg":
		return p.Colors.FooterBG
	}
	return ""
}

func (k Key) number(p Profile) int {
	switch k.Source {
	case "footer_columns":
		return p.FooterColumns
	case "container_px":
		return p.ContainerPx
	}
	return 0
}

func (p Profile) fontOf(source string) Font {
	switch source {
	case "heading_font":
		return p.HeadingFont
	case "body_font":
		return p.BodyFont
	}
	return Font{}
}

var genericFamilies = map[string]bool{
	"system": true, "sans-serif": true, "serif": true, "system-ui": true, "-apple-system": true,
	"blinkmacsystemfont": true, "ui-sans-serif": true, "ui-serif": true,
}

// fontNote reads like: "Proxima Nova" (Adobe Fonts) approximated as Montserrat.
func fontNote(f Font, m FontMatch) string {
	src := ""
	if f.Provider == "adobe" {
		src = " (Adobe Fonts)"
	}
	from := []rune(m.From)
	if len(from) > 60 {
		from = from[:60]
	}
	return fmt.Sprintf("%q%s approximated as %s", string(from), src, FontTitle(m.Slug))
}

// FontTitle is the display name of a contract font slug: "source-sans-3" gives Source Sans 3.
func FontTitle(slug string) string {
	words := strings.Split(slug, "-")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// Merge returns defaults with the mapped values written over them. Saving theme settings replaces the stored object, so
// callers merge over the theme's current settings first.
func Merge(defaults, mapped map[string]any) map[string]any {
	out := make(map[string]any, len(defaults)+len(mapped))
	for k, v := range defaults {
		out[k] = v
	}
	for k, v := range mapped {
		out[k] = v
	}
	return out
}
