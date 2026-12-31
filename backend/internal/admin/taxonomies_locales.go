package admin

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/taxonomy"
)

// Admin text of the term languages block, the term copy pages and their replies.
var (
	msgTaxCopyTitle          = i18n.AM("admin.taxonomies.copy_title", "Create a copy in {tag}")
	msgTaxAllLocales         = i18n.AM("admin.taxonomies.all_locales", "All locales")
	msgTaxCopiesCaption      = i18n.AM("admin.taxonomies.copies_caption", "Copies of {name} by language")
	msgTaxColLanguage        = i18n.AM("admin.taxonomies.col_language", "Language")
	msgTaxColTerm            = i18n.AM("admin.taxonomies.col_term", "Term")
	msgTaxRowCopy            = i18n.AM("admin.taxonomies.row_copy", "{language} copy")
	msgTaxThisTerm           = i18n.AM("admin.taxonomies.this_term", "This term")
	msgTaxOpenAria           = i18n.AM("admin.taxonomies.open_aria", "Open {language} {tag} copy")
	msgTaxUnlink             = i18n.AM("admin.taxonomies.unlink", "Unlink")
	msgTaxUnlinkConfirm      = i18n.AM("admin.taxonomies.unlink_confirm", "The term stays as it is, but it is no longer listed as a copy of this one.")
	msgTaxUnlinkAria         = i18n.AM("admin.taxonomies.unlink_aria", "Unlink {language} {tag} copy")
	msgTaxNoCopy             = i18n.AM("admin.taxonomies.no_copy", "no copy")
	msgTaxCreate             = i18n.AM("admin.taxonomies.create", "Create")
	msgTaxCreateAria         = i18n.AM("admin.taxonomies.create_aria", "Create {language} {tag} copy")
	msgTaxPickTerm           = i18n.AM("admin.taxonomies.pick_term", "Pick a term")
	msgTaxLinkOption         = i18n.AM("admin.taxonomies.link_option", "{name} ({tag})")
	msgTaxPickLocale         = i18n.AM("admin.taxonomies.pick_locale", "Pick one of the site's languages.")
	msgTaxLocaleTaken        = i18n.AM("admin.taxonomies.locale_taken", "A copy of this term already has that locale.")
	msgTaxLocaleGrouped      = i18n.AM("admin.taxonomies.locale_grouped", "A term linked to copies needs a locale. Unlink its copies first.")
	msgTaxLocaleFail         = i18n.AM("admin.taxonomies.locale_fail", "The locale could not be saved.")
	msgTaxLocaleSaved        = i18n.AM("admin.taxonomies.locale_saved", "Locale saved.")
	msgTaxCreateCopy         = i18n.AM("admin.taxonomies.create_copy", "Create copy")
	msgTaxLocaleNotFound     = i18n.AM("admin.taxonomies.locale_not_found", "Locale not found")
	msgTaxLocaleNotFoundBody = i18n.AM("admin.taxonomies.locale_not_found_body", "That locale does not exist or was deleted.")
	msgTaxBackTerm           = i18n.AM("admin.taxonomies.back_term", "Back to the term")
	msgTaxSetLocaleFirst     = i18n.AM("admin.taxonomies.set_locale_first", "Set a locale first.")
	msgTaxCopyTaken          = i18n.AM("admin.taxonomies.copy_taken", "This term already has a {tag} copy.")
	msgTaxCopyFail           = i18n.AM("admin.taxonomies.copy_fail", "The copy could not be created.")
	msgTaxCopyCreated        = i18n.AM("admin.taxonomies.copy_created", "Created the {tag} copy.")
	msgTaxPickLink           = i18n.AM("admin.taxonomies.pick_link", "Pick the term to link first.")
	msgTaxLinkRefused        = i18n.AM("admin.taxonomies.link_refused", "That term cannot be linked: it needs the same kind and a locale this term does not have yet.")
	msgTaxLinked             = i18n.AM("admin.taxonomies.linked", "Linked the term.")
	msgTaxUnlinkTitle        = i18n.AM("admin.taxonomies.unlink_title", "Unlink this copy of “{name}”?")
	msgTaxPickUnlink         = i18n.AM("admin.taxonomies.pick_unlink", "Pick the term to unlink.")
	msgTaxUnlinkFail         = i18n.AM("admin.taxonomies.unlink_fail", "The term could not be unlinked.")
	msgTaxNotLinked          = i18n.AM("admin.taxonomies.not_linked", "That term is not linked to this one.")
	msgTaxUnlinkGone         = i18n.AM("admin.taxonomies.unlink_gone", "That term no longer exists.")
	msgTaxUnlinked           = i18n.AM("admin.taxonomies.unlinked", "Unlinked the term.")
)

func (a *Admin) mountTermLocales(owner *httpx.Group) {
	owner.HandleFunc("POST /settings/taxonomies/terms/{id}/locale", a.handleTermLocale)
	owner.HandleFunc("GET /settings/taxonomies/terms/{id}/copy/new", a.handleTermCopyNew)
	owner.HandleFunc("POST /settings/taxonomies/terms/{id}/copy", a.handleTermCopy)
	owner.HandleFunc("POST /settings/taxonomies/terms/{id}/link", a.handleTermLink)
	owner.HandleFunc("GET /settings/taxonomies/terms/{id}/unlink", a.handleTermUnlinkConfirm)
	owner.HandleFunc("POST /settings/taxonomies/terms/{id}/unlink", a.handleTermUnlink)
}

// termCopyForm feeds hm/form-term-copy: the Create copy dialog on the term page
// and the /new page behind it.
type termCopyForm struct {
	IDPrefix, DialogID, Action, Back, Title, Locale string
	Name, Slug                                      string
	Errs                                            map[string]string
	Summary                                         []ui.FieldError
}

// termLocales is the Locale field and the copies block of the term page.
type termLocales struct {
	Action, LinkAction, UnlinkAction string
	Options                          []ui.Option
	Current                          string
	Copies                           ui.Table
	Missing                          []termCopyForm
	LinkOptions                      []ui.Option
	LinkTarget                       []string
}

func (a *Admin) termGate(w http.ResponseWriter, r *http.Request) (*taxonomy.Term, *entity.LocaleSet, bool) {
	t, ok := a.loadTerm(w, r)
	if !ok {
		return nil, nil, false
	}
	set, multi := a.multiLocale(r.Context())
	if !multi || a.deps.Content.TermGroups == nil {
		a.termNotFound(w, r)
		return nil, nil, false
	}
	return t, set, true
}

func (a *Admin) termURL(id uuid.UUID) string {
	return a.adminPath + "/settings/taxonomies/terms/" + id.String()
}

func (a *Admin) newTermCopyForm(ctx context.Context, l i18n.Localizer, t *taxonomy.Term, tag string) termCopyForm {
	seg := strings.ToLower(tag)
	if cfg, err := a.loadSite(ctx); err == nil {
		for _, le := range cfg.Locales {
			if le.Tag == tag && le.Segment != "" {
				seg = le.Segment
			}
		}
	}
	return termCopyForm{IDPrefix: "tcopy-" + tag, DialogID: "create-term-copy-" + tag, Locale: tag, Name: t.Name, Slug: t.Slug + "-" + seg,
		Action: a.termURL(t.ID) + "/copy", Back: a.termURL(t.ID), Title: l.T(msgTaxCopyTitle, i18n.A("tag", tag))}
}

// localeLabel is the display name of a site locale.
func localeLabel(set *entity.LocaleSet, tag string) string {
	if name := set.Name(tag); name != "" {
		return name
	}
	return localeDisplayName(tag)
}

// termLocalesFor builds the block, or nil when term locales are off here.
func (a *Admin) termLocalesFor(r *http.Request, t *taxonomy.Term) *termLocales {
	set, ok := a.multiLocale(r.Context())
	g := a.deps.Content.TermGroups
	if !ok || g == nil {
		return nil
	}
	ctx := r.Context()
	l := a.requestLocalizer(r)
	cur, _ := g.Locale(ctx, t.ID)
	base := a.termURL(t.ID)
	tl := &termLocales{Action: base + "/locale", LinkAction: base + "/link", UnlinkAction: base + "/unlink", Current: cur}
	tl.Options = append(tl.Options, ui.Option{Value: "", Label: l.T(msgTaxAllLocales), Selected: cur == ""})
	for _, tag := range set.Tags() {
		tl.Options = append(tl.Options, ui.Option{Value: tag, Label: localeLabel(set, tag) + " " + tag, Selected: cur == tag})
	}
	if cur == "" {
		return tl
	}
	members, _ := g.Members(ctx, t.ID)
	byLocale := map[string]taxonomy.TermMember{}
	for _, m := range members {
		byLocale[m.Locale] = m
	}
	tags := set.Tags()
	if !slices.Contains(tags, cur) { // a locale removed from the settings still shows
		tags = append(tags, cur)
	}
	for _, m := range members {
		if !slices.Contains(tags, m.Locale) {
			tags = append(tags, m.Locale)
		}
	}
	tl.Copies = ui.Table{
		ID: "term-copies", Caption: l.T(msgTaxCopiesCaption, i18n.A("name", t.Name)), CSRF: csrfToken(ctx),
		Columns: []ui.Col{{Key: "locale", Label: l.T(msgTaxColLanguage)}, {Key: "term", Label: l.T(msgTaxColTerm)}},
	}
	for _, tag := range tags {
		name := localeLabel(set, tag)
		lang := ui.Cell{Text: name, Sub: tag}
		row := ui.Row{ID: tag, Label: l.T(msgTaxRowCopy, i18n.A("language", name))}
		pair := []i18n.Arg{i18n.A("language", name), i18n.A("tag", tag)}
		m, has := byLocale[tag]
		switch {
		case tag == cur:
			row.Cells = []ui.Cell{lang, {Text: t.Name, Tag: &ui.Badge{Label: l.T(msgTaxThisTerm), Kind: "info"}}}
		case has:
			row.Cells = []ui.Cell{lang, {Text: m.Name}}
			row.Actions = []ui.Action{
				{Label: l.T(msgCommonOpen), Href: a.termURL(m.ID), Button: true, AriaLabel: l.T(msgTaxOpenAria, pair...)},
				{Label: l.T(msgTaxUnlink), Href: base + "/unlink?term=" + m.ID.String(), Post: base + "/unlink?term=" + m.ID.String(),
					Confirm: l.T(msgTaxUnlinkConfirm), ConfirmLabel: l.T(msgTaxUnlink), Danger: true, Button: true,
					AriaLabel: l.T(msgTaxUnlinkAria, pair...)},
			}
		default:
			f := a.newTermCopyForm(ctx, l, t, tag)
			tl.Missing = append(tl.Missing, f)
			row.Cells = []ui.Cell{lang, {Text: l.T(msgTaxNoCopy)}}
			row.Actions = []ui.Action{{Label: l.T(msgTaxCreate), Href: base + "/copy/new?locale=" + tag, Open: f.DialogID, Button: true,
				AriaLabel: l.T(msgTaxCreateAria, pair...)}}
		}
		tl.Copies.Rows = append(tl.Copies.Rows, row)
	}
	if len(members) > 1 {
		return tl
	}
	if cands, err := g.Candidates(ctx, t.ID, "", 50); err == nil {
		tl.LinkOptions = append(tl.LinkOptions, ui.Option{Value: "", Label: l.T(msgTaxPickTerm)})
		for _, c := range cands {
			tl.LinkOptions = append(tl.LinkOptions, ui.Option{Value: c.ID.String(), Label: l.T(msgTaxLinkOption, i18n.A("name", c.Name), i18n.A("tag", c.Locale))})
		}
	}
	return tl
}

func (a *Admin) handleTermLocale(w http.ResponseWriter, r *http.Request) {
	t, set, ok := a.termGate(w, r)
	if !ok {
		return
	}
	loc := strings.TrimSpace(r.PostFormValue("locale"))
	if loc != "" && !slices.Contains(set.Tags(), loc) {
		a.flashT(w, r, "error", msgTaxPickLocale)
		Redirect(w, r, a.termURL(t.ID))
		return
	}
	if err := a.deps.Content.TermGroups.SetLocale(r.Context(), t.ID, loc); err != nil {
		switch {
		case errors.Is(err, taxonomy.ErrTermLocaleTaken):
			a.flashT(w, r, "error", msgTaxLocaleTaken)
		case errors.Is(err, taxonomy.ErrTermGroupInvalid):
			a.flashT(w, r, "error", msgTaxLocaleGrouped)
		default:
			a.logger().Error("set term locale failed", "term", t.ID, "locale", loc, "err", err)
			a.flashT(w, r, "error", msgTaxLocaleFail)
		}
	} else {
		a.invalidate(r.Context())
		a.audit(r, AuditTermUpdated, t.ID.String(), map[string]any{"locale": loc})
		a.flashT(w, r, "success", msgTaxLocaleSaved)
	}
	Redirect(w, r, a.termURL(t.ID))
}

func (a *Admin) renderTermCopyNew(w http.ResponseWriter, r *http.Request, status int, t *taxonomy.Term, f termCopyForm) {
	v := a.NewView(w, r, f.Title)
	v.Width = "narrow"
	v.Crumbs = a.areaCrumbs("taxonomies", Crumb{Label: t.Kind, Href: a.taxBase(t.Kind)}, Crumb{Label: t.Name, Href: f.Back}, Crumb{Label: a.requestLocalizer(r).T(msgTaxCreateCopy)})
	v.Data = f
	a.Render(w, r, status, "taxonomies/term-copy-new", v)
}

func (a *Admin) handleTermCopyNew(w http.ResponseWriter, r *http.Request) {
	t, set, ok := a.termGate(w, r)
	if !ok {
		return
	}
	tag := r.URL.Query().Get("locale")
	if !slices.Contains(set.Tags(), tag) {
		a.errorBackT(w, r, http.StatusNotFound, msgTaxLocaleNotFound, msgTaxLocaleNotFoundBody, a.termURL(t.ID), msgTaxBackTerm)
		return
	}
	a.renderTermCopyNew(w, r, http.StatusOK, t, a.newTermCopyForm(r.Context(), a.requestLocalizer(r), t, tag))
}

func (a *Admin) handleTermCopy(w http.ResponseWriter, r *http.Request) {
	t, set, ok := a.termGate(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	tag := strings.TrimSpace(r.PostFormValue("locale"))
	if !slices.Contains(set.Tags(), tag) {
		a.flashT(w, r, "error", msgTaxPickLocale)
		Redirect(w, r, a.termURL(t.ID))
		return
	}
	f := a.newTermCopyForm(r.Context(), l, t, tag)
	f.Name, f.Slug = strings.TrimSpace(r.PostFormValue("name")), strings.TrimSpace(r.PostFormValue("slug"))
	g := a.deps.Content.TermGroups
	if cur, _ := g.Locale(r.Context(), t.ID); cur == "" {
		a.flashT(w, r, "error", msgTaxSetLocaleFirst)
		Redirect(w, r, a.termURL(t.ID))
		return
	}
	cp, err := g.CreateTermCopy(r.Context(), t.ID, tag, f.Name, f.Slug)
	if err != nil {
		tf := termForm{Errors: map[string]string{}}
		switch {
		case termFieldError(l, &tf, err):
			f.Errs = map[string]string{}
			for k, v := range tf.Errors {
				f.Errs[k] = v
			}
			for _, k := range []struct{ key, label string }{{"name", l.T(msgCommonName)}, {"slug", l.T(msgTaxSlug)}} {
				if m := f.Errs[k.key]; m != "" {
					f.Summary = append(f.Summary, ui.FieldError{ID: f.IDPrefix + "-" + k.key, Label: k.label, Message: m})
				}
			}
			a.renderTermCopyNew(w, r, http.StatusUnprocessableEntity, t, f)
		case errors.Is(err, taxonomy.ErrTermLocaleTaken):
			a.flashT(w, r, "error", msgTaxCopyTaken, i18n.A("tag", tag))
			Redirect(w, r, a.termURL(t.ID))
		default:
			a.serverErrorT(w, r, msgTaxCopyFail, err)
		}
		return
	}
	a.invalidate(r.Context())
	a.audit(r, AuditTermCopied, cp.ID.String(), map[string]any{"locale": tag})
	a.flashT(w, r, "success", msgTaxCopyCreated, i18n.A("tag", tag))
	Redirect(w, r, a.termURL(cp.ID))
}

func (a *Admin) handleTermLink(w http.ResponseWriter, r *http.Request) {
	t, _, ok := a.termGate(w, r)
	if !ok {
		return
	}
	other, err := uuid.Parse(r.PostFormValue("term"))
	if err != nil || other == t.ID {
		a.flashT(w, r, "error", msgTaxPickLink)
	} else if _, err := a.deps.Content.TermGroups.Link(r.Context(), t.ID, other); err != nil {
		a.flashT(w, r, "error", msgTaxLinkRefused)
	} else {
		a.invalidate(r.Context())
		a.audit(r, AuditTermLinked, t.ID.String(), nil)
		a.flashT(w, r, "success", msgTaxLinked)
	}
	Redirect(w, r, a.termURL(t.ID))
}

// handleTermUnlinkConfirm is the no-JS confirmation of an unlink.
func (a *Admin) handleTermUnlinkConfirm(w http.ResponseWriter, r *http.Request) {
	t, _, ok := a.termGate(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{
		Title: l.T(msgTaxUnlinkTitle, i18n.A("name", t.Name)), Message: l.T(msgTaxUnlinkConfirm),
		Post: a.termURL(t.ID) + "/unlink", Label: l.T(msgTaxUnlink), Back: a.termURL(t.ID), Danger: true,
		Hidden: []hiddenField{{Name: "term", Value: r.URL.Query().Get("term")}},
	})
}

func (a *Admin) handleTermUnlink(w http.ResponseWriter, r *http.Request) {
	t, _, ok := a.termGate(w, r)
	if !ok {
		return
	}
	g := a.deps.Content.TermGroups
	id, err := uuid.Parse(r.FormValue("term")) // the confirm dialog posts it in the query
	if err != nil {
		a.flashT(w, r, "error", msgTaxPickUnlink)
		Redirect(w, r, a.termURL(t.ID))
		return
	}
	if id != t.ID { // only this term or a member of its group
		members, err := g.Members(r.Context(), t.ID)
		if err != nil {
			a.serverErrorT(w, r, msgTaxUnlinkFail, err)
			return
		}
		if !slices.ContainsFunc(members, func(m taxonomy.TermMember) bool { return m.ID == id }) {
			a.flashT(w, r, "error", msgTaxNotLinked)
			Redirect(w, r, a.termURL(t.ID))
			return
		}
	}
	switch err := g.Unlink(r.Context(), id); {
	case errors.Is(err, taxonomy.ErrTermNotFound):
		a.flashT(w, r, "error", msgTaxUnlinkGone)
	case err != nil:
		a.serverErrorT(w, r, msgTaxUnlinkFail, err)
		return
	default:
		a.invalidate(r.Context())
		a.audit(r, AuditTermUnlinked, id.String(), nil)
		a.flashT(w, r, "success", msgTaxUnlinked)
	}
	Redirect(w, r, a.termURL(t.ID))
}
