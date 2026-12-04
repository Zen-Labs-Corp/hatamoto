package designprofile

import (
	_ "embed"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/jsonx"
)

//go:embed presets.json
var presetsJSON []byte

// Preset is the approximate default look of a well-known WordPress theme. Callers use it
// to fill gaps with Profile.Fill: values read from the live site always win.
type Preset struct {
	Name            string
	Profile         Profile
	Vars            map[string][]string // Colors field (lower-case json name) -> CSS custom properties to read
	FooterSelectors []string            // class fragments of the theme's footer widget columns
}

type presetRow struct {
	Name            string              `json:"name"`
	Header          string              `json:"header"`
	FooterColumns   int                 `json:"footer_columns"`
	ContainerPx     int                 `json:"container_px"`
	Colors          Colors              `json:"colors"`
	BodyFont        string              `json:"body_font"`
	HeadingFont     string              `json:"heading_font"`
	Vars            map[string][]string `json:"vars"`
	FooterSelectors []string            `json:"footer_selectors"`
}

var loadPresets = sync.OnceValue(func() map[string]Preset {
	var rows map[string]presetRow
	if err := jsonx.Unmarshal(presetsJSON, &rows); err != nil {
		panic("designprofile: presets.json: " + err.Error())
	}
	out := make(map[string]Preset, len(rows))
	for slug, r := range rows {
		p := Profile{
			Theme: r.Name, ThemeSlug: slug, Colors: r.Colors, Header: r.Header,
			FooterColumns: r.FooterColumns, ContainerPx: r.ContainerPx,
		}
		if r.BodyFont != "" {
			p.BodyFont = Font{Family: r.BodyFont, Provider: "google"}
		}
		if r.HeadingFont != "" {
			p.HeadingFont = Font{Family: r.HeadingFont, Provider: "google"}
		}
		out[slug] = Preset{Name: r.Name, Profile: p, Vars: r.Vars, FooterSelectors: r.FooterSelectors}
	}
	return out
})

// PresetFor returns the preset of a theme slug (case-insensitive). For a child theme pass
// the slug of its parent (the Template header).
func PresetFor(slug string) (Preset, bool) {
	p, ok := loadPresets()[strings.ToLower(strings.TrimSpace(slug))]
	return p, ok
}
