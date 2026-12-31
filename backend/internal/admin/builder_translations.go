package admin

import (
	"net/http"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the builder's translations 404.
var (
	msgBuilderNoTranslations     = i18n.AM("admin.builder.no_translations", "No translations")
	msgBuilderNoTranslationsBody = i18n.AM("admin.builder.no_translations_body", "This page has no translations.")
)

// translationsGate is builderGate for pages of a multi-locale site with copies
// on: a reuse block or theme part is not translated, and a single-locale site
// has no Translations at all.
func (a *Admin) translationsGate(w http.ResponseWriter, r *http.Request) (*entity.Entity, bool) {
	e, _, ok := a.builderGate(w, r)
	if !ok {
		return nil, false
	}
	_, multi := a.multiLocale(r.Context())
	if a.entityRole(r.Context(), e) != rolePage || !multi || e.Locale == entity.LocaleShared || a.deps.Content.Copier == nil {
		a.errorT(w, r, http.StatusNotFound, msgBuilderNoTranslations, msgBuilderNoTranslationsBody)
		return nil, false
	}
	return e, true
}

// handleBuilderTranslations is GET /entities/{id}/builder/translations: the
// Translations panel the builder's drawer shows. It writes nothing.
func (a *Admin) handleBuilderTranslations(w http.ResponseWriter, r *http.Request) {
	e, ok := a.translationsGate(w, r)
	if !ok {
		return
	}
	set, _ := a.multiLocale(r.Context())
	p, err := a.translationsPanel(r.Context(), r, e, set)
	if err != nil {
		a.serverErrorT(w, r, msgTranslationsLoadFail, err)
		return
	}
	v := a.NewView(w, r, a.T(r, msgEntitiesTabTranslations))
	v.Data = p
	a.Render(w, r, http.StatusOK, "entities/buildertranslations", v)
}
