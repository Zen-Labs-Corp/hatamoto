package wpimport

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/designprofile"
)

func staticFixture(t *testing.T, dir string) (StaticPage, designprofile.Profile, []string) {
	t.Helper()
	base, _ := url.Parse("http://old.example.test/")
	pg := ParseHomepage(readDesignFixture(t, dir+"/home.html"), base)
	p, notes := ProfileFromStatic(pg, []string{string(readDesignFixture(t, dir+"/style.css"))})
	return pg, p, notes
}

func TestStaticAstraFixture(t *testing.T) {
	pg, p, _ := staticFixture(t, "classic-astra")
	if pg.ThemeSlug != "astra" || p.ThemeSlug != "astra" || p.Theme != "Astra" {
		t.Errorf("theme slug %q profile %q/%q", pg.ThemeSlug, p.ThemeSlug, p.Theme)
	}
	if len(pg.Stylesheets) != 1 || !strings.Contains(pg.Stylesheets[0], "/themes/astra/style.css") {
		t.Errorf("only the same-origin stylesheet is kept: %v", pg.Stylesheets)
	}
	if pg.LogoURL != "http://old.example.test/wp-content/uploads/logo.png" || pg.IconURL != "http://old.example.test/wp-content/uploads/icon-32.png" {
		t.Errorf("logo %q icon %q", pg.LogoURL, pg.IconURL)
	}
	if p.Header != "logo-left" || p.FooterColumns != 3 || p.Sidebar {
		t.Errorf("header %q footer %d sidebar %v", p.Header, p.FooterColumns, p.Sidebar)
	}
	c := p.Colors
	if c.Primary != "#1e6fd9" || c.Accent != "#f59e0b" || c.Text != "#1f2937" || c.Background != "#ffffff" {
		t.Errorf("colours %+v", c)
	}
	if p.BodyFont.Family != "Inter" || p.BodyFont.Provider != "google" || p.HeadingFont.Family != "Merriweather" {
		t.Errorf("fonts body %+v heading %+v", p.BodyFont, p.HeadingFont)
	}
	if p.ContainerPx != 1240 || p.ButtonRadiusPx != 4 || !p.ButtonRadiusSet {
		t.Errorf("container %d radius %d", p.ContainerPx, p.ButtonRadiusPx)
	}
}

func TestStaticGeneratePressFixture(t *testing.T) {
	pg, p, notes := staticFixture(t, "classic-generatepress")
	if !pg.Adobe || p.ThemeSlug != "generatepress" {
		t.Errorf("adobe %v slug %q", pg.Adobe, p.ThemeSlug)
	}
	if p.Header != "centered" || p.FooterColumns != 4 {
		t.Errorf("header %q footer %d", p.Header, p.FooterColumns)
	}
	if p.BodyFont != (designprofile.Font{Family: "Proxima Nova", Provider: "adobe"}) {
		t.Errorf("body font %+v", p.BodyFont)
	}
	if p.Colors.Primary != "#1e6fd9" || p.Colors.Accent != "#f59e0b" || p.Colors.Text != "#1f2937" {
		t.Errorf("colours %+v", p.Colors)
	}
	if !p.ButtonRadiusSet || p.ButtonRadiusPx != 0 {
		t.Errorf("a detected 0px radius must be kept: %d/%v", p.ButtonRadiusPx, p.ButtonRadiusSet)
	}
	if p.ContainerPx != 1200 {
		t.Errorf("container %d (a percentage inside @media is not px)", p.ContainerPx)
	}
	if pg.IconURL != "http://old.example.test/favicon.ico" {
		t.Errorf("icon %q", pg.IconURL)
	}
	_ = notes
}

func TestStaticPresetFillsGapsOnly(t *testing.T) {
	// No stylesheet read: everything not in the markup comes from the preset.
	base, _ := url.Parse("http://old.example.test/")
	pg := ParseHomepage([]byte(`<link rel="stylesheet" href="/wp-content/themes/astra/style.css">
<header class="site-header"><div class="site-branding"></div></header>
<footer><div class="footer-widget-area"></div><div class="footer-widget-area"></div><div class="footer-widget-area"></div></footer>`), base)
	p, notes := ProfileFromStatic(pg, nil)
	preset, _ := designprofile.PresetFor("astra")
	if p.Colors.Primary != preset.Profile.Colors.Primary || p.Header != "logo-left" || len(notes) != 1 {
		t.Errorf("preset fill: %+v notes %v", p, notes)
	}
}

func TestStaticChildThemeUsesTemplatePreset(t *testing.T) {
	base, _ := url.Parse("http://old.example.test/")
	pg := ParseHomepage([]byte(`<link rel="stylesheet" href="/wp-content/themes/shop-child/style.css">`), base)
	css := "/*\nTheme Name: Shop Child\nTemplate: astra\n*/\nbody{color:#222}"
	p, _ := ProfileFromStatic(pg, []string{css})
	if p.ThemeSlug != "shop-child" || p.Theme != "Astra" || p.Colors.Text != "#222222" || p.FooterColumns != 3 {
		t.Errorf("child theme profile %+v", p)
	}
}

func TestStaticHostileInputIsBounded(t *testing.T) {
	base, _ := url.Parse("http://old.example.test/")
	start := time.Now()
	ParseHomepage([]byte(strings.Repeat("<div", 700_000)), base)
	ParseHomepage([]byte("<header class=\""+strings.Repeat("a ", 2<<20)), base)
	for name, css := range map[string]string{
		"comments":   strings.Repeat("/*", 600_000),
		"nested":     strings.Repeat("/*/**/", 200_000),
		"braces":     strings.Repeat("{", 1<<20),
		"at-rules":   strings.Repeat("@media a{", 100_000),
		"selectors":  strings.Repeat("a{}", 300_000),
		"var-cycle":  ":root{--a:var(--b);--b:var(--a)} body{color:var(--a)}",
		"unclosed":   "body{color:red",
		"font-face":  strings.Repeat("@font-face{", 100_000),
		"keyframes":  "@keyframes x{0%{a:b}",
		"huge-value": "body{color:" + strings.Repeat("rgb(", 400_000) + "}",
	} {
		pg := StaticPage{}
		ProfileFromStatic(pg, []string{css})
		_ = name
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("hostile input took %v", d)
	}
}

// Classic themes print the Customizer colours in inline <style> blocks; a block after
// the linked stylesheet wins over it.
func TestStaticReadsInlineStyleBlocks(t *testing.T) {
	base, _ := url.Parse("http://old.example.test/")
	page := `<link rel="stylesheet" href="/wp-content/themes/astra/style.css">
<style id="astra-theme-css-inline-css">:root{--ast-global-color-0:#1e6fd9;--ast-global-color-3:#1f2937}</style>
<style>body{background-color:#fafafa}</style>`
	pg := ParseHomepage([]byte(page), base)
	if len(pg.InlineStyles) != 2 {
		t.Fatalf("inline styles %q", pg.InlineStyles)
	}
	linked := ":root{--ast-global-color-0:#111111} body{color:var(--ast-global-color-3)} body{background-color:#000000}"
	p, _ := ProfileFromStatic(pg, []string{linked})
	if p.Colors.Primary != "#1e6fd9" || p.Colors.Text != "#1f2937" || p.Colors.Background != "#fafafa" {
		t.Errorf("the later inline colours must win: %+v", p.Colors)
	}

	big := strings.Repeat("<style>"+strings.Repeat("a", 600_000)+"</style>", 5)
	total := 0
	for _, b := range ParseHomepage([]byte(big), base).InlineStyles {
		total += len(b)
	}
	if total > staticCSSMax {
		t.Errorf("inline styles total %d bytes, cap %d", total, staticCSSMax)
	}
}

// The default Astra and Kadence headers carry a "no-center" class; that is a logo-left header.
func TestStaticHeaderMatchesWholeClassTokens(t *testing.T) {
	base, _ := url.Parse("http://old.example.test/")
	for name, tc := range map[string]struct{ header, want string }{
		"astra-no-center":   {`<header class="site-header"><div class="ast-builder-grid-row ast-builder-grid-row-no-center"><div class="site-branding"></div></div></header>`, "logo-left"},
		"kadence-no-center": {`<header id="masthead" class="site-header"><div class="site-header-row site-header-row-no-center"><div class="site-branding"></div></div></header>`, "logo-left"},
		"text-utility":      {`<header class="site-header"><p class="text-center"></p><div class="custom-logo-link"></div></header>`, "logo-left"},
		"block-text-align":  {`<header class="site-header has-text-align-center"><div class="custom-logo-link"></div></header>`, "logo-left"},
		"block-justify":     {`<header class="site-header"><div class="is-content-justification-center"></div><div class="custom-logo-link"></div></header>`, "logo-left"},
		"elementor-align":   {`<header class="site-header"><div class="elementor-align-center"></div><div class="custom-logo-link"></div></header>`, "logo-left"},
		"generatepress":     {`<header class="site-header header-center"></header>`, "centered"},
		"kadence-centered":  {`<header class="site-header site-header-centered"></header>`, "centered"},
		"astra-aligned":     {`<header class="header-aligned-center"></header>`, "centered"},
	} {
		pg := ParseHomepage([]byte(tc.header), base)
		if p, _ := ProfileFromStatic(pg, nil); p.Header != tc.want {
			t.Errorf("%s: header %q, want %q", name, p.Header, tc.want)
		}
	}
}

// Core's compatibility block prints before the theme sheet and must not set the look; the
// document order decides between the sheets that remain.
func TestStaticSkipsCoreInlineStylesAndKeepsDocumentOrder(t *testing.T) {
	base, _ := url.Parse("http://old.example.test/")
	page := `<style id="classic-theme-styles-inline-css">.wp-block-button__link{background-color:#32373c;border-radius:9999px}</style>
<style id="wp-block-library-theme-inline-css">.wp-block-button__link{background-color:#32373c;border-radius:9999px}</style>
<link rel="stylesheet" href="/wp-content/themes/custom/style.css">`
	pg := ParseHomepage([]byte(page), base)
	if len(pg.InlineStyles) != 0 {
		t.Fatalf("core blocks must be skipped: %q", pg.InlineStyles)
	}
	theme := ".wp-block-button__link{background-color:#c0392b;border-radius:4px}"
	p, _ := ProfileFromStatic(pg, []string{theme})
	if p.Colors.Primary != "#c0392b" || p.ButtonRadiusPx != 4 {
		t.Errorf("theme button read as %q, %dpx", p.Colors.Primary, p.ButtonRadiusPx)
	}

	// An unknown block ahead of the sheet loses to it; one after it wins.
	for name, tc := range map[string]struct{ page, want string }{
		"before": {`<style>button{background:#111111}</style><link rel="stylesheet" href="/wp-content/themes/custom/style.css">`, "#c0392b"},
		"after":  {`<link rel="stylesheet" href="/wp-content/themes/custom/style.css"><style>button{background:#111111}</style>`, "#111111"},
	} {
		pg := ParseHomepage([]byte(tc.page), base)
		if p, _ := ProfileFromStatic(pg, []string{theme}); p.Colors.Primary != tc.want {
			t.Errorf("%s: primary %q, want %q", name, p.Colors.Primary, tc.want)
		}
	}
}
