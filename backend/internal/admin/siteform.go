package admin

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/siteconfig"
)

// siteForm is the site identity the wizard and Settings > Site both edit.
type siteForm struct {
	Name, URL, Language, Timezone string
}

func siteFormFrom(c *siteconfig.Config) siteForm {
	f := siteForm{Name: c.CompanyName, URL: c.PublicBaseURL, Language: c.Language, Timezone: c.Timezone}
	if f.Language == "" {
		f.Language = "en"
	}
	if f.Timezone == "" {
		f.Timezone = "UTC"
	}
	return f
}

// validate is validateIn in English (the setup wizard, not converted yet).
func (f *siteForm) validate() map[string]string { return f.validateIn(adminEnglish()) }

// maxChars is the "use at most n characters" error; n is always over 1, so no plural.
func maxChars(l i18n.Localizer, n int) string {
	return l.T(msgGeneralErrMaxChars, i18n.A("max", strconv.Itoa(n)))
}

// validateIn returns field errors keyed by field name, worded in l; f is normalised in place.
func (f *siteForm) validateIn(l i18n.Localizer) map[string]string {
	errs := map[string]string{}
	f.Name = strings.TrimSpace(f.Name)
	switch n := utf8.RuneCountInString(f.Name); {
	case n == 0:
		errs["name"] = l.T(msgGeneralErrSiteName)
	case n > 120:
		errs["name"] = maxChars(l, 120)
	}
	f.URL = strings.TrimRight(strings.TrimSpace(f.URL), "/")
	if f.URL != "" {
		u, err := url.Parse(f.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.User != nil {
			errs["url"] = l.T(msgGeneralErrSiteURL)
		}
	}
	if tag, err := language.Parse(strings.TrimSpace(f.Language)); err != nil || tag == language.Und {
		errs["language"] = l.T(msgGeneralErrChooseLanguage)
	} else {
		f.Language = tag.String()
	}
	if _, err := time.LoadLocation(strings.TrimSpace(f.Timezone)); err != nil || strings.TrimSpace(f.Timezone) == "" {
		errs["timezone"] = l.T(msgGeneralErrChooseTimezone)
	} else {
		f.Timezone = strings.TrimSpace(f.Timezone)
	}
	return errs
}

func (a *Admin) saveSite(ctx context.Context, f siteForm) error {
	_, err := a.deps.Site.Update(ctx, siteconfig.UpdateInput{
		CompanyName: &f.Name, PublicBaseURL: &f.URL, Language: &f.Language, Timezone: &f.Timezone,
	})
	return err
}

func validBrandColor(v string) bool { return v != "" && render.ValidColor(v) }

// languageTags are the offered site languages, written as one list so the
// options are generated rather than enumerated; labels come from the CLDR names
// (the language in itself, then in English).
const languageTags = "en es fr de it pt nl sv da nb fi pl cs hu ro el tr ru uk ar he hi id vi th ja ko zh"

var languages = func() []ui.Option {
	var out []ui.Option
	for _, t := range strings.Fields(languageTags) {
		tag := language.MustParse(t)
		self, english := display.Self.Name(tag), display.English.Languages().Name(tag)
		label := self
		if self != english {
			label = self + " (" + english + ")"
		}
		out = append(out, ui.Option{Value: tag.String(), Label: label})
	}
	return out
}()

// timezones are the offered site time zones: at least one for every set of
// clock rules a sizeable place follows (no summer time, a half or quarter
// hour, its own change dates), so no site has to pick a neighbour that is an
// hour off for part of the year. An unlisted zone still validates.
var timezones = []string{
	"UTC", "Europe/London", "Europe/Dublin", "Europe/Lisbon", "Atlantic/Azores", "Europe/Paris", "Europe/Berlin", "Europe/Madrid", "Europe/Rome",
	"Europe/Amsterdam", "Europe/Stockholm", "Europe/Warsaw", "Europe/Athens", "Europe/Helsinki", "Europe/Istanbul", "Europe/Moscow",
	"Africa/Casablanca", "Atlantic/Cape_Verde", "Africa/Cairo", "Africa/Lagos", "Africa/Johannesburg", "Africa/Nairobi",
	"Asia/Tehran", "Asia/Dubai", "Asia/Kabul", "Asia/Karachi", "Asia/Kolkata", "Asia/Kathmandu",
	"Asia/Dhaka", "Asia/Yangon", "Asia/Bangkok", "Asia/Jakarta", "Asia/Singapore", "Asia/Hong_Kong", "Asia/Shanghai", "Asia/Manila", "Asia/Seoul",
	"Asia/Tokyo", "Australia/Perth", "Australia/Darwin", "Australia/Adelaide", "Australia/Brisbane", "Australia/Sydney", "Australia/Hobart",
	"Pacific/Noumea", "Pacific/Fiji", "Pacific/Auckland", "Pacific/Tongatapu", "America/St_Johns",
	"America/Halifax", "America/New_York", "America/Chicago", "America/Winnipeg", "America/Denver", "America/Edmonton", "America/Phoenix",
	"America/Los_Angeles", "America/Vancouver", "America/Anchorage", "Pacific/Honolulu", "America/Mexico_City", "America/Bogota", "America/Lima",
	"America/Caracas", "America/Santiago", "America/Sao_Paulo", "America/Argentina/Buenos_Aires",
}

// languageOptions marks current selected and keeps an unlisted current value.
func languageOptions(current string) []ui.Option {
	out := make([]ui.Option, 0, len(languages)+1)
	found := false
	for _, o := range languages {
		o.Selected = o.Value == current
		found = found || o.Selected
		out = append(out, o)
	}
	if !found && current != "" {
		out = append([]ui.Option{{Value: current, Label: current, Selected: true}}, out...)
	}
	return out
}

func timezoneOptions(current string) []ui.Option {
	out := make([]ui.Option, 0, len(timezones)+1)
	found := false
	for _, z := range timezones {
		o := ui.Option{Value: z, Label: strings.ReplaceAll(z, "_", " "), Selected: z == current}
		found = found || o.Selected
		out = append(out, o)
	}
	if !found && current != "" {
		out = append([]ui.Option{{Value: current, Label: current, Selected: true}}, out...)
	}
	return out
}
