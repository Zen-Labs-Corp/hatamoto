package wpimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/render"
)

// The markers around the generated rules in Theme > Additional CSS. The start
// holds a check sum of what is between them: rules the owner changed are left
// alone on the next import.
const (
	paletteStart = "/* Colours of the old WordPress theme, written by the import ("
	paletteEnd   = "/* End of the colours of the old WordPress theme */"
)

// Ink on a block's own background, which stays the same in dark mode, and the
// default theme's page in dark mode.
const (
	paletteInkDark  = "#141417"
	paletteInkLight = "#ffffff"
	paletteDarkPage = "#111114"
)

// paletteCSS defines the palette classes the imported bodies use. The rules
// are !important, as WordPress writes them: the class is the owner's choice for
// that block and wins over the theme.
func paletteCSS(uses []paletteUse, p *Palette) string {
	var b strings.Builder
	filled := false
	for _, u := range uses {
		v, ok := p.value(u)
		if !ok {
			continue
		}
		c := "." + u.class()
		filled = filled || u.Kind == paletteBackground || u.Kind == paletteGradient
		switch u.Kind {
		case paletteText:
			fmt.Fprintf(&b, "%s { color: %s !important; }\n", c, v)
			fmt.Fprintf(&b, ".wp-block-button.is-style-outline .wp-block-button__link%s { border-color: %s; }\n", c, v)
			if hex, ok := cssRGB(v); ok && contrast(hex, paletteDarkPage) < 3 {
				// Dark text on the page itself: in dark mode it follows the page.
				fmt.Fprintf(&b, "[data-theme=\"dark\"] %s:not(.has-background, .has-background *, .wp-block-cover *) { color: inherit !important; }\n", c)
			}
		case paletteBackground:
			fmt.Fprintf(&b, "%s { background-color: %s !important; }\n", c, v)
			fmt.Fprintf(&b, ".wp-block-button__link%s, .wp-block-separator%s { border-color: %s; }\n", c, c, v)
			if hex, ok := cssRGB(v); ok {
				ink := paletteInkDark
				if contrast(hex, paletteInkLight) > contrast(hex, paletteInkDark) {
					ink = paletteInkLight
					// The link colour of the theme is made for a light page.
					fmt.Fprintf(&b, "%s a:not(.wp-block-button__link) { color: inherit; }\n", c)
				}
				fmt.Fprintf(&b, "%s:not(.has-text-color) { color: %s; }\n", c, ink)
			}
		case paletteBorder:
			fmt.Fprintf(&b, "%s { border-color: %s !important; }\n", c, v)
		case paletteGradient:
			fmt.Fprintf(&b, "%s { background: %s !important; }\n", c, v)
		}
	}
	if filled { // the room WordPress gives a paragraph on a background
		b.WriteString("p.has-background { padding: 1.25em 2.375em; }\n")
	}
	return b.String()
}

// contrast is the WCAG contrast ratio of two "#rrggbb" colours.
func contrast(a, b string) float64 {
	lum := func(hex string) float64 {
		var l float64
		for i, w := range []float64{0.2126, 0.7152, 0.0722} {
			n, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
			c := float64(n) / 255
			if c <= 0.04045 {
				c /= 12.92
			} else {
				c = math.Pow((c+0.055)/1.055, 2.4)
			}
			l += w * c
		}
		return l
	}
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func paletteSum(rules string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rules)))
	return hex.EncodeToString(sum[:4])
}

// paletteBlock wraps the rules in their markers.
func paletteBlock(rules string) string {
	return paletteStart + paletteSum(rules) + ") */\n" + strings.TrimSpace(rules) + "\n" + paletteEnd + "\n"
}

// cutPaletteBlock takes the block of an earlier import out of css. changed is
// true when somebody edited the rules since.
func cutPaletteBlock(css string) (rest, block string, changed bool) {
	i := strings.Index(css, paletteStart)
	if i < 0 {
		return css, "", false
	}
	j := strings.Index(css[i:], paletteEnd)
	if j < 0 {
		return css, "", false // the end marker is gone: not ours to touch any more
	}
	block = css[i : i+j]
	rest = strings.TrimSuffix(css[:i], "\n") + strings.TrimPrefix(css[i+j+len(paletteEnd):], "\n")
	sum, rules, _ := strings.Cut(strings.TrimPrefix(block, paletteStart), ") */")
	return rest, block + paletteEnd + "\n", sum != paletteSum(rules)
}

func (r *Runner) additionalCSS(ctx context.Context) (string, error) {
	r.d.Site.Invalidate()
	cfg, err := r.d.Site.Get(ctx)
	if err != nil {
		return "", err
	}
	return render.AdditionalCSS(cfg.ThemeExtra), nil
}

// importStyles stores the old site's custom CSS and then the palette rules
// behind it. The rules of an earlier run are taken out first, so that the
// custom CSS is compared and replaced as if they were not there.
func (r *Runner) importStyles(ctx context.Context) {
	uses := dumpPalette(r.dump)
	have, err := r.additionalCSS(ctx)
	rest, block, changed := cutPaletteBlock(have)
	if err != nil || (len(uses) == 0 && block == "") {
		r.importCustomCSS(ctx)
		return
	}
	if block != "" && !changed {
		if err := r.d.Site.PatchThemeExtra(ctx, render.AdditionalCSSKey, customCSSValue(rest)); err != nil {
			r.setPaletteStatus("not updated: " + err.Error())
			return
		}
	}
	r.importCustomCSS(ctx)
	if _, w := paletteNotes(r.dump); w != "" {
		r.res.Warnings = append(r.res.Warnings, w)
	}

	if !changed {
		rules := paletteCSS(uses, r.dump.Palette)
		if rules == "" {
			return
		}
		block = paletteBlock(rules)
	}
	css, err := r.additionalCSS(ctx)
	if err == nil && !strings.Contains(css, paletteStart) {
		if css = strings.TrimRight(css, "\n"); css != "" {
			css += "\n\n"
		}
		css += block
		if issue := render.ValidateCustomCSS(css); issue != nil {
			err = issue
		} else {
			err = r.d.Site.PatchThemeExtra(ctx, render.AdditionalCSSKey, customCSSValue(css))
		}
	}
	switch {
	case err != nil:
		r.setPaletteStatus("not stored: " + err.Error())
		r.res.Warnings = append(r.res.Warnings, "the colours of the old theme were not stored: "+err.Error())
	case changed:
		r.setPaletteStatus("the rules in Theme > Additional CSS were changed here since the last import, so they were kept")
	default:
		r.setPaletteStatus(fmt.Sprintf("%s kept as rules in Theme > Additional CSS", plural(paletteFound(uses, r.dump.Palette), "colour", "colours")))
	}
}

// paletteFound counts the palette entries in use whose colour is known.
func paletteFound(uses []paletteUse, p *Palette) int {
	seen := map[string]bool{}
	for _, u := range uses {
		if v, ok := p.value(u); ok {
			seen[u.Slug+"\x00"+v] = true
		}
	}
	return len(seen)
}

// reportPaletteKept says that a site with content of its own keeps its
// Additional CSS, so the palette classes have no colour here.
func (r *Runner) reportPaletteKept(have string) {
	uses := dumpPalette(r.dump)
	if len(uses) == 0 || strings.Contains(have, paletteStart) {
		return
	}
	r.setPaletteStatus("not set: this site has content, so its Additional CSS is kept")
	r.res.Warnings = append(r.res.Warnings, "imported items use colours of the old WordPress theme. This site has content, so its Theme > Additional CSS was kept and those colours do not show; give the blocks a colour in the editor.")
}

func (r *Runner) setPaletteStatus(s string) {
	if r.res.Report != nil {
		r.res.Report.ThemeColours = s
	}
	r.say("settings", "colours of the old theme: %s", s)
}
