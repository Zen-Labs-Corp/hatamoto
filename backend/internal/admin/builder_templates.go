package admin

import (
	"encoding/json/jsontext"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/sectiontemplate"
)

// Tree templates live in the section-template table: a row whose section_type
// is treeTemplateType holds {"v":1,"nodes":[...]}. Rows of any other type are
// the older section templates; they insert as one component node.
const (
	treeTemplateType = "hm-tree"
	// treeTemplateMax is the stored content limit (the store's own is the same).
	treeTemplateMax = 512 * 1024
	// templateListMax bounds the template list the palette carries.
	templateListMax = 100
)

func (a *Admin) mountBuilderTemplates(w *httpx.Group) {
	w.HandleFunc("POST /entities/{id}/builder/template", a.handleSaveTemplate)
	w.HandleFunc("GET /builder/templates/{id}", a.handleTemplateNodes)
	w.HandleFunc("POST /entities/{id}/builder/paste", a.handleBuilderPaste)
}

type saveTemplateRequest struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	NodeID      string         `json:"nodeId"`
	Page        bool           `json:"page"`
	Doc         jsontext.Value `json:"doc"`
}

// Admin text of the builder's template replies.
var (
	msgBuilderTemplatesUnavailable = i18n.AM("admin.builder.templates_unavailable", "Templates are not available on this site.")
	msgBuilderTemplateNameInvalid  = i18n.AM("admin.builder.template_name_invalid", "Name the template, using at most 255 characters.")
	msgBuilderTemplateDescLong     = i18n.AM("admin.builder.template_desc_long", "Use at most 1000 characters for the description.")
	msgBuilderTemplateEmpty        = i18n.AM("admin.builder.template_empty", "There is nothing to save as a template yet.")
	msgBuilderTemplateBuildFail    = i18n.AM("admin.builder.template_build_fail", "The template could not be built.")
	msgBuilderTemplatePartSlot     = i18n.AM("admin.builder.template_part_slot", "A template cannot hold the Content slot of a layout part.")
	msgBuilderTemplateTooLarge     = i18n.AM("admin.builder.template_too_large", "This is too large to save as a template.")
	msgBuilderTemplateSaveFail     = i18n.AM("admin.builder.template_save_fail", "The template could not be saved.")
	msgBuilderTemplateMissing      = i18n.AM("admin.builder.template_missing", "No such template.")
	msgBuilderTemplateLoadFail     = i18n.AM("admin.builder.template_load_fail", "The template could not be loaded.")
	msgBuilderTemplateNothing      = i18n.AM("admin.builder.template_nothing", "This template has nothing this version can insert.")
	msgBuilderTemplateSectionType  = i18n.AM("admin.builder.template_section_type", "The section type “{type}” is not in this theme.")
)

func (a *Admin) templateProblem(w http.ResponseWriter, status int, code, msg string) {
	a.writeJSON(w, status, map[string]string{"code": code, "error": msg})
}

// handleSaveTemplate stores a subtree (nodeId) or the whole page of the posted
// doc as a tree template. Nothing is stored unless the nodes are a valid doc.
func (a *Admin) handleSaveTemplate(w http.ResponseWriter, r *http.Request) {
	e, _, ok := a.builderGate(w, r)
	if !ok {
		return
	}
	ts := a.deps.Content.Templates
	if ts == nil {
		a.templateProblem(w, http.StatusNotFound, "unavailable", a.T(r, msgBuilderTemplatesUnavailable))
		return
	}
	var req saveTemplateRequest
	if status, _ := jsonx.DecodeRequest(w, r, &req, builderSaveMaxBody); status != 0 {
		a.templateProblem(w, status, "bad_request", a.T(r, msgBuilderBadBody))
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 255 {
		a.templateProblem(w, http.StatusUnprocessableEntity, "invalid_name", a.T(r, msgBuilderTemplateNameInvalid))
		return
	}
	if len([]rune(req.Description)) > 1000 {
		a.templateProblem(w, http.StatusUnprocessableEntity, "invalid_description", a.T(r, msgBuilderTemplateDescLong))
		return
	}
	doc := (*builder.Doc)(nil)
	if len(req.Doc) > 0 {
		var err error
		if doc, err = builder.Parse(req.Doc); err != nil {
			a.templateProblem(w, http.StatusUnprocessableEntity, "invalid_page_doc", sentence(err.Error()))
			return
		}
	} else {
		doc, _ = builderDoc(e)
	}
	src := doc.Nodes
	if req.NodeID != "" && !req.Page {
		n, _ := doc.Find(req.NodeID)
		if n == nil {
			a.templateProblem(w, http.StatusUnprocessableEntity, "unknown_node", a.T(r, msgBuilderNotInPage))
			return
		}
		src = []*builder.Node{n}
	}
	if len(src) == 0 {
		a.templateProblem(w, http.StatusUnprocessableEntity, "empty", a.T(r, msgBuilderTemplateEmpty))
		return
	}
	if raw, err := jsonx.Marshal(&builder.Doc{V: 2, Nodes: src}); err != nil {
		a.serverErrorT(w, r, msgBuilderTemplateBuildFail, err)
		return
	} else if _, err := builder.Parse(raw); err != nil {
		a.templateProblem(w, http.StatusUnprocessableEntity, "invalid_page_doc", sentence(err.Error()))
		return
	}
	if builder.SlotCount(&builder.Doc{Nodes: src}) > 0 {
		a.templateProblem(w, http.StatusUnprocessableEntity, "part_slot", a.T(r, msgBuilderTemplatePartSlot))
		return
	}
	content, err := jsonx.Marshal(map[string]any{"v": 1, "nodes": src})
	if err != nil {
		a.serverErrorT(w, r, msgBuilderTemplateBuildFail, err)
		return
	}
	if len(content) > treeTemplateMax {
		a.templateProblem(w, http.StatusUnprocessableEntity, "too_large", a.T(r, msgBuilderTemplateTooLarge))
		return
	}
	tpl, err := ts.Create(r.Context(), actorID(r), &sectiontemplate.CreateInput{
		Name: name, Description: strings.TrimSpace(req.Description), SectionType: treeTemplateType, Content: content,
	})
	if err != nil {
		var ve *sectiontemplate.ValidationError
		if errors.As(err, &ve) {
			a.templateProblem(w, http.StatusUnprocessableEntity, "invalid", sentence(ve.Message))
			return
		}
		a.logger().Error("admin: save template failed", "err", err)
		a.templateProblem(w, http.StatusInternalServerError, "server_error", a.T(r, msgBuilderTemplateSaveFail))
		return
	}
	a.writeJSON(w, http.StatusCreated, map[string]string{"id": tpl.ID.String(), "name": tpl.Name})
}

// handleTemplateNodes returns the nodes to insert for a template, with fresh
// ids on every call. A tree template skips the top-level nodes this build
// cannot read; an older section template is one component node.
func (a *Admin) handleTemplateNodes(w http.ResponseWriter, r *http.Request) {
	ts := a.deps.Content.Templates
	id, err := uuid.Parse(r.PathValue("id"))
	if ts == nil || err != nil {
		a.templateProblem(w, http.StatusNotFound, "not_found", a.T(r, msgBuilderTemplateMissing))
		return
	}
	t, err := ts.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, sectiontemplate.ErrTemplateNotFound) {
			a.templateProblem(w, http.StatusNotFound, "not_found", a.T(r, msgBuilderTemplateMissing))
			return
		}
		a.logger().Error("admin: load template failed", "err", err)
		a.templateProblem(w, http.StatusInternalServerError, "server_error", a.T(r, msgBuilderTemplateLoadFail))
		return
	}
	var nodes []*builder.Node
	kind := "section"
	if t.SectionType == treeTemplateType {
		kind = "tree"
		nodes = builder.ReadableNodes(t.Content)
		if len(nodes) == 0 {
			a.templateProblem(w, http.StatusUnprocessableEntity, "invalid_template", a.T(r, msgBuilderTemplateNothing))
			return
		}
	} else {
		byType, _ := a.themeTypes()
		if _, ok := byType[t.SectionType]; !ok {
			a.templateProblem(w, http.StatusUnprocessableEntity, "section_type", a.T(r, msgBuilderTemplateSectionType, i18n.A("type", t.SectionType)))
			return
		}
		var content map[string]any
		if jsonx.Unmarshal(t.Content, &content, jsonx.Stored) != nil {
			content = map[string]any{}
		}
		nodes = []*builder.Node{{ID: newNodeID(), T: "component", P: map[string]any{"type": t.SectionType, "content": content}}}
		if raw, err := jsonx.Marshal(&builder.Doc{V: 2, Nodes: nodes}); err != nil {
			a.serverErrorT(w, r, msgBuilderTemplateBuildFail, err)
			return
		} else if _, err := builder.Parse(raw); err != nil {
			a.templateProblem(w, http.StatusUnprocessableEntity, "invalid_template", sentence(err.Error()))
			return
		}
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"id": t.ID.String(), "name": t.Name, "kind": kind, "nodes": builder.FreshIDs(nodes, newNodeID)})
}

type templateItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Kind        string `json:"kind"`
}

// templateItems lists the templates the palette offers: tree templates and the
// older section templates whose type the theme has.
func (a *Admin) templateItems(r *http.Request) []templateItem {
	out := []templateItem{}
	ts := a.deps.Content.Templates
	if ts == nil {
		return out
	}
	res, err := ts.List(r.Context(), &sectiontemplate.ListFilter{}, templateListMax, 0)
	if err != nil || res == nil {
		return out
	}
	byType, _ := a.themeTypes()
	for _, t := range res.Items {
		kind := "tree"
		if t.SectionType != treeTemplateType {
			if _, ok := byType[t.SectionType]; !ok {
				continue
			}
			kind = "section"
		}
		out = append(out, templateItem{ID: t.ID.String(), Name: t.Name, Description: t.Description, Kind: kind})
	}
	return out
}
