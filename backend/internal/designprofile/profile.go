// Package designprofile describes how an imported site looks (colours, fonts, header, footer)
// and maps that onto theme settings declared by a settings contract. Pure: no DB, no network.
package designprofile

import (
	"regexp"
	"strconv"
	"strings"
)

// Colors are "#rrggbb" lower-case values, or "" when unknown.
type Colors struct {
	Primary    string `json:"primary,omitzero"`
	Accent     string `json:"accent,omitzero"`
	Text       string `json:"text,omitzero"`
	Background string `json:"background,omitzero"`
	HeaderBG   string `json:"header_bg,omitzero"`
	FooterBG   string `json:"footer_bg,omitzero"`
}

// Font is a detected font family and where it was served from.
type Font struct {
	Family   string `json:"family,omitzero"`   // as detected, e.g. "Proxima Nova"
	Provider string `json:"provider,omitzero"` // "google" | "adobe" | "system" | "self" | ""
}

// Profile is the look of a source site. It is persisted inside the import run report.
type Profile struct {
	Theme         string `json:"theme,omitzero"` // source theme display name, e.g. "Astra"
	ThemeSlug     string `json:"theme_slug,omitzero"`
	Colors        Colors `json:"colors"`
	HeadingFont   Font   `json:"heading_font"`
	BodyFont      Font   `json:"body_font"`
	Header        string `json:"header,omitzero"`         // logo-left | centered | topbar | transparent
	FooterColumns int    `json:"footer_columns,omitzero"` // 0 = unknown
	Sidebar       bool   `json:"sidebar,omitzero"`
	ContainerPx   int    `json:"container_px,omitzero"`

	ButtonRadiusPx  int  `json:"button_radius_px,omitzero"`
	ButtonRadiusSet bool `json:"button_radius_set,omitzero"` // tells a detected 0px (square) from unknown

	Dark     bool   `json:"dark,omitzero"`
	SiteType string `json:"site_type,omitzero"` // packages.SiteTypes vocabulary: blog | business | ...
}

var (
	hex6Re = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	hex3Re = regexp.MustCompile(`^#[0-9a-f]{3}$`)
	rgbRe  = regexp.MustCompile(`^rgba?\(\s*(\d{1,3})\s*[, ]\s*(\d{1,3})\s*[, ]\s*(\d{1,3})\s*(?:[,/]\s*([0-9.]+%?)\s*)?\)$`)
)

// NormalizeHex turns "#ABC", "#AABBCC", "rgb(30,111,217)" or an opaque "rgba(…, 1)" into
// "#rrggbb". Anything else (including a translucent colour) gives "".
func NormalizeHex(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch {
	case hex6Re.MatchString(s):
		return s
	case hex3Re.MatchString(s):
		return "#" + strings.Repeat(s[1:2], 2) + strings.Repeat(s[2:3], 2) + strings.Repeat(s[3:4], 2)
	}
	m := rgbRe.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	if a := m[4]; a != "" && a != "1" && a != "1.0" && a != "100%" {
		return ""
	}
	out := "#"
	for _, c := range m[1:4] {
		n, err := strconv.Atoi(c)
		if err != nil || n > 255 {
			return ""
		}
		out += string("0123456789abcdef"[n>>4]) + string("0123456789abcdef"[n&15])
	}
	return out
}

// Fill sets only the zero fields of p from from (gap filling for static and preset values).
func (p *Profile) Fill(from Profile) {
	fillStr(&p.Theme, from.Theme)
	fillStr(&p.ThemeSlug, from.ThemeSlug)
	fillStr(&p.Colors.Primary, from.Colors.Primary)
	fillStr(&p.Colors.Accent, from.Colors.Accent)
	fillStr(&p.Colors.Text, from.Colors.Text)
	fillStr(&p.Colors.Background, from.Colors.Background)
	fillStr(&p.Colors.HeaderBG, from.Colors.HeaderBG)
	fillStr(&p.Colors.FooterBG, from.Colors.FooterBG)
	if p.HeadingFont == (Font{}) {
		p.HeadingFont = from.HeadingFont
	}
	if p.BodyFont == (Font{}) {
		p.BodyFont = from.BodyFont
	}
	fillStr(&p.Header, from.Header)
	if p.FooterColumns == 0 {
		p.FooterColumns = from.FooterColumns
	}
	p.Sidebar = p.Sidebar || from.Sidebar
	if p.ContainerPx == 0 {
		p.ContainerPx = from.ContainerPx
	}
	if !p.ButtonRadiusSet && from.ButtonRadiusSet {
		p.ButtonRadiusPx, p.ButtonRadiusSet = from.ButtonRadiusPx, true
	}
	p.Dark = p.Dark || from.Dark
	fillStr(&p.SiteType, from.SiteType)
}

func fillStr(dst *string, v string) {
	if *dst == "" {
		*dst = v
	}
}

// Empty reports whether nothing about the look was detected.
func (p Profile) Empty() bool { return p == Profile{} }
