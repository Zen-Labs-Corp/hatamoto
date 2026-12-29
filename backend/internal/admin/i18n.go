package admin

import (
	"context"
	"net/http"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/siteconfig"
)

// adminEnglish serves built-in English admin text: views that never resolved a
// language (no AdminLanguages dep, tests) fall back to it.
var adminEnglish = i18n.NewResolver(i18n.Admin(), nil).For("en")

// adminLocalizer resolves the admin language of a request: the signed-in
// user's own choice, then the site's admin default, then English. Sign-in
// pages have no user and use the default.
func (a *Admin) adminLocalizer(ctx context.Context, cfg *siteconfig.Config, u *CurrentUser) i18n.Localizer {
	if a.deps.AdminLanguages == nil {
		return adminEnglish
	}
	var pref, def string
	if u != nil {
		pref = u.Language
	}
	if cfg != nil {
		def = cfg.AdminLanguage
	}
	if l := a.deps.AdminLanguages.AdminLocalizer(ctx, pref, def); !l.IsZero() {
		return l
	}
	return adminEnglish
}

// viewDir is the text direction of lang. English short-circuits so the common
// path parses no tag.
func viewDir(lang string) string {
	if lang == "" || lang == "en" {
		return "ltr"
	}
	return i18n.Dir(lang)
}

// contentDir is the dir attribute of an entry's text controls: the direction of
// locale when it differs from the admin's on this request, "" otherwise (also
// for no locale and shared entries).
func (a *Admin) contentDir(r *http.Request, locale string) string {
	if locale == "" || locale == entity.LocaleShared {
		return ""
	}
	d := viewDir(locale)
	admin := "ltr"
	if a.deps.AdminLanguages != nil {
		var cfg *siteconfig.Config
		if a.deps.Site != nil {
			if c, err := a.deps.Site.Get(r.Context()); err == nil {
				cfg = c
			}
		}
		admin = viewDir(a.adminLocalizer(r.Context(), cfg, userFrom(r.Context())).Locale())
	}
	if d == admin {
		return ""
	}
	return d
}

func (v *View) localizer() i18n.Localizer {
	if v == nil || v.loc.IsZero() {
		return adminEnglish
	}
	return v.loc
}

// T returns the admin text of id in the view's language (English when none
// was resolved).
func (v *View) T(id string, args ...i18n.Arg) string { return v.localizer().T(id, args...) }

// adminTr is the "tr" template func: {{tr . "admin.x"}}, {{tr .V "admin.x" "name" .N}},
// {{tr . "admin.items" 3}} (a leading integer is the count). The result is
// plain text: html/template escapes it where it is printed.
func adminTr(v any, id string, args ...any) string {
	return i18n.TemplateText(adminLocalizerOf(v), id, args...)
}

// adminLocalizerOf reads the localizer from a root view or from a partial's
// dict holding the root view as "V". Anything else gets English.
func adminLocalizerOf(v any) i18n.Localizer {
	switch p := v.(type) {
	case *View:
		return p.localizer()
	case map[string]any:
		if vw, ok := p["V"].(*View); ok {
			return vw.localizer()
		}
		if l, ok := p["Localizer"].(i18n.Localizer); ok && !l.IsZero() {
			return l
		}
	}
	return adminEnglish
}
