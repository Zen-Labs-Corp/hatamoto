package admin

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/taxonomy"
)

// Admin text of the taxonomy screens: list, New term, term, merge and delete.
var (
	msgTaxTitle         = i18n.AM("admin.taxonomies.title", "Taxonomies")
	msgTaxUnavailable   = i18n.AM("admin.taxonomies.unavailable", "Taxonomies is not available on this server.")
	msgTaxTermsLoadFail = i18n.AM("admin.taxonomies.terms_load_fail", "The terms could not be loaded.")
	msgTaxNoParent      = i18n.AM("admin.taxonomies.no_parent", "No parent (top level)")
	msgTaxCaption       = i18n.AM("admin.taxonomies.caption", "Terms of kind {kind}")
	msgTaxSlug          = i18n.AM("admin.taxonomies.slug", "Slug")
	msgTaxColEntities   = i18n.AM("admin.taxonomies.col_entities", "Entities")
	msgTaxViewSEO       = i18n.AM("admin.taxonomies.view_seo", "SEO")
	msgTaxEmptyTitle    = i18n.AM("admin.taxonomies.empty_title", "No {kind} terms yet")
	msgTaxEmptyBody     = i18n.AM("admin.taxonomies.empty_body", "Add the first one.")
	msgTaxNewTerm       = i18n.AM("admin.taxonomies.new_term", "New term")
	msgTaxRowLevel      = i18n.AM("admin.taxonomies.row_level", "{name} (level {n})")
	msgTaxMerge         = i18n.AM("admin.taxonomies.merge", "Merge")
	msgTaxDeleteTerm    = i18n.AM("admin.taxonomies.delete_term", "Delete term")
	msgTaxDeleteWarning = i18n.AP("admin.taxonomies.delete_warning", "“{name}” is removed from {n} entities.", "one", "“{name}” is removed from {n} entity.")
	msgTaxChildrenMove  = i18n.AM("admin.taxonomies.children_move", "Its child terms move to the top level.")
	msgTaxCannotUndo    = i18n.AM("admin.taxonomies.cannot_undo", "This cannot be undone.")
	msgTaxNewKind       = i18n.AM("admin.taxonomies.new_kind", "New kind")
	msgTaxParent        = i18n.AM("admin.taxonomies.parent", "Parent")
	msgTaxKindCategory  = i18n.AM("admin.taxonomies.kind_category", "Categories")

	msgTaxErrSlugTaken      = i18n.AM("admin.taxonomies.err_slug_taken", "Another term of this kind already uses that slug")
	msgTaxErrParentLoop     = i18n.AM("admin.taxonomies.err_parent_loop", "That parent is not allowed: it would nest too deeply or loop back")
	msgTaxErrParentGone     = i18n.AM("admin.taxonomies.err_parent_gone", "That parent no longer exists")
	msgTaxErrKind           = i18n.AM("admin.taxonomies.err_kind", "Use a short lower-case word (letters, digits, - or _) that the site does not already use")
	msgTaxErrName           = i18n.AM("admin.taxonomies.err_name", "Enter a name of up to 128 characters")
	msgTaxErrSlug           = i18n.AM("admin.taxonomies.err_slug", "Use lower-case letters, digits and hyphens")
	msgTaxErrDescription    = i18n.AM("admin.taxonomies.err_description", "Use at most 2000 characters")
	msgTaxErrSEOTitle       = i18n.AM("admin.taxonomies.err_seo_title", "Use at most 255 characters")
	msgTaxErrSEODescription = i18n.AM("admin.taxonomies.err_seo_description", "Use at most 500 characters")
	msgTaxErrOGImage        = i18n.AM("admin.taxonomies.err_og_image", "Use at most 2048 characters")
	msgTaxNameEmpty         = i18n.AM("admin.taxonomies.name_empty", "Enter a name")
	msgTaxCreateFail        = i18n.AM("admin.taxonomies.create_fail", "The term could not be created.")
	msgTaxAdded             = i18n.AM("admin.taxonomies.added", "Added “{name}”.")

	msgTaxNotFound     = i18n.AM("admin.taxonomies.not_found", "Term not found")
	msgTaxNotFoundBody = i18n.AM("admin.taxonomies.not_found_body", "That term does not exist or was deleted.")
	msgTaxBack         = i18n.AM("admin.taxonomies.back", "Back to taxonomies")
	msgTaxLoadFail     = i18n.AM("admin.taxonomies.load_fail", "The term could not be loaded.")
	msgTaxSaveFail     = i18n.AM("admin.taxonomies.save_fail", "The term could not be saved.")
	msgTaxSaved        = i18n.AM("admin.taxonomies.saved", "Term saved.")
	msgTaxEditTitle    = i18n.AM("admin.taxonomies.edit_title", "Edit {name}")
	msgTaxKindPrefix   = i18n.AM("admin.taxonomies.kind_prefix", "Kind:")
	msgTaxMergeTitle   = i18n.AM("admin.taxonomies.merge_title", "Merge {name}")
	msgTaxChooseTerm   = i18n.AM("admin.taxonomies.choose_term", "Choose a term")
	msgTaxMergeInto    = i18n.AM("admin.taxonomies.merge_into", "Merge into")
	msgTaxMergeWarning = i18n.AP("admin.taxonomies.merge_warning",
		"{n} entities will be re-tagged with the term you choose, then “{name}” is deleted.", "one",
		"{n} entity will be re-tagged with the term you choose, then “{name}” is deleted.")
	msgTaxMergeChoose   = i18n.AM("admin.taxonomies.merge_choose", "Choose the term to merge into")
	msgTaxMergeGone     = i18n.AM("admin.taxonomies.merge_gone", "That term no longer exists")
	msgTaxMergeChildren = i18n.AM("admin.taxonomies.merge_children", "This term has child terms. Move or delete them first.")
	msgTaxMergeKind     = i18n.AM("admin.taxonomies.merge_kind", "Choose another term of the same kind")
	msgTaxMergeFail     = i18n.AM("admin.taxonomies.merge_fail", "The terms could not be merged.")
	msgTaxMerged        = i18n.AM("admin.taxonomies.merged", "Merged “{name}” into “{into}”.")
	msgTaxDeleteTitle   = i18n.AM("admin.taxonomies.delete_title", "Delete “{name}”?")
	msgTaxDeleteMessage = i18n.AM("admin.taxonomies.delete_message", "The term is removed from every entity that uses it. Its child terms move to the top level. This cannot be undone.")
	msgTaxDeleteFail    = i18n.AM("admin.taxonomies.delete_fail", "The term could not be deleted.")
	msgTaxDeleted       = i18n.AM("admin.taxonomies.deleted", "Deleted “{name}”.")
)

func (a *Admin) mountTaxonomies(authed *httpx.Group) {
	owner := authed.Group("", a.RequireCan(authz.ActionTermManage))
	owner.HandleFunc("GET /settings/taxonomies", a.handleTaxonomies)
	owner.HandleFunc("GET /settings/taxonomies/new", a.handleTermNew)
	owner.HandleFunc("POST /settings/taxonomies/terms", a.handleTermCreate)
	owner.HandleFunc("GET /settings/taxonomies/terms/{id}", a.handleTermEdit)
	owner.HandleFunc("POST /settings/taxonomies/terms/{id}", a.handleTermSave)
	owner.HandleFunc("POST /settings/taxonomies/terms/{id}/seo", a.handleTermSEOInline)
	owner.HandleFunc("POST /settings/taxonomies/terms/{id}/move", a.handleTermMove)
	owner.HandleFunc("GET /settings/taxonomies/terms/{id}/merge", a.handleTermMergeForm)
	owner.HandleFunc("POST /settings/taxonomies/terms/{id}/merge", a.handleTermMerge)
	owner.HandleFunc("GET /settings/taxonomies/terms/{id}/delete", a.handleTermDeleteConfirm)
	owner.HandleFunc("POST /settings/taxonomies/terms/{id}/delete", a.handleTermDelete)
	a.mountTermLocales(owner)
}

type termForm struct {
	ID                                      string
	Kind, NewKind, Name, Slug, Desc, Parent string
	Errors                                  map[string]string
	Summary                                 []ui.FieldError
	ParentOptions, KindOptions              []ui.Option
	Back                                    string
	Crumbs                                  []ui.Crumb
	SEO                                     seoForm
	Panel                                   seoPanel
	// Locales is the Locale field and copies block; nil on a single-locale site.
	Locales *termLocales
	// KindPrefix is the visually hidden "Kind:" before the kind badge, with its trailing space.
	KindPrefix string
	// Actions is the header's History button.
	Actions []ui.Button
}

type taxonomiesData struct {
	Kind  string
	Tabs  []ui.Tab
	Table ui.Table
	Form  termForm
	// Actions is the header row: the "New term" link that opens the dialog.
	Actions []ui.Button
}

func (a *Admin) taxBase(kind string) string {
	return a.adminPath + "/settings/taxonomies?kind=" + url.QueryEscape(kind)
}

// taxView is the taxonomy list of a kind in a view ("" is the default one).
func (a *Admin) taxView(kind, view string) string {
	if view == "" {
		return a.taxBase(kind)
	}
	return a.taxBase(kind) + "&view=" + url.QueryEscape(view)
}

// kindsOf lists the kinds that exist (tag and category always do).
func kindsOf(nodes []termNode) []string {
	set := map[string]bool{taxonomy.KindTag: true, taxonomy.KindCategory: true}
	for _, n := range nodes {
		set[n.Kind] = true
	}
	var kinds []string
	for k := range set {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	return kinds
}

func parentOptions(l i18n.Localizer, nodes []termNode, kind, selected, exclude string) []ui.Option {
	opts := []ui.Option{{Value: "", Label: l.T(msgTaxNoParent), Selected: selected == ""}}
	skip := map[string]bool{}
	if exclude != "" {
		skip[exclude] = true
	}
	for _, n := range nodes {
		if n.Kind != kind {
			continue
		}
		if n.ParentID != nil && skip[n.ParentID.String()] {
			skip[n.ID.String()] = true
		}
		if skip[n.ID.String()] {
			continue
		}
		opts = append(opts, ui.Option{Value: n.ID.String(), Label: strings.Repeat("— ", n.Depth) + n.Name, Selected: selected == n.ID.String()})
	}
	return opts
}

// currentKind picks the kind a page works on: the asked one when it exists,
// else category, else the first.
func currentKind(kinds []string, kind string) string {
	if slices.Contains(kinds, kind) {
		return kind
	}
	if slices.Contains(kinds, taxonomy.KindCategory) {
		return taxonomy.KindCategory
	}
	return kinds[0]
}

// termFormOptions fills the kind and parent selects of the create form.
func termFormOptions(l i18n.Localizer, nodes []termNode, kinds []string, kind string, f termForm) termForm {
	f.Kind = kind
	f.ParentOptions = parentOptions(l, nodes, kind, f.Parent, "")
	f.KindOptions = kindOptions(kindSet(kinds), kind)
	return f
}

// kindLabel is a term kind as a tab label: "category" reads "Categories",
// "product-category" reads "Product categories".
func kindLabel(kind string) string {
	if kind == "" {
		return kind
	}
	title := strings.ToUpper(kind[:1]) + strings.ReplaceAll(kind[1:], "-", " ")
	switch {
	case len(kind) > 1 && strings.HasSuffix(kind, "y") && !strings.ContainsRune("aeiou", rune(kind[len(kind)-2])):
		return title[:len(title)-1] + "ies"
	case strings.HasSuffix(kind, "s"):
		return title
	}
	return title + "s"
}

// kindTabLabel is the Kinds tab name: the built-in kinds read the admin
// language, a custom kind keeps its kindLabel (made from the slug, data).
func kindTabLabel(l i18n.Localizer, kind string) string {
	switch kind {
	case taxonomy.KindCategory:
		return l.T(msgTaxKindCategory)
	case taxonomy.KindTag:
		return l.T(msgCommonTags)
	}
	return kindLabel(kind)
}

func (a *Admin) renderTaxonomies(w http.ResponseWriter, r *http.Request, kind string) {
	ctx := r.Context()
	l := a.requestLocalizer(r)
	nodes, err := a.termNodes(ctx)
	if err != nil {
		a.serverErrorT(w, r, msgTaxTermsLoadFail, err)
		return
	}
	kinds := kindsOf(nodes)
	kind = currentKind(kinds, kind)
	counts := map[string]int{}
	for _, n := range nodes {
		counts[n.Kind]++
	}
	view := ""
	if r.URL.Query().Get("view") == seoView {
		view = seoView
	}
	d := taxonomiesData{Kind: kind}
	for _, k := range kinds {
		d.Tabs = append(d.Tabs, ui.Tab{Label: kindTabLabel(l, k), Href: a.taxView(k, view), Count: counts[k], Active: k == kind})
	}
	marks := a.branchMarks(ctx, changeset.KindTerm)
	t := ui.Table{
		ID: "terms", Caption: l.T(msgTaxCaption, i18n.A("kind", kind)), BaseURL: a.adminPath + "/settings/taxonomies", CSRF: csrfToken(ctx),
		Columns: []ui.Col{{Key: "name", Label: l.T(msgCommonName)}, {Key: "slug", Label: l.T(msgTaxSlug)}, {Key: "entities", Label: l.T(msgTaxColEntities), Align: "right"}},
		ViewTabs: []ui.Tab{
			{Label: l.T(msgCommonDefault), Href: a.taxView(kind, defaultView), Active: view == ""},
			{Label: l.T(msgTaxViewSEO), Href: a.taxView(kind, seoView), Active: view == seoView},
		},
		Empty: ui.Empty{Icon: "tag", Title: l.T(msgTaxEmptyTitle, i18n.A("kind", kind)), Body: l.T(msgTaxEmptyBody),
			Actions: []ui.Button{{Label: l.T(msgTaxNewTerm), Href: a.adminPath + "/settings/taxonomies/new?kind=" + url.QueryEscape(kind), Variant: "primary", Attrs: map[string]string{"data-hm-open": "new-term"}}}},
	}
	var order []orderNode // this kind's terms in tree order, for the move buttons
	for _, n := range nodes {
		if n.Kind == kind {
			p := n.ParentID
			if n.Depth == 0 {
				p = nil
			}
			order = append(order, orderNode{ID: n.ID, Parent: p})
		}
	}
	for _, n := range nodes {
		if n.Kind != kind {
			continue
		}
		id := n.ID.String()
		label := n.Name
		if n.Depth > 0 {
			label = l.T(msgTaxRowLevel, i18n.A("name", n.Name), i18n.A("n", strconv.Itoa(n.Depth+1)))
		}
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: label, Cells: []ui.Cell{
			{Text: n.Name, Depth: min(n.Depth, 8), Link: a.adminPath + "/settings/taxonomies/terms/" + id}, {Text: n.Slug, Mono: true}, {Text: strconv.Itoa(n.Count)},
		}, Actions: []ui.Action{
			a.termMoveAction(l, "up", id, n.Name, kind, order), a.termMoveAction(l, "down", id, n.Name, kind, order),
			a.termMoveAction(l, "indent", id, n.Name, kind, order), a.termMoveAction(l, "outdent", id, n.Name, kind, order),
			{Label: l.T(msgCommonEdit), Href: a.adminPath + "/settings/taxonomies/terms/" + id},
			{Label: l.T(msgTaxMerge), Href: a.adminPath + "/settings/taxonomies/terms/" + id + "/merge"},
			{Label: l.T(msgCommonDelete), Href: a.adminPath + "/settings/taxonomies/terms/" + id + "/delete", Post: a.adminPath + "/settings/taxonomies/terms/" + id + "/delete", Danger: true, ConfirmLabel: l.T(msgTaxDeleteTerm),
				Confirm: deleteTermWarning(l, n)},
		}})
	}
	// Tree order stays, but the term just created leads its kind (page 1, no paging here);
	// its row keeps the depth indent.
	t.CreatedID = createdID(r)
	t.Rows = pinFirst(t.Rows, t.CreatedID)
	d.Table = t
	if view == seoView {
		d.Table = a.termsSEOTable(ctx, l, t, nodes, kind)
	}
	a.markTable(r, &d.Table, marks)
	d.Form = termFormOptions(l, nodes, kinds, kind, termForm{})
	d.Actions = []ui.Button{{Label: l.T(msgTaxNewTerm), Href: a.adminPath + "/settings/taxonomies/new?kind=" + url.QueryEscape(kind), Variant: "primary", Icon: "plus", Attrs: map[string]string{"data-hm-open": "new-term"}}}
	v := a.NewView(w, r, l.T(msgTaxTitle))
	v.Data = d
	a.Render(w, r, http.StatusOK, "taxonomies/list", v)
}

// renderTermNew renders the New term page, the no-JS twin of the list dialog
// and the 422 target of a failed create.
func (a *Admin) renderTermNew(w http.ResponseWriter, r *http.Request, status int, kind string, f termForm) {
	l := a.requestLocalizer(r)
	nodes, err := a.termNodes(r.Context())
	if err != nil {
		a.serverErrorT(w, r, msgTaxTermsLoadFail, err)
		return
	}
	kinds := kindsOf(nodes)
	kind = currentKind(kinds, kind)
	if f.Errors == nil {
		f.Errors = map[string]string{}
	}
	f = termFormOptions(l, nodes, kinds, kind, f)
	f.Back = a.taxBase(kind)
	for _, k := range []struct{ id, label string }{{"name", l.T(msgCommonName)}, {"slug", l.T(msgTaxSlug)}, {"new_kind", l.T(msgTaxNewKind)}, {"parent", l.T(msgTaxParent)}, {"description", l.T(msgCommonDescription)}, {"seo_title", l.T(msgSEOTitle)}, {"seo_description", l.T(msgSEODescription)}, {"seo_canonical", l.T(msgSEOCanonicalURL)}, {"seo_og_image", l.T(msgSEOSocialImage)}} {
		if m := f.Errors[k.id]; m != "" {
			f.Summary = append(f.Summary, ui.FieldError{ID: k.id, Label: k.label, Message: m})
		}
	}
	v := a.NewView(w, r, l.T(msgTaxNewTerm))
	v.Data = f
	v.Width = "narrow"
	a.Render(w, r, status, "taxonomies/new", v)
}

func (a *Admin) handleTermNew(w http.ResponseWriter, r *http.Request) {
	if a.deps.Content.Terms == nil {
		a.unavailableT(w, r, msgTaxUnavailable)
		return
	}
	a.renderTermNew(w, r, http.StatusOK, r.URL.Query().Get("kind"), termForm{})
}

func kindSet(kinds []string) map[string]bool {
	m := map[string]bool{}
	for _, k := range kinds {
		m[k] = true
	}
	return m
}

func deleteTermWarning(l i18n.Localizer, n termNode) string {
	msg := l.Plural(msgTaxDeleteWarning, n.Count, i18n.A("name", n.Name))
	if n.HasChildren {
		msg += " " + l.T(msgTaxChildrenMove)
	}
	return msg + " " + l.T(msgTaxCannotUndo)
}

func (a *Admin) handleTaxonomies(w http.ResponseWriter, r *http.Request) {
	if a.deps.Content.Terms == nil {
		a.unavailableT(w, r, msgTaxUnavailable)
		return
	}
	a.renderTaxonomies(w, r, r.URL.Query().Get("kind"))
}

// termFieldError maps a taxonomy service error onto the form.
func termFieldError(l i18n.Localizer, f *termForm, err error) bool {
	switch {
	case errors.Is(err, taxonomy.ErrTermSlugConflict):
		f.Errors["slug"] = l.T(msgTaxErrSlugTaken)
	case errors.Is(err, taxonomy.ErrTermParentInvalid):
		f.Errors["parent"] = l.T(msgTaxErrParentLoop)
	case errors.Is(err, taxonomy.ErrTermParentNotFound):
		f.Errors["parent"] = l.T(msgTaxErrParentGone)
	case errors.Is(err, taxonomy.ErrInvalidKind):
		f.Errors["new_kind"] = l.T(msgTaxErrKind)
	case errors.Is(err, taxonomy.ErrInvalidName):
		f.Errors["name"] = l.T(msgTaxErrName)
	case errors.Is(err, taxonomy.ErrInvalidSlug):
		f.Errors["slug"] = l.T(msgTaxErrSlug)
	case errors.Is(err, taxonomy.ErrInvalidDescription):
		f.Errors["description"] = l.T(msgTaxErrDescription)
	case errors.Is(err, taxonomy.ErrInvalidSEO):
		id, msg := "seo_canonical", l.T(msgSEOErrCanonical)
		var fe *taxonomy.SEOFieldError
		if errors.As(err, &fe) {
			switch fe.Field {
			case taxonomy.SEOFieldTitle:
				id, msg = "seo_title", l.T(msgTaxErrSEOTitle)
			case taxonomy.SEOFieldDescription:
				id, msg = "seo_description", l.T(msgTaxErrSEODescription)
			case taxonomy.SEOFieldOGImage:
				id, msg = "seo_og_image", l.T(msgTaxErrOGImage)
			}
		}
		f.Errors[id] = msg
	default:
		return false
	}
	return true
}

func readTermForm(r *http.Request) termForm {
	_ = r.ParseForm()
	g := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	return termForm{Kind: g("kind"), NewKind: strings.ToLower(g("new_kind")), Name: g("name"), Slug: g("slug"), Desc: g("description"), Parent: g("parent"), SEO: seoFromForm(r), Errors: map[string]string{}}
}

func (a *Admin) handleTermCreate(w http.ResponseWriter, r *http.Request) {
	ts := a.deps.Content.Terms
	if ts == nil {
		a.unavailableT(w, r, msgTaxUnavailable)
		return
	}
	l := a.requestLocalizer(r)
	f := readTermForm(r)
	kind := f.Kind
	if f.NewKind != "" {
		kind = f.NewKind
	}
	in := taxonomy.CreateTermInput{Kind: kind, Name: f.Name, Slug: f.Slug, Description: f.Desc}
	if id, err := uuid.Parse(f.Parent); err == nil && f.NewKind == "" {
		in.ParentID = &id
	}
	if f.Name == "" {
		f.Errors["name"] = l.T(msgTaxNameEmpty)
		a.renderTermNew(w, r, http.StatusUnprocessableEntity, f.Kind, f)
		return
	}
	t, err := ts.CreateTerm(r.Context(), in)
	if err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if termFieldError(l, &f, err) {
			a.renderTermNew(w, r, http.StatusUnprocessableEntity, f.Kind, f)
			return
		}
		a.serverErrorT(w, r, msgTaxCreateFail, err)
		return
	}
	a.audit(r, AuditTermCreated, t.ID.String(), termAuditDetail(t))
	a.flashT(w, r, "success", msgTaxAdded, i18n.A("name", t.Name))
	Redirect(w, r, createdRedirect(a.taxBase(t.Kind), t.ID.String()))
}

// termAuditDetail is the audit detail of a term write.
func termAuditDetail(t *taxonomy.Term) map[string]any {
	return map[string]any{"name": t.Name, "slug": t.Slug, "kind": t.Kind}
}

func (a *Admin) loadTerm(w http.ResponseWriter, r *http.Request) (*taxonomy.Term, bool) {
	ts := a.deps.Content.Terms
	id, ok := uuidParam(r, "id")
	if !ok || ts == nil {
		a.termNotFound(w, r)
		return nil, false
	}
	t, err := ts.GetTerm(r.Context(), id)
	if err != nil {
		if errors.Is(err, taxonomy.ErrTermNotFound) {
			a.termNotFound(w, r)
		} else {
			a.serverErrorT(w, r, msgTaxLoadFail, err)
		}
		return nil, false
	}
	return t, true
}

// termNotFound is the 404 of the term screens.
func (a *Admin) termNotFound(w http.ResponseWriter, r *http.Request) {
	a.errorBackT(w, r, http.StatusNotFound, msgTaxNotFound, msgTaxNotFoundBody, a.adminPath+"/settings/taxonomies", msgTaxBack)
}

func (a *Admin) renderTermEdit(w http.ResponseWriter, r *http.Request, status int, t *taxonomy.Term, f termForm) {
	l := a.requestLocalizer(r)
	nodes, _ := a.termNodes(r.Context())
	f.ID, f.Kind = t.ID.String(), t.Kind
	f.KindPrefix = l.T(msgTaxKindPrefix) + " "
	f.ParentOptions = parentOptions(l, nodes, t.Kind, f.Parent, t.ID.String())
	f.Back = a.taxBase(t.Kind)
	f.Actions = nil
	if b := a.historyButton(r.Context(), "terms", f.ID); b != nil {
		f.Actions = []ui.Button{*b}
	}
	f.Crumbs = a.areaCrumbs("taxonomies", Crumb{Label: t.Kind, Href: a.taxBase(t.Kind)}, Crumb{Label: t.Name})
	if f.Errors == nil {
		f.Errors = map[string]string{}
	}
	f.Summary = nil
	for _, k := range []struct{ id, label string }{{"name", l.T(msgCommonName)}, {"slug", l.T(msgTaxSlug)}, {"parent", l.T(msgTaxParent)}, {"description", l.T(msgCommonDescription)}, {"seo_title", l.T(msgSEOTitle)}, {"seo_description", l.T(msgSEODescription)}, {"seo_canonical", l.T(msgSEOCanonicalURL)}, {"seo_og_image", l.T(msgSEOSocialImage)}} {
		if m := f.Errors[k.id]; m != "" {
			f.Summary = append(f.Summary, ui.FieldError{ID: k.id, Label: k.label, Message: m})
		}
	}
	in := seoInput{Title: t.Name, MetaTitle: f.SEO.Title, MetaDescription: f.SEO.Description, Slug: t.Slug, Canonical: f.SEO.Canonical,
		Mode: ModeMetaOnly, NoKeyword: true, NoLLMs: true, Kind: seo.KindTaxonomy, TermKind: t.Kind, Term: t.Name,
		Path: termPath(nodes, t)}
	if a.deps.BaseURL != nil {
		in.BaseURL = a.deps.BaseURL(r)
	}
	a.withSEOSettings(r, &in, "")
	f.Panel = buildPanel(l, in, l.T(msgSEONounTerm))
	f.Locales = a.termLocalesFor(r, t)
	f.Panel.JSONLDNote = l.T(msgSEOTermJSONLDNote)
	v := a.NewView(w, r, l.T(msgTaxEditTitle, i18n.A("name", t.Name)))
	v.Data = f
	v.Width = "narrow"
	v.Crumbs = f.Crumbs
	a.Render(w, r, status, "taxonomies/term", v)
}

// termPath is the public path of a term: its kind, then the slugs from the
// top-level ancestor down to the term.
func termPath(nodes []termNode, t *taxonomy.Term) string {
	byID := make(map[uuid.UUID]termNode, len(nodes))
	for _, n := range nodes {
		byID[n.ID] = n
	}
	chain := []string{t.Slug}
	seen := map[uuid.UUID]bool{t.ID: true}
	for pid := t.ParentID; pid != nil && !seen[*pid]; {
		p, ok := byID[*pid]
		if !ok {
			break
		}
		seen[p.ID] = true
		chain = append([]string{p.Slug}, chain...)
		pid = p.ParentID
	}
	return "/" + t.Kind + "/" + strings.Join(chain, "/")
}

func (a *Admin) handleTermEdit(w http.ResponseWriter, r *http.Request) {
	t, ok := a.loadTerm(w, r)
	if !ok {
		return
	}
	f := termForm{Name: t.Name, Slug: t.Slug, Desc: t.Description}
	if t.SEO != nil {
		f.SEO = seoForm{Title: t.SEO.MetaTitle, Description: t.SEO.MetaDescription, Canonical: t.SEO.CanonicalURL, OGImage: t.SEO.OGImage, NoIndex: t.SEO.NoIndex}
	}
	if t.ParentID != nil {
		f.Parent = t.ParentID.String()
	}
	a.renderTermEdit(w, r, http.StatusOK, t, f)
}

func (a *Admin) handleTermSave(w http.ResponseWriter, r *http.Request) {
	t, ok := a.loadTerm(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	f := readTermForm(r)
	if f.Name == "" {
		f.Errors["name"] = l.T(msgTaxNameEmpty)
		a.renderTermEdit(w, r, http.StatusUnprocessableEntity, t, f)
		return
	}
	desc := f.Desc
	in := taxonomy.UpdateTermInput{ID: t.ID, Name: f.Name, Slug: f.Slug, Description: &desc,
		SEO: &taxonomy.TermSEO{MetaTitle: f.SEO.Title, MetaDescription: f.SEO.Description, CanonicalURL: f.SEO.Canonical, OGImage: f.SEO.OGImage, NoIndex: f.SEO.NoIndex}}
	if pid, err := uuid.Parse(f.Parent); err == nil {
		in.ParentID = &pid
	} else {
		in.ClearParent = true
	}
	if f.Slug == "" {
		in.Slug = taxonomy.Slugify(f.Name)
	}
	saved, err := a.deps.Content.Terms.UpdateTerm(r.Context(), in)
	if err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		if termFieldError(l, &f, err) {
			a.renderTermEdit(w, r, http.StatusUnprocessableEntity, t, f)
			return
		}
		if errors.Is(err, taxonomy.ErrTermNotFound) {
			a.termNotFound(w, r)
			return
		}
		a.serverErrorT(w, r, msgTaxSaveFail, err)
		return
	}
	a.audit(r, AuditTermUpdated, t.ID.String(), termAuditDetail(saved))
	a.flashT(w, r, "success", msgTaxSaved)
	Redirect(w, r, a.taxBase(t.Kind))
}

type mergeData struct {
	ID, Name, Kind string
	Count          int
	Targets        []ui.Option
	Crumbs         []ui.Crumb
	Error          string
	Summary        []ui.FieldError
	Warning        string // what the merge does, in numbers
}

func (a *Admin) renderMerge(w http.ResponseWriter, r *http.Request, status int, t *taxonomy.Term, errID string) {
	l := a.requestLocalizer(r)
	errMsg := ""
	if errID != "" {
		errMsg = l.T(errID)
	}
	nodes, _ := a.termNodes(r.Context())
	d := mergeData{ID: t.ID.String(), Name: t.Name, Kind: t.Kind, Error: errMsg, Crumbs: a.areaCrumbs("taxonomies", Crumb{Label: t.Kind, Href: a.taxBase(t.Kind)}, Crumb{Label: l.T(msgTaxMergeTitle, i18n.A("name", t.Name))})}
	d.Targets = []ui.Option{{Value: "", Label: l.T(msgTaxChooseTerm), Selected: true}}
	for _, n := range nodes {
		if n.ID == t.ID {
			d.Count = n.Count
			continue
		}
		if n.Kind == t.Kind {
			d.Targets = append(d.Targets, ui.Option{Value: n.ID.String(), Label: strings.Repeat("— ", n.Depth) + n.Name})
		}
	}
	if errMsg != "" {
		d.Summary = []ui.FieldError{{ID: "into", Label: l.T(msgTaxMergeInto), Message: errMsg}}
	}
	d.Warning = l.Plural(msgTaxMergeWarning, d.Count, i18n.A("name", t.Name))
	v := a.NewView(w, r, l.T(msgTaxMergeTitle, i18n.A("name", t.Name)))
	v.Data = d
	v.Width = "narrow"
	v.Crumbs = d.Crumbs
	a.Render(w, r, status, "taxonomies/merge", v)
}

func (a *Admin) handleTermMergeForm(w http.ResponseWriter, r *http.Request) {
	t, ok := a.loadTerm(w, r)
	if !ok {
		return
	}
	a.renderMerge(w, r, http.StatusOK, t, "")
}

func (a *Admin) handleTermMerge(w http.ResponseWriter, r *http.Request) {
	t, ok := a.loadTerm(w, r)
	if !ok {
		return
	}
	into, err := uuid.Parse(r.PostFormValue("into"))
	if err != nil {
		a.renderMerge(w, r, http.StatusUnprocessableEntity, t, msgTaxMergeChoose)
		return
	}
	target, err := a.deps.Content.Terms.GetTerm(r.Context(), into)
	if err != nil {
		a.renderMerge(w, r, http.StatusUnprocessableEntity, t, msgTaxMergeGone)
		return
	}
	switch err := a.deps.Content.Terms.MergeTerms(r.Context(), t.ID, into); {
	case err == nil:
	case errors.Is(err, taxonomy.ErrMergeHasChilds):
		a.renderMerge(w, r, http.StatusUnprocessableEntity, t, msgTaxMergeChildren)
		return
	case errors.Is(err, taxonomy.ErrMergeKind), errors.Is(err, taxonomy.ErrMergeSameTerm):
		a.renderMerge(w, r, http.StatusUnprocessableEntity, t, msgTaxMergeKind)
		return
	default:
		a.serverErrorT(w, r, msgTaxMergeFail, err)
		return
	}
	a.audit(r, AuditTermMerged, t.ID.String(), map[string]any{"into": into.String()})
	a.flashT(w, r, "success", msgTaxMerged, i18n.A("name", t.Name), i18n.A("into", target.Name))
	Redirect(w, r, a.taxBase(t.Kind))
}

func (a *Admin) handleTermDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	t, ok := a.loadTerm(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{Title: l.T(msgTaxDeleteTitle, i18n.A("name", t.Name)), Message: l.T(msgTaxDeleteMessage), Post: a.adminPath + "/settings/taxonomies/terms/" + t.ID.String() + "/delete", Label: l.T(msgTaxDeleteTerm), Back: a.taxBase(t.Kind), Danger: true})
}

func (a *Admin) handleTermDelete(w http.ResponseWriter, r *http.Request) {
	t, ok := a.loadTerm(w, r)
	if !ok {
		return
	}
	if err := a.deps.Content.Terms.DeleteTerm(r.Context(), t.ID); err != nil {
		if a.branchRefused(w, r, err) {
			return
		}
		a.serverErrorT(w, r, msgTaxDeleteFail, err)
		return
	}
	a.audit(r, AuditTermDeleted, t.ID.String(), termAuditDetail(t))
	a.flashT(w, r, "success", msgTaxDeleted, i18n.A("name", t.Name))
	Redirect(w, r, a.taxBase(t.Kind))
}
