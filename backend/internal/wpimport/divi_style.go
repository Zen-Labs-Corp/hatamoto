package wpimport

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/designprofile"
)

// diviPalette maps a normalised hex colour to a style token ("primary",
// "accent", "text", "bg").
type diviPalette map[string]string

// diviPaletteOf is the palette of the design profile found on the old site;
// nil-safe, empty slots are left out.
func diviPaletteOf(d *DesignResult) diviPalette {
	if d == nil {
		return nil
	}
	c := d.Profile.Colors
	pal := diviPalette{}
	// The first slot wins when two slots hold one colour.
	for _, s := range []struct{ hex, token string }{
		{c.Primary, "primary"}, {c.Accent, "accent"}, {c.Text, "text"}, {c.Background, "bg"},
	} {
		if hex := designprofile.NormalizeHex(s.hex); hex != "" {
			if _, ok := pal[hex]; !ok {
				pal[hex] = s.token
			}
		}
	}
	return pal
}

// diviSpaceStepsPx are the builder's space-N steps (0, .25 ... 6 rem) in px at 16px per rem.
var diviSpaceStepsPx = [...]float64{0, 4, 8, 12, 16, 20, 24, 32, 40, 48, 64, 80, 96}

var (
	diviLenRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`^([0-9]{1,4}(?:\.[0-9]{1,2})?)(px|rem|em|%|vh|vw)?$`)
	})
	diviRGBRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`^rgba?\(\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})\s*(?:,\s*([0-9]*\.?[0-9]+)\s*)?\)$`)
	})
	diviHexRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^#([0-9a-f]{3}|[0-9a-f]{6})$`) })
)

// diviSpace turns a Divi length into a space token when it is within 2px of a
// step ("24px" -> "space-6"), else the literal length ("18px"). A bare number
// is px. Anything that is not a length gives false.
func diviSpace(v string) (string, bool) {
	m := diviLenRe().FindStringSubmatch(strings.ToLower(strings.TrimSpace(v)))
	if m == nil {
		return "", false
	}
	unit := m[2]
	if unit == "" {
		unit = "px"
	}
	if unit != "px" {
		return m[1] + unit, true
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return "", false
	}
	for i, step := range diviSpaceStepsPx {
		if d := n - step; d > -2 && d < 2 {
			return "space-" + strconv.Itoa(i), true
		}
	}
	return m[1] + "px", true
}

// diviColor turns #rgb, #rrggbb or rgb(a)() into a palette token or a hex
// colour; a translucent colour keeps its alpha as #rrggbbaa.
func diviColor(v string, pal diviPalette) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	var hex string
	switch m := diviRGBRe().FindStringSubmatch(v); {
	case diviHexRe().MatchString(v):
		hex = v
		if len(v) == 4 {
			hex = "#" + strings.Repeat(v[1:2], 2) + strings.Repeat(v[2:3], 2) + strings.Repeat(v[3:4], 2)
		}
	case m != nil:
		var rgb [3]int
		for i := range rgb {
			n, err := strconv.Atoi(m[i+1])
			if err != nil || n > 255 {
				return "", false
			}
			rgb[i] = n
		}
		hex = fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])
		if m[4] != "" {
			a, err := strconv.ParseFloat(m[4], 64)
			if err != nil || a < 0 || a > 1 {
				return "", false
			}
			if a < 1 {
				return hex + fmt.Sprintf("%02x", int(a*255+0.5)), true
			}
		}
	default:
		return "", false
	}
	if tok, ok := pal[hex]; ok {
		return tok, true
	}
	return hex, true
}

// diviAlign maps Divi's text_orientation to the builder's ta values.
var diviAlign = map[string]string{"left": "left", "center": "center", "right": "right", "justified": "justify"}

// diviStyle converts the style attributes of a section, row, column or module
// to a builder style map (breakpoint -> key -> value). mediaPath resolves a
// source image URL to a Hatamoto media path ("" when unknown). dropped counts
// the values that did not map or did not validate. It returns nil when
// nothing maps, so the node carries no "s".
func diviStyle(a map[string]string, pal diviPalette, mediaPath func(string) string) (s map[string]map[string]string, dropped int) {
	set := func(bp, key, val string) {
		if err := builder.ValidateStyleValue(key, val); err != nil {
			dropped++
			return
		}
		if s == nil {
			s = map[string]map[string]string{}
		}
		if s[bp] == nil {
			s[bp] = map[string]string{}
		}
		s[bp][key] = val
	}
	colour := func(key, attr string) {
		v := strings.TrimSpace(a[attr])
		if v == "" {
			return
		}
		if c, ok := diviColor(v, pal); ok {
			set("base", key, c)
		} else {
			dropped++
		}
	}
	colour("bg", "background_color")
	// Some modules use text_color for a light/dark switch, not a colour.
	if v := strings.ToLower(strings.TrimSpace(a["text_color"])); v != "light" && v != "dark" {
		colour("color", "text_color")
	}
	if v := strings.TrimSpace(a["background_image"]); v != "" {
		p := ""
		if mediaPath != nil {
			p = mediaPath(v)
		}
		if p == "" || builder.ValidateStyleValue("bgimg", p) != nil {
			dropped++
		} else {
			set("base", "bgimg", p)
			set("base", "bgsize", "cover")
		}
	}
	if v := strings.ToLower(strings.TrimSpace(a["text_orientation"])); v != "" {
		if ta, ok := diviAlign[v]; ok {
			set("base", "ta", ta)
		} else {
			dropped++
		}
	}
	for _, p := range []struct{ attr, bp string }{
		{"custom_padding", "base"}, {"custom_padding_tablet", "md"}, {"custom_padding_phone", "sm"},
	} {
		parts := strings.Split(a[p.attr], "|")
		for i, key := range []string{"pt", "pr", "pb", "pl"} {
			if i >= len(parts) || strings.TrimSpace(parts[i]) == "" {
				continue
			}
			if sp, ok := diviSpace(parts[i]); ok {
				set(p.bp, key, sp)
			} else {
				dropped++
			}
		}
	}
	return s, dropped
}
