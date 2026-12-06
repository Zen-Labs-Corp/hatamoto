package wpimport

import "hatamoto.dev/core/internal/designprofile"

// DesignInput is the raw design data a source read. It is not persisted: a
// resumed run reads the source again.
type DesignInput struct {
	ThemeSlug, ThemeTemplate, ThemeName string
	BlockTheme                          bool
	// GlobalStyles is the theme's global styles body; UserStyles is the
	// site owner's layer on top of it.
	GlobalStyles []byte
	UserStyles   []byte
	ElementorKit string // _elementor_page_settings of the active Elementor kit (WXR)
	// LogoURL and IconURL are the site logo and site icon, resolved from their
	// media ids.
	LogoURL, IconURL   string
	LogoMime, IconMime string
}

// DesignResult is the look of the old site and how it was found. It is stored
// in the run report.
type DesignResult struct {
	Profile designprofile.Profile `json:"profile"`
	// Source is "global-styles", "static" or "preset", joined by "+".
	Source string `json:"source"`
	// Logo and Icon are "imported", "kept" or "not found".
	Logo string `json:"logo,omitzero"`
	Icon string `json:"icon,omitzero"`
	// Notes are approximations and read failures. They never go to Result.Warnings.
	Notes []string `json:"notes,omitempty"`
}
