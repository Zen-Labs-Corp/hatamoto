package wpimport

import (
	"errors"
	"fmt"

	"hatamoto.dev/core/internal/designprofile"
)

// elementorKitMax caps one kit's _elementor_page_settings before it is decoded.
const elementorKitMax = 256 << 10

// ProfileFromElementorKit reads an Elementor kit's _elementor_page_settings (PHP serialized):
// system_colors [{_id: primary|secondary|text|accent, color}] -> Colors.Primary/Accent(accent, else secondary)/Text;
// system_typography [{_id: primary, typography_font_family}] -> HeadingFont.Family; _id text -> BodyFont.Family.
// Colours go through designprofile.NormalizeHex. Oversized or malformed input is an error.
func ProfileFromElementorKit(settings string) (designprofile.Profile, []string, error) {
	var p designprofile.Profile
	if len(settings) > elementorKitMax {
		return p, nil, errors.New("elementor kit: settings too large")
	}
	v, err := phpUnserialize(settings)
	if err != nil {
		return p, nil, fmt.Errorf("elementor kit: %w", err)
	}
	if _, ok := v.(*phpArray); !ok {
		return p, nil, errors.New("elementor kit: unexpected shape")
	}
	colors := map[string]string{}
	if list, ok := phpGet(v, "system_colors").(*phpArray); ok {
		for _, k := range list.Keys {
			e := list.Vals[k]
			if id := phpText(e, "_id"); id != "" {
				colors[id] = designprofile.NormalizeHex(phpText(e, "color"))
			}
		}
	}
	fonts := map[string]string{}
	if list, ok := phpGet(v, "system_typography").(*phpArray); ok {
		for _, k := range list.Keys {
			e := list.Vals[k]
			if id := phpText(e, "_id"); id != "" {
				fonts[id] = capRunes(stripControls(phpText(e, "typography_font_family")), fontNameMax)
			}
		}
	}
	p.Colors.Primary = colors["primary"]
	p.Colors.Accent = firstNonEmpty(colors["accent"], colors["secondary"])
	p.Colors.Text = colors["text"]
	p.HeadingFont.Family = fonts["primary"]
	p.BodyFont.Family = fonts["text"]
	return p, nil, nil
}
