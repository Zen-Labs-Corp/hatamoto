package admin

import (
	"context"
	"errors"
	"html/template"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/render"
)

// componentPrefix is the form-field prefix of the content of component node id.
// The outline form and the inspector's endpoint post under the same prefix.
func componentPrefix(id string) string { return "n." + id + ".c." }

// decodeComponent is the one decoder of component content: the no-JS outline
// and the inspector endpoint both read a node's fields through it. prev is the
// current content, so keys the theme schema does not list survive. Content is
// validated unless the post was a structural button (add/move/remove a row),
// which only reshapes the form. Sanitising stays with the save and render paths.
func (a *Admin) decodeComponent(ctx context.Context, def ThemeSection, form url.Values, prefix string, prev map[string]any) (content map[string]any, errs schemaform.Errors, structural bool) {
	structural = schemaform.Structural(form)
	content, errs = schemaform.Decode(def.Schema, form, cloneJSON(prev), schemaform.Options{Prefix: prefix, Localizer: a.ctxLocalizer(ctx)})
	if content == nil {
		content = map[string]any{}
	}
	if structural {
		return content, nil, true
	}
	if raw, err := jsonx.Marshal(content); err == nil {
		if verrs := schemaform.Validate(a.ctxLocalizer(ctx), def.Schema, raw); len(verrs) > 0 {
			if errs == nil {
				errs = schemaform.Errors{}
			}
			for path, msgs := range verrs {
				if _, dup := errs[path]; !dup {
					errs[path] = msgs
				}
			}
		}
	}
	if def.Type == entryListType {
		if msg := a.entryListOrderErr(ctx, content); msg != "" {
			if errs == nil {
				errs = schemaform.Errors{}
			}
			if _, dup := errs["order"]; !dup {
				errs["order"] = []string{msg}
			}
		}
	}
	if len(errs) == 0 {
		errs = nil
	}
	return content, errs, false
}

// Admin text of the builder's section form replies.
var (
	msgBuilderFormTooLarge       = i18n.AM("admin.builder.form_too_large", "The form is too large.")
	msgBuilderUnknownSectionType = i18n.AM("admin.builder.unknown_section_type", "This section type is not in the theme.")
	msgBuilderInvalidNodeID      = i18n.AM("admin.builder.invalid_node_id", "Invalid node id.")
	msgBuilderContentNotObject   = i18n.AM("admin.builder.content_not_object", "The current content is not a JSON object.")
	msgBuilderSectionFormFail    = i18n.AM("admin.builder.section_form_fail", "The section form could not be built.")
	msgBuilderBadTextIndex       = i18n.AM("admin.builder.bad_text_index", "Invalid text index.")
	msgBuilderStaleText          = i18n.AM("admin.builder.stale_text", "This text changed or cannot be edited here.")
	msgBuilderUnknownMode        = i18n.AM("admin.builder.unknown_mode", "Unknown mode.")
)

// renderComponentForm renders the fields of a component's content under prefix.
func (a *Admin) renderComponentForm(ctx context.Context, def ThemeSection, content map[string]any, prefix string, errs schemaform.Errors) (template.HTML, error) {
	l := a.ctxLocalizer(ctx)
	return schemaform.Render(def.Schema, content, schemaform.Options{Prefix: prefix, Errors: errs, Choices: a.componentChoices(ctx, def, content), UI: componentUI(l, def), Localizer: l})
}

// componentReply is what the component endpoint answers.
type componentReply struct {
	HTML       string              `json:"html,omitempty"`
	Content    *map[string]any     `json:"content,omitzero"`
	Errors     map[string][]string `json:"errors,omitempty"`
	Structural bool                `json:"structural,omitzero"`
}

// handleBuilderComponent renders a component node's form (mode=form), decodes
// the posted fields into content (mode=decode), or replaces one text node of an
// html field typed on the canvas (mode=text: path, index, expect, value). Nothing is stored.
func (a *Admin) handleBuilderComponent(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.builderGate(w, r); !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, previewMaxBody)
	var err error
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt == "multipart/form-data" {
		err = r.ParseMultipartForm(1 << 20)
	} else {
		err = r.ParseForm()
	}
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			jsonx.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": a.T(r, msgBuilderFormTooLarge)})
			return
		}
		jsonx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": a.T(r, msgBuilderBadBody)})
		return
	}
	byType, _ := a.themeTypes()
	def, known := byType[r.PostFormValue("type")]
	if !known {
		jsonx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": a.T(r, msgBuilderUnknownSectionType), "code": "unknown_type"})
		return
	}
	node := r.PostFormValue("node")
	if !builder.ValidID(node) {
		jsonx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": a.T(r, msgBuilderInvalidNodeID), "code": "invalid_node"})
		return
	}
	prev := map[string]any{}
	if raw := r.PostFormValue("prev"); raw != "" {
		if jsonx.Unmarshal([]byte(raw), &prev, jsonx.Stored) != nil || prev == nil {
			jsonx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": a.T(r, msgBuilderContentNotObject), "code": "invalid_content"})
			return
		}
	}
	prefix := componentPrefix(node)

	var reply componentReply
	switch r.PostFormValue("mode") {
	case "form":
		html, err := a.renderComponentForm(r.Context(), def, prev, prefix, nil)
		if err != nil {
			a.serverErrorT(w, r, msgBuilderSectionFormFail, err)
			return
		}
		reply.HTML = string(html)
	case "decode":
		content, errs, structural := a.decodeComponent(r.Context(), def, r.PostForm, prefix, prev)
		reply.Content, reply.Errors, reply.Structural = &content, errs, structural
		// a new content type changes the attributes the filter offers: the
		// inspector adopts the re-rendered form like after a structural post
		if len(errs) == 0 && entryListTypeChanged(def, prev, content) {
			reply.Structural = true
		}
		if len(errs) > 0 || reply.Structural {
			html, err := a.renderComponentForm(r.Context(), def, content, prefix, errs)
			if err != nil {
				a.serverErrorT(w, r, msgBuilderSectionFormFail, err)
				return
			}
			reply.HTML = string(html)
		}
	case "text":
		// One text node of an html field typed on the canvas (hm:edit-text): the field's markup with that node replaced.
		index, err := strconv.Atoi(r.PostFormValue("index"))
		if err != nil {
			jsonx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": a.T(r, msgBuilderBadTextIndex)})
			return
		}
		content, ok := replaceComponentText(prev, r.PostFormValue("path"), index, r.PostFormValue("expect"), r.PostFormValue("value"))
		if !ok {
			jsonx.WriteJSON(w, http.StatusConflict, map[string]string{"error": a.T(r, msgBuilderStaleText), "code": "stale_text"})
			return
		}
		reply.Content = &content
	default:
		jsonx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": a.T(r, msgBuilderUnknownMode)})
		return
	}
	jsonx.WriteJSON(w, http.StatusOK, reply)
}

// maxTypedText bounds one canvas-typed text node (the inline text limit).
const maxTypedText = 20000

// replaceComponentText returns a copy of content whose string at path (the
// data-hm-field grammar: keys and list indexes joined by dots) has its text node
// index replaced by value, when that node still reads expect. False when the
// path does not hold a string or the node does not match.
func replaceComponentText(content map[string]any, path string, index int, expect, value string) (map[string]any, bool) {
	if path == "" || len(path) > 512 || len(value) > maxTypedText {
		return nil, false
	}
	out := cloneJSON(content)
	if out == nil {
		return nil, false
	}
	segs := strings.Split(path, ".")
	var at any = out
	for _, s := range segs[:len(segs)-1] {
		at = childAt(at, s)
		if at == nil {
			return nil, false
		}
	}
	last := segs[len(segs)-1]
	body, ok := childAt(at, last).(string)
	if !ok {
		return nil, false
	}
	next, err := render.ReplaceTextNode(body, index, expect, value)
	if err != nil {
		return nil, false
	}
	switch c := at.(type) {
	case map[string]any:
		c[last] = next
	case []any:
		i, _ := strconv.Atoi(last)
		c[i] = next
	}
	return out, true
}

// childAt is the value under key s of a JSON object, or at index s of a JSON array; nil when there is none.
func childAt(v any, s string) any {
	switch c := v.(type) {
	case map[string]any:
		return c[s]
	case []any:
		i, err := strconv.Atoi(s)
		if err != nil || i < 0 || i >= len(c) || strconv.Itoa(i) != s {
			return nil
		}
		return c[i]
	}
	return nil
}
