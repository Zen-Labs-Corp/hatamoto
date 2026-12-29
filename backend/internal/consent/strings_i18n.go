package consent

import "hatamoto.dev/core/internal/i18n"

// stringIDs maps each DefaultStrings key to its catalog ID (hatamoto i18n
// extract reads the English text). TestDefaultStringsMatchCatalog ties the two.
var stringIDs = map[string]string{
	"title":           i18n.M("core.consent.title", "Cookies on this site"),
	"text":            i18n.M("core.consent.text", "We use cookies to measure how the site is used and to improve it. You can accept all, reject all or choose."),
	"accept":          i18n.M("core.consent.accept", "Accept all"),
	"reject":          i18n.M("core.consent.reject", "Reject all"),
	"preferences":     i18n.M("core.consent.preferences", "Preferences"),
	"save":            i18n.M("core.consent.save", "Save choices"),
	"close":           i18n.M("core.consent.close", "Close"),
	"dialog_title":    i18n.M("core.consent.dialog_title", "Cookie preferences"),
	"necessary":       i18n.M("core.consent.necessary", "Necessary"),
	"necessary_desc":  i18n.M("core.consent.necessary_desc", "Needed for the site to work. Always on."),
	"analytics":       i18n.M("core.consent.analytics", "Analytics"),
	"analytics_desc":  i18n.M("core.consent.analytics_desc", "Helps us understand how the site is used."),
	"marketing":       i18n.M("core.consent.marketing", "Marketing"),
	"marketing_desc":  i18n.M("core.consent.marketing_desc", "Used to show relevant ads and measure them."),
	"functional":      i18n.M("core.consent.functional", "Functional"),
	"functional_desc": i18n.M("core.consent.functional_desc", "Remembers your settings and preferences."),
	"banner_label":    i18n.M("core.consent.banner_label", "Cookie notice"),
	"reopen":          i18n.M("core.consent.reopen", "Cookie preferences"),
}

// Localize returns the banner copy for l's locale. Labels: owner override, else
// pack text, else English. Title and text: owner override for the locale, else
// the saved copy when the owner changed it from the English default, else pack
// text, else the saved copy. localized: any owner or pack text applied.
func Localize(set Settings, l i18n.Localizer) (strs map[string]string, title, text string, localized bool) {
	strs = make(map[string]string, len(DefaultStrings))
	for k, english := range DefaultStrings {
		if s, ok := l.Text(stringIDs[k]); ok {
			strs[k] = s
			localized = true
		} else {
			strs[k] = english
		}
	}
	return strs, pick(l, "title", set.Title), pick(l, "text", set.Text), localized
}

// pick resolves the banner title or text (key k of stringIDs) in owner-first
// order. A saved copy equal to the English default counts as untouched, so a
// pack can translate it.
func pick(l i18n.Localizer, k, saved string) string {
	id := stringIDs[k]
	if s, ok := l.Override(id); ok {
		return s
	}
	if saved != DefaultStrings[k] {
		return saved
	}
	if s, ok := l.Text(id); ok {
		return s
	}
	return saved
}
