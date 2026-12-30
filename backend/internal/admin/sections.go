package admin

import (
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/sectiontemplate"
)

const sectionsPerPage = 25

var (
	msgCommonTags   = i18n.AM("admin.common.tags", "Tags")
	msgCommonEdit   = i18n.AM("admin.common.edit", "Edit")
	msgCommonDelete = i18n.AM("admin.common.delete", "Delete")

	msgSectionsUnavailable  = i18n.AM("admin.sections.unavailable", "Section templates is not available on this server.")
	msgSectionsListLoad     = i18n.AM("admin.sections.list_load", "The section templates could not be loaded.")
	msgSectionsLoad         = i18n.AM("admin.sections.load", "The template could not be loaded.")
	msgSectionsNotFound     = i18n.AM("admin.sections.not_found", "Template not found")
	msgSectionsNotFoundBody = i18n.AM("admin.sections.not_found_body", "That section template does not exist.")
	msgSectionsBack         = i18n.AM("admin.sections.back", "Back to section templates")
	msgSectionsSaveFail     = i18n.AM("admin.sections.save_fail", "The template could not be saved.")
	msgSectionsDeleteFail   = i18n.AM("admin.sections.delete_fail", "The template could not be deleted.")
	msgSectionsTitle        = i18n.AM("admin.sections.title", "Templates")
	msgSectionsColUsed      = i18n.AM("admin.sections.col_used", "Times used")
	msgSectionsColUpdated   = i18n.AM("admin.sections.col_updated", "Updated")
	msgSectionsSearch       = i18n.AM("admin.sections.search", "Search templates")
	msgSectionsEmpty        = i18n.AM("admin.sections.empty", "No templates")
	msgSectionsEmptyBody    = i18n.AM("admin.sections.empty_body", "Save a selection in the builder (\"Save as template…\") to reuse it on other pages.")
	msgSectionsEmptyAction  = i18n.AM("admin.sections.empty_action", "Open a page to start")
	msgSectionsDeleteTpl    = i18n.AM("admin.sections.delete_template", "Delete template")
	msgSectionsDeleteConf   = i18n.AM("admin.sections.delete_confirm", "The template {name} is deleted. Sections already added to pages from it stay as they are.")
	msgSectionsKindLayout   = i18n.AM("admin.sections.kind_layout", "Layout")
	msgSectionsEditTitle    = i18n.AM("admin.sections.edit_title", "Edit section template {name}")
	msgSectionsNameEmpty    = i18n.AM("admin.sections.name_empty", "Enter a name")
	msgSectionsNameLong     = i18n.AM("admin.sections.name_long", "Use at most 255 characters")
	msgSectionsDescLong     = i18n.AM("admin.sections.description_long", "Use at most 1000 characters")
	msgSectionsTagsMany     = i18n.AM("admin.sections.tags_many", "Use at most 20 tags")
	msgSectionsTagLong      = i18n.AM("admin.sections.tag_long", "Each tag is at most 40 characters")
	msgSectionsSaved        = i18n.AM("admin.sections.saved", "Section template saved.")
	msgSectionsDeleted      = i18n.AM("admin.sections.deleted", "Section template deleted.")
	msgSectionsDeleteTitle  = i18n.AM("admin.sections.delete_title", "Delete the section template {name}?")
	msgSectionsDeleteMsg    = i18n.AM("admin.sections.delete_msg", "Sections already added to pages from it stay as they are.")
	_                       = i18n.AP("admin.sections.used", "used {n} times", "one", "used {n} time")
)

// Section templates are saved from the page editor ("Save as section template",
// v1-12); these screens list, rename and delete them.
func (a *Admin) mountSections(authed *httpx.Group) {
	authed.HandleFunc("GET /theme/templates", a.handleSections)
	authed.HandleFunc("GET /theme/templates/{id}", a.handleSectionEdit)
	authed.HandleFunc("POST /theme/templates/{id}", a.handleSectionSave)
	authed.HandleFunc("GET /theme/templates/{id}/delete", a.handleSectionDeleteForm)
	authed.HandleFunc("POST /theme/templates/{id}/delete", a.handleSectionDelete)
}

func (a *Admin) sectionStore(w http.ResponseWriter, r *http.Request) (SectionStore, bool) {
	if a.deps.Growth.Sections == nil {
		a.unavailableT(w, r, msgSectionsUnavailable)
		return nil, false
	}
	return a.deps.Growth.Sections, true
}

func (a *Admin) handleSections(w http.ResponseWriter, r *http.Request) {
	ss, ok := a.sectionStore(w, r)
	if !ok {
		return
	}
	q, typ := strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query().Get("type")
	page := pageParam(r)
	res, err := ss.List(r.Context(), &sectiontemplate.ListFilter{Search: q, SectionType: typ}, sectionsPerPage, (page-1)*sectionsPerPage)
	if err != nil {
		a.logger().Error("list section templates failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgSectionsListLoad)
		return
	}
	v := a.newViewT(w, r, msgSectionsTitle)
	l := v.localizer()
	// The type filter offers the types that exist.
	types := map[string]bool{}
	if all, err := ss.List(r.Context(), &sectiontemplate.ListFilter{}, 100, 0); err == nil {
		for _, t := range all.Items {
			types[t.SectionType] = true
		}
	}
	typeNames := make([]string, 0, len(types))
	for t := range types {
		typeNames = append(typeNames, t)
	}
	sort.Strings(typeNames)
	opts := []ui.Option{{Value: "", Label: l.T(msgCommonAllKinds), Selected: typ == ""}}
	for _, t := range typeNames {
		opts = append(opts, ui.Option{Value: t, Label: templateKind(l, t), Selected: t == typ})
	}
	query := url.Values{}
	if q != "" {
		query.Set("q", q)
	}
	if typ != "" {
		query.Set("type", typ)
	}
	t := ui.Table{
		ID: "sections", Caption: l.T(msgSectionsTitle), BaseURL: a.adminPath + "/theme/templates", CSRF: csrfToken(r.Context()),
		Columns: []ui.Col{{Key: "name", Label: l.T(msgCommonName)}, {Key: "type", Label: l.T(msgCommonKind)}, {Key: "tags", Label: l.T(msgCommonTags)}, {Key: "used", Label: l.T(msgSectionsColUsed), Align: "right"}, {Key: "updated", Label: l.T(msgSectionsColUpdated)}},
		Query:   q, SearchLabel: l.T(msgSectionsSearch), Filters: []ui.Filter{{Name: "type", Label: l.T(msgCommonKind), Options: opts}},
		Page: ui.Pagination{Page: page, PerPage: sectionsPerPage, Total: res.Total, BaseURL: a.adminPath + "/theme/templates", Query: query},
		Empty: ui.Empty{Icon: "file-text", Title: l.T(msgSectionsEmpty), Body: l.T(msgSectionsEmptyBody),
			Actions: []ui.Button{{Label: l.T(msgSectionsEmptyAction), Href: a.adminPath + "/entities", Variant: "primary"}}},
	}
	for _, s := range res.Items {
		id := s.ID.String()
		t.Rows = append(t.Rows, ui.Row{ID: id, Label: s.Name, Cells: []ui.Cell{
			{Text: s.Name, Link: a.adminPath + "/theme/templates/" + id}, {Text: templateKind(l, s.SectionType)}, {Text: strings.Join(s.Tags, ", "), Mono: true}, {Text: strconv.Itoa(s.UsageCount)}, {Text: fmtDate(s.UpdatedAt)},
		}, Actions: []ui.Action{
			{Label: l.T(msgCommonEdit), Href: a.adminPath + "/theme/templates/" + id},
			{Label: l.T(msgCommonDelete), Href: a.adminPath + "/theme/templates/" + id + "/delete", Post: a.adminPath + "/theme/templates/" + id + "/delete", Danger: true, ConfirmLabel: l.T(msgSectionsDeleteTpl),
				Confirm: l.T(msgSectionsDeleteConf, i18n.A("name", s.Name))},
		}})
	}
	v.Data = t
	a.Render(w, r, http.StatusOK, "sections/list", v)
}

// templateKind is what the Templates list shows as a template's kind: "Layout"
// for a builder template, the section type for an older section template.
func templateKind(l i18n.Localizer, sectionType string) string {
	if sectionType == treeTemplateType {
		return l.T(msgSectionsKindLayout)
	}
	return sectionType
}

type sectionForm struct {
	ID, Name, Description, Tags, Type, Content string
	Layout                                     bool
	Used                                       int
	Errors                                     map[string]string
	Summary                                    []ui.FieldError
}

func (a *Admin) loadSection(w http.ResponseWriter, r *http.Request) (*sectiontemplate.SectionTemplate, bool) {
	ss, ok := a.sectionStore(w, r)
	if !ok {
		return nil, false
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err == nil {
		var s *sectiontemplate.SectionTemplate
		if s, err = ss.Get(r.Context(), id); err == nil {
			return s, true
		}
		if !errors.Is(err, sectiontemplate.ErrTemplateNotFound) {
			a.logger().Error("load section template failed", "err", err)
			a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgSectionsLoad)
			return nil, false
		}
	}
	a.errorBackT(w, r, http.StatusNotFound, msgSectionsNotFound, msgSectionsNotFoundBody, a.adminPath+"/theme/templates", msgSectionsBack)
	return nil, false
}

func sectionFormFrom(s *sectiontemplate.SectionTemplate) sectionForm {
	pretty, err := jsonx.IndentValue(s.Content)
	if err != nil {
		pretty = s.Content
	}
	return sectionForm{ID: s.ID.String(), Name: s.Name, Description: s.Description, Tags: strings.Join(s.Tags, ", "), Type: s.SectionType, Layout: s.SectionType == treeTemplateType, Content: string(pretty), Used: s.UsageCount}
}

func (a *Admin) renderSectionForm(w http.ResponseWriter, r *http.Request, status int, f sectionForm) {
	v := a.newViewT(w, r, msgSectionsEditTitle, i18n.A("name", f.Name))
	f.Summary = nil
	for _, k := range []struct{ id, label string }{{"name", v.T(msgCommonName)}, {"description", v.T(msgCommonDescription)}, {"tags", v.T(msgCommonTags)}} {
		if m := f.Errors[k.id]; m != "" {
			f.Summary = append(f.Summary, ui.FieldError{ID: k.id, Label: k.label, Message: m})
		}
	}
	v.Crumbs = a.areaCrumbs("templates", Crumb{Label: f.Name})
	v.Data = f
	v.Width = "narrow"
	a.Render(w, r, status, "sections/edit", v)
}

func (a *Admin) handleSectionEdit(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadSection(w, r)
	if !ok {
		return
	}
	a.renderSectionForm(w, r, http.StatusOK, sectionFormFrom(s))
}

func parseTags(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range strings.Split(s, ",") {
		t = strings.TrimSpace(t)
		if t != "" && !seen[strings.ToLower(t)] {
			seen[strings.ToLower(t)] = true
			out = append(out, t)
		}
	}
	return out
}

func (a *Admin) handleSectionSave(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadSection(w, r)
	if !ok {
		return
	}
	f := sectionFormFrom(s)
	f.Name, f.Description, f.Tags = strings.TrimSpace(r.PostFormValue("name")), strings.TrimSpace(r.PostFormValue("description")), strings.TrimSpace(r.PostFormValue("tags"))
	f.Errors = map[string]string{}
	l := a.requestLocalizer(r)
	tags := parseTags(f.Tags)
	switch {
	case f.Name == "":
		f.Errors["name"] = l.T(msgSectionsNameEmpty)
	case utf8.RuneCountInString(f.Name) > 255:
		f.Errors["name"] = l.T(msgSectionsNameLong)
	}
	if utf8.RuneCountInString(f.Description) > 1000 {
		f.Errors["description"] = l.T(msgSectionsDescLong)
	}
	if len(tags) > 20 {
		f.Errors["tags"] = l.T(msgSectionsTagsMany)
	}
	for _, t := range tags {
		if utf8.RuneCountInString(t) > 40 {
			f.Errors["tags"] = l.T(msgSectionsTagLong)
		}
	}
	if len(f.Errors) > 0 {
		a.renderSectionForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	if _, err := a.deps.Growth.Sections.Update(r.Context(), s.ID, &sectiontemplate.UpdateInput{Name: f.Name, Description: f.Description, Tags: tags}); err != nil {
		var ve *sectiontemplate.ValidationError
		if errors.As(err, &ve) {
			f.Errors["name"] = ve.Message
			a.renderSectionForm(w, r, http.StatusUnprocessableEntity, f)
			return
		}
		a.logger().Error("save section template failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgSectionsSaveFail)
		return
	}
	a.audit(r, AuditTemplateSaved, s.ID.String(), map[string]any{"name": f.Name})
	a.flashT(w, r, "success", msgSectionsSaved)
	http.Redirect(w, r, a.adminPath+"/theme/templates", http.StatusSeeOther)
}

func (a *Admin) handleSectionDeleteForm(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadSection(w, r)
	if !ok {
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{Title: l.T(msgSectionsDeleteTitle, i18n.A("name", s.Name)), Message: l.T(msgSectionsDeleteMsg),
		Post: a.adminPath + "/theme/templates/" + s.ID.String() + "/delete", Label: l.T(msgSectionsDeleteTpl), Back: a.adminPath + "/theme/templates", Danger: true})
}

func (a *Admin) handleSectionDelete(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadSection(w, r)
	if !ok {
		return
	}
	if err := a.deps.Growth.Sections.Delete(r.Context(), s.ID); err != nil && !errors.Is(err, sectiontemplate.ErrTemplateNotFound) {
		a.logger().Error("delete section template failed", "err", err)
		a.errorT(w, r, http.StatusInternalServerError, msgErrSomething, msgSectionsDeleteFail)
		return
	}
	a.audit(r, AuditTemplateDeleted, s.ID.String(), map[string]any{"name": s.Name})
	a.flashT(w, r, "success", msgSectionsDeleted)
	Redirect(w, r, a.adminPath+"/theme/templates")
}
