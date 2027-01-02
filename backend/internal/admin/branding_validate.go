package admin

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/siteconfig"
)

const (
	brandMaxName    = 60
	brandMaxManaged = 80
	brandMaxURL     = 300
)

var (
	// brandLogoRx accepts a raster file of the media library only: a same-origin
	// path, never an absolute or data: URL, and never an SVG.
	brandLogoRx   = regexp.MustCompile(`^/media/[A-Za-z0-9._/-]+\.(?i:png|jpe?g|webp)$`)
	brandAccentRx = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// validateBranding reads the branding form. The returned value carries what
// was submitted (accent lowercased) so the page can show it again; errs is
// empty when it may be stored. The accent must pass the declared contrast
// pairs (a11y.CheckAccent) in both themes.
func validateBranding(form url.Values, tokensCSS string, l i18n.Localizer) (b siteconfig.AdminBrand, errs []ui.FieldError) {
	get := func(k string) string { return strings.TrimSpace(form.Get(k)) }
	fail := func(id, label, msg string) { errs = append(errs, ui.FieldError{ID: id, Label: label, Message: msg}) }

	b.Name = get("name")
	if utf8.RuneCountInString(b.Name) > brandMaxName || strings.IndexFunc(b.Name, unicode.IsControl) >= 0 {
		fail("name", l.T(msgBrandingName), l.T(msgBrandingErrMaxLine, i18n.A("max", strconv.Itoa(brandMaxName))))
	}

	b.LogoURL = get("logo")
	if form.Get("remove_logo") != "" {
		b.LogoURL = ""
	}
	if b.LogoURL != "" && !brandLogoRx.MatchString(b.LogoURL) {
		fail("logo", l.T(msgBrandingLogo), l.T(msgBrandingErrLogo))
	}

	b.Accent = strings.ToLower(get("accent"))
	switch {
	case b.Accent == "":
	case !brandAccentRx.MatchString(b.Accent):
		fail("accent", l.T(msgBrandingAccent), l.T(msgBrandingErrAccent))
	default:
		if _, issues := a11y.CheckAccent(tokensCSS, b.Accent); len(issues) > 0 {
			surface, tinted := a11y.LightBackgrounds(tokensCSS, b.Accent)
			fail("accent", l.T(msgBrandingAccent), l.T(msgBrandingErrAccentLight, i18n.A("surface", ratioText(surface)), i18n.A("tinted", ratioText(tinted))))
		}
	}

	b.ManagedText = get("managed_text")
	if utf8.RuneCountInString(b.ManagedText) > brandMaxManaged || strings.IndexFunc(b.ManagedText, unicode.IsControl) >= 0 {
		fail("managed-text", l.T(msgBrandingManagedText), l.T(msgBrandingErrMaxLine, i18n.A("max", strconv.Itoa(brandMaxManaged))))
	}

	b.ManagedURL = get("managed_url")
	if b.ManagedURL != "" {
		switch u, err := url.Parse(b.ManagedURL); {
		case len(b.ManagedURL) > brandMaxURL:
			fail("managed-url", l.T(msgBrandingManagedURL), l.T(msgBrandingErrMax, i18n.A("max", strconv.Itoa(brandMaxURL))))
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
			fail("managed-url", l.T(msgBrandingManagedURL), l.T(msgBrandingErrManagedURL))
		case b.ManagedText == "":
			fail("managed-text", l.T(msgBrandingManagedText), l.T(msgBrandingErrManagedLinkText))
		}
	}
	return b, errs
}

// ratioText prints a contrast ratio to one decimal. A ratio below the 4.5
// minimum that would round up to it is truncated instead, so a failing ratio
// never reads as the minimum itself.
func ratioText(r float64) string {
	if r < 4.5 && r >= 4.45 {
		r = 4.4
	}
	return fmt.Sprintf("%.1f", r)
}
