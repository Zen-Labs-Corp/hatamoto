package admin

import (
	"encoding/json/jsontext"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// Admin text of the builder's error pages and render replies.
var (
	msgBuilderNoBuilder         = i18n.AM("admin.builder.no_builder", "No builder")
	msgBuilderNotBuilder        = i18n.AM("admin.builder.not_builder", "This entity is not edited in the builder.")
	msgBuilderNoLayout          = i18n.AM("admin.builder.no_layout", "This page has no builder layout.")
	msgBuilderLegacyHeading     = i18n.AM("admin.builder.legacy_heading", "Legacy layout")
	msgBuilderNoRender          = i18n.AM("admin.builder.no_render", "No render")
	msgBuilderRenderMissing     = i18n.AM("admin.builder.render_missing", "Node rendering is not available.")
	msgBuilderRenderBuildFail   = i18n.AM("admin.builder.render_build_fail", "The render request could not be built.")
	msgBuilderTooLargeRender    = i18n.AM("admin.builder.too_large_render", "This page is too large to render.")
	msgBuilderBadBody           = i18n.AM("admin.builder.bad_body", "Invalid request body.")
	msgBuilderPreviewUnreadable = i18n.AM("admin.builder.preview_unreadable", "The page could not be read. Reload the editor and try again.")
)

// builderRenderBody is what the builder client posts to render: the doc as the
// browser holds it, plus the optional canvas patch inputs.
type builderRenderBody struct {
	Doc    jsontext.Value `json:"doc"`
	Ops    jsontext.Value `json:"ops"`
	Render jsontext.Value `json:"render"`
	CSS    jsontext.Value `json:"css"`
	Seq    jsontext.Value `json:"seq"`
}

// readBuilderBody reads a JSON body of at most previewMaxBody and checks that its
// doc parses. It answers the error itself and reports false.
func readBuilderBody(w http.ResponseWriter, r *http.Request, l i18n.Localizer) (*builderRenderBody, bool) {
	var b builderRenderBody
	if status, _ := jsonx.DecodeRequest(w, r, &b, previewMaxBody); status == http.StatusRequestEntityTooLarge {
		jsonx.WriteError(w, status, l.T(msgBuilderTooLargeRender))
		return nil, false
	} else if status != 0 {
		jsonx.WriteError(w, status, l.T(msgBuilderBadBody))
		return nil, false
	}
	if _, err := builder.Parse(b.Doc); err != nil {
		jsonx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error(), "code": "invalid_page_doc"})
		return nil, false
	}
	return &b, true
}

// builderBase is the render request for e without its layout: the stored
// attributes minus page_doc and page_sections (chrome and meta input only).
// The entity is always the one in the URL.
func (a *Admin) builderBase(r *http.Request, e *entity.Entity, sc *entity.EntitySchema, canvas bool) map[string]any {
	attrs := map[string]jsontext.Value{}
	_ = jsonx.Unmarshal(e.Attributes, &attrs, jsonx.StoredLoose)
	delete(attrs, "page_doc")
	delete(attrs, "page_sections")
	req := map[string]any{"entity_id": e.ID.String(), "schema": sc.Slug, "attributes": attrs, "canvas": canvas,
		"name": e.Name, "updated_at": e.UpdatedAt}
	if e.PublishedAt != nil {
		req["published_at"] = e.PublishedAt
	}
	if a.deps.Content.PublicPath != nil && e.Status == entity.StatusPublished {
		e.Schema = sc
		if pth := a.deps.Content.PublicPath(r.Context(), e); pth != "" {
			req["path"] = pth
		}
	}
	return req
}

// builderGate loads the entity and checks that the builder owns it.
func (a *Admin) builderGate(w http.ResponseWriter, r *http.Request) (*entity.Entity, *entity.EntitySchema, bool) {
	e, sc, ok := a.loadPageEntity(w, r)
	if !ok {
		return nil, nil, false
	}
	if !pageEditorFor(sc, e) {
		a.errorT(w, r, http.StatusNotFound, msgBuilderNoBuilder, msgBuilderNotBuilder)
		return nil, nil, false
	}
	e.Schema = sc
	if _, state := builderDoc(e); state == docLegacy {
		a.Error(w, r, http.StatusConflict, a.T(r, msgBuilderLegacyHeading), legacyLayoutMessageT(a.requestLocalizer(r), e))
		return nil, nil, false
	} else if state != docOK {
		a.errorT(w, r, http.StatusNotFound, msgBuilderNoBuilder, msgBuilderNoLayout)
		return nil, nil, false
	}
	return e, sc, true
}

// handleBuilderRender forwards the posted doc and ops to the node render
// endpoint (JSON mode). Nothing is stored.
func (a *Admin) handleBuilderRender(w http.ResponseWriter, r *http.Request, e *entity.Entity, sc *entity.EntitySchema) {
	if a.deps.Content.RenderNodes == nil {
		a.errorT(w, r, http.StatusNotFound, msgBuilderNoRender, msgBuilderRenderMissing)
		return
	}
	if !pageEditorFor(sc, e) {
		a.errorT(w, r, http.StatusNotFound, msgBuilderNoBuilder, msgBuilderNotBuilder)
		return
	}
	if _, state := builderDoc(e); state == docLegacy {
		a.Error(w, r, http.StatusConflict, a.T(r, msgBuilderLegacyHeading), legacyLayoutMessageT(a.requestLocalizer(r), e))
		return
	} else if state != docOK {
		a.errorT(w, r, http.StatusNotFound, msgBuilderNoBuilder, msgBuilderNoLayout)
		return
	}
	b, ok := readBuilderBody(w, r, a.requestLocalizer(r))
	if !ok {
		return
	}
	req := a.builderBase(r, e, sc, true)
	req["doc"] = b.Doc
	for k, v := range map[string]jsontext.Value{"ops": b.Ops, "render": b.Render, "css": b.CSS, "seq": b.Seq} {
		if len(v) > 0 {
			req[k] = v
		}
	}
	body, err := jsonx.Marshal(req)
	if err != nil {
		a.serverErrorT(w, r, msgBuilderRenderBuildFail, err)
		return
	}
	serveJSON(a.deps.Content.RenderNodes, w, r, body)
}

// handleBuilderPreview renders the posted working doc as a full page for a new
// tab (the builder's Preview on a published page with unsaved edits). It is a
// form POST (_csrf, doc, name): nothing is stored and no frame ticket is made;
// the render is sandboxed and no-store, with the "unsaved changes" banner.
func (a *Admin) handleBuilderPreview(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.builderGate(w, r)
	if !ok {
		return
	}
	if a.deps.Content.Preview == nil {
		a.errorT(w, r, http.StatusNotFound, msgSEOBuilderNoPreview, msgSEOBuilderPreviewMissing)
		return
	}
	raw := r.PostFormValue("doc")
	if len(raw) > previewMaxBody {
		a.httpErrorT(w, r, http.StatusRequestEntityTooLarge, msgBlogPreviewTooLarge)
		return
	}
	doc := jsontext.Value(raw)
	if _, err := builder.Parse(doc); err != nil {
		a.errorT(w, r, http.StatusUnprocessableEntity, msgSEOBuilderNoPreview, msgBuilderPreviewUnreadable)
		return
	}
	req := a.builderBase(r, e, sc, false)
	req["attributes"].(map[string]jsontext.Value)["page_doc"] = doc
	if n := strings.TrimSpace(r.PostFormValue("name")); n != "" {
		req["name"] = n
	}
	req["banner"] = "unsaved"
	body, err := jsonx.Marshal(req)
	if err != nil {
		a.serverErrorT(w, r, msgBlogPreviewFail, err)
		return
	}
	a.servePreview(w, r, body)
}

// handleBuilderStage stages the posted doc as a canvas page and answers the
// frame URL.
func (a *Admin) handleBuilderStage(w http.ResponseWriter, r *http.Request) {
	e, sc, ok := a.builderGate(w, r)
	if !ok {
		return
	}
	if a.deps.Content.Preview == nil {
		a.errorT(w, r, http.StatusNotFound, msgSEOBuilderNoPreview, msgSEOBuilderPreviewMissing)
		return
	}
	b, ok := readBuilderBody(w, r, a.requestLocalizer(r))
	if !ok {
		return
	}
	req := a.builderBase(r, e, sc, true)
	req["attributes"].(map[string]jsontext.Value)["page_doc"] = b.Doc
	body, err := jsonx.Marshal(req)
	if err != nil {
		a.serverErrorT(w, r, msgBlogPreviewFail, err)
		return
	}
	if len(body) > previewMaxBody {
		jsonx.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": a.T(r, msgBlogPreviewTooLarge)})
		return
	}
	tok, ok := a.mintPreview(r, e.ID, body)
	if !ok {
		a.refuse(w, r)
		return
	}
	jsonx.WriteJSON(w, http.StatusOK, map[string]string{"url": a.adminPath + "/entities/" + e.ID.String() + "/edit/preview/" + url.PathEscape(tok)})
}
