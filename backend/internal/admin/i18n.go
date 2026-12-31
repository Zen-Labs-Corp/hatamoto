package admin

import (
	"context"
	"html/template"
	"net/http"
	"slices"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/siteconfig"
)

// adminEnglish serves built-in English admin text: views that never resolved a
// language (no AdminLanguages dep, tests) fall back to it. It is built on
// first use, which saves nothing in the server process (building the admin
// calls it for the default nav); only processes that never build one skip it.
var adminEnglish = sync.OnceValue(func() i18n.Localizer { return i18n.NewResolver(i18n.Admin(), nil).For("en") })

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
		return adminEnglish()
	}
	var def string
	if cfg != nil {
		def = cfg.AdminLanguage
	}
	if l := a.deps.AdminLanguages.AdminLocalizer(ctx, pref, def); !l.IsZero() {
		return l
	}
	return adminEnglish()
}

// localizerWith resolves pref, then the site default, then English, for r.
func (a *Admin) localizerWith(r *http.Request, pref string) i18n.Localizer {
	if a.deps.AdminLanguages == nil {
		return adminEnglish()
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

// ctxLocalizer is requestLocalizer for code that holds only the request context.
func (a *Admin) ctxLocalizer(ctx context.Context) i18n.Localizer {
	if a.deps.AdminLanguages == nil {
		return adminEnglish()
	}
	var cfg *siteconfig.Config
	if a.deps.Site != nil {
		if c, err := a.deps.Site.Get(ctx); err == nil {
			cfg = c
		}
	}
	return a.adminLocalizer(ctx, cfg, userFrom(ctx))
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
		return adminEnglish()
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

// adminTrText is the "trText" template func, for prose printed in a text node
// whose English carries an apostrophe. html/template prints ' of a string as
// &#39; where the literal it replaces printed '. The built-in English text
// (repo source, never a pack) with no markup character is returned as
// template.HTML so English keeps its bytes; any other text, pack text
// included, is a string that html/template escapes. It takes no arguments.
func adminTrText(v any, id string) any {
	s := adminLocalizerOf(v).T(id)
	return trustedEnglish(s, adminEnglish().T(id))
}

// trustedEnglish returns s as template.HTML when it is exactly the built-in
// English text en and holds no character html/template would have to escape
// other than '; otherwise s as a plain string.
func trustedEnglish(s, en string) any {
	if s != en || strings.ContainsAny(s, "<>&\"\x00") {
		return s
	}
	return template.HTML(s) // built-in English catalog text, checked above
}

// adminLocalizerOf reads the localizer from a root view, a table, a pagination,
// an SEO panel or a submission drawer, or from a partial's dict holding the root
// view (or the drawer) as "V". Anything else gets English.
func adminLocalizerOf(v any) i18n.Localizer {
	switch p := v.(type) {
	case *View:
		return p.localizer()
	case ui.Table:
		return orEnglish(p.L)
	case *ui.Table:
		if p != nil {
			return orEnglish(p.L)
		}
	case seoPanel:
		return orEnglish(p.L)
	case *submissionDrawer:
		if p != nil {
			return orEnglish(p.L)
		}
	case *seoPanel:
		if p != nil {
			return orEnglish(p.L)
		}
	case ui.Pagination:
		return orEnglish(p.L)
	case *ui.Pagination:
		if p != nil {
			return orEnglish(p.L)
		}
	case ui.EditCell:
		return orEnglish(p.L)
	case *ui.EditCell:
		if p != nil {
			return orEnglish(p.L)
		}
	case ui.DataTable:
		return orEnglish(p.L)
	case *ui.DataTable:
		if p != nil {
			return orEnglish(p.L)
		}
	case map[string]any:
		if vw, ok := p["V"].(*View); ok {
			return vw.localizer()
		}
		if d, ok := p["V"].(*submissionDrawer); ok && d != nil {
			return orEnglish(d.L)
		}
		if l, ok := p["Localizer"].(i18n.Localizer); ok && !l.IsZero() {
			return l
		}
	}
	return adminEnglish()
}

// orEnglish is l, or English when l is zero.
func orEnglish(l i18n.Localizer) i18n.Localizer {
	if l.IsZero() {
		return adminEnglish()
	}
	return l
}

// localized is the "localized" template func: {{template "hm/table" (localized $ .Table)}}.
// It returns x carrying the language of v (a root view or a dict holding one
// as "V"): tables, pagers and data tables get L, a danger card with no
// CancelLabel gets the Cancel text. Pointers are copied, nil and any other
// value pass through unchanged, so a wrong call never fails a page.
func localized(v any, x any) any {
	l := adminLocalizerOf(v)
	switch t := x.(type) {
	case ui.Table:
		t.L = l
		return t
	case *ui.Table:
		if t == nil {
			return x
		}
		c := *t
		c.L = l
		return c
	case ui.Pagination:
		t.L = l
		return t
	case *ui.Pagination:
		if t == nil {
			return x
		}
		c := *t
		c.L = l
		return c
	case ui.DataTable:
		t.L = l
		return t
	case *ui.DataTable:
		if t == nil {
			return x
		}
		c := *t
		c.L = l
		return c
	case ui.DangerConfirm:
		if t.CancelLabel == "" {
			t.CancelLabel = l.T(msgCommonCancel)
		}
		return t
	case *ui.DangerConfirm:
		if t == nil {
			return x
		}
		c := *t
		if c.CancelLabel == "" {
			c.CancelLabel = l.T(msgCommonCancel)
		}
		return c
	}
	return x
}

// adminTrScript is the "trScript" template func: the strings a script reads
// with tx, for the element it owns: {{with trScript . "admin.js.x" "admin.js.y"}}
// data-hm-t="{{.}}"{{end}}. It is the JSON object of the ids whose text in the
// view's language comes from a pack, or "" when there is none, so an English
// page carries no attribute. Plain text: html/template escapes it. For an id with plural
// forms it also emits id:<form> for each form of the view's language that has pack
// text; txn picks among them.
func adminTrScript(v any, ids ...string) string {
	l := adminLocalizerOf(v)
	if !l.Localized() {
		return "" // English: no attribute
	}
	var m map[string]string
	put := func(k, s string) {
		if m == nil {
			m = make(map[string]string, len(ids))
		}
		m[k] = s
	}
	forms := i18n.PluralForms(l.Locale())
	for _, id := range ids {
		if s, ok := l.Text(id); ok {
			put(id, s)
		}
		for _, f := range forms {
			if f == "other" {
				continue
			}
			if s, ok := l.Text(i18n.Key(id, f)); ok {
				put(i18n.Key(id, f), s)
			}
		}
	}
	if m == nil {
		return ""
	}
	b, err := jsonx.Marshal(m) // Deterministic: sorted keys
	if err != nil {
		return ""
	}
	return string(b)
}

// EditorPage reports whether the page loads the shared editing surface (editor/ and
// canvas/ scripts): its strings are rendered once, on the hidden [data-hm-editor-t]
// element in layouts/toasts. A new page that mounts the kit is covered here.
func (v *View) EditorPage() bool {
	return slices.ContainsFunc(v.Modules, func(m string) bool {
		return m == "@hm/editors" || m == "@hm/builder/screen" || strings.HasPrefix(m, "@hm/editor/")
	})
}
