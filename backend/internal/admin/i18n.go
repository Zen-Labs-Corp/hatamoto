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
	var pref string
	if u != nil {
		pref = u.Language
	}
	return a.adminLocalizerFor(ctx, cfg, pref)
}

// adminLocalizerFor is adminLocalizer for a known preference ("" follows the
// site default).
func (a *Admin) adminLocalizerFor(ctx context.Context, cfg *siteconfig.Config, pref string) i18n.Localizer {
	if a.deps.AdminLanguages == nil {
		return adminEnglish
	}
	var def string
	if cfg != nil {
		def = cfg.AdminLanguage
	}
	if l := a.deps.AdminLanguages.AdminLocalizer(ctx, pref, def); !l.IsZero() {
		return l
	}
	return adminEnglish
}

// localizerWith resolves pref, then the site default, then English, for r.
func (a *Admin) localizerWith(r *http.Request, pref string) i18n.Localizer {
	if a.deps.AdminLanguages == nil {
		return adminEnglish
	}
	var cfg *siteconfig.Config
	if a.deps.Site != nil {
		if c, err := a.deps.Site.Get(r.Context()); err == nil {
			cfg = c
		}
	}
	return a.adminLocalizerFor(r.Context(), cfg, pref)
}

// requestLocalizer is the admin language of r: the signed-in user's, the site
// default, English.
func (a *Admin) requestLocalizer(r *http.Request) i18n.Localizer {
	var pref string
	if u := userFrom(r.Context()); u != nil {
		pref = u.Language
	}
	return a.localizerWith(r, pref)
}

// T returns the admin text of id in r's admin language (for handlers without
// a View).
func (a *Admin) T(r *http.Request, id string, args ...i18n.Arg) string {
	return a.requestLocalizer(r).T(id, args...)
}

// newViewT is NewView with a catalog id as the title, read in the view's own
// admin language.
func (a *Admin) newViewT(w http.ResponseWriter, r *http.Request, titleID string, args ...i18n.Arg) *View {
	v := a.NewView(w, r, "")
	v.Title = v.T(titleID, args...)
	return v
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
		admin = viewDir(a.requestLocalizer(r).Locale())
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
