package admin

import (
	"context"
	"errors"
	"html/template"
	"mime"
	"net/http"
	"net/url"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/jsonx"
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
	content, errs = schemaform.Decode(def.Schema, form, cloneJSON(prev), schemaform.Options{Prefix: prefix})
	if content == nil {
		content = map[string]any{}
	}
	if structural {
		return content, nil, true
	}
	if raw, err := jsonx.Marshal(content); err == nil {
		if verrs := schemaform.Validate(def.Schema, raw); len(verrs) > 0 {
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

// renderComponentForm renders the fields of a component's content under prefix.
func (a *Admin) renderComponentForm(ctx context.Context, def ThemeSection, content map[string]any, prefix string, errs schemaform.Errors) (template.HTML, error) {
	return schemaform.Render(def.Schema, content, schemaform.Options{Prefix: prefix, Errors: errs, Choices: a.componentChoices(ctx, def, content), UI: componentUI(def)})
}

// componentReply is what the component endpoint answers.
type componentReply struct {
	HTML       string              `json:"html,omitempty"`
	Content    *map[string]any     `json:"content,omitzero"`
	Errors     map[string][]string `json:"errors,omitempty"`
	Structural bool                `json:"structural,omitzero"`
}

// handleBuilderComponent renders a component node's form (mode=form) or decodes
// the posted fields into content (mode=decode). Nothing is stored.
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
			jsonx.WriteJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "The form is too large."})
			return
		}
		jsonx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid request body."})
		return
	}
	byType, _ := a.themeTypes()
	def, known := byType[r.PostFormValue("type")]
	if !known {
		jsonx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "This section type is not in the theme.", "code": "unknown_type"})
		return
	}
	node := r.PostFormValue("node")
	if !builder.ValidID(node) {
		jsonx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "Invalid node id.", "code": "invalid_node"})
		return
	}
	prev := map[string]any{}
	if raw := r.PostFormValue("prev"); raw != "" {
		if jsonx.Unmarshal([]byte(raw), &prev, jsonx.Stored) != nil || prev == nil {
			jsonx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "The current content is not a JSON object.", "code": "invalid_content"})
			return
		}
	}
	prefix := componentPrefix(node)

	var reply componentReply
	switch r.PostFormValue("mode") {
	case "form":
		html, err := a.renderComponentForm(r.Context(), def, prev, prefix, nil)
		if err != nil {
			a.serverError(w, r, "The section form could not be built", err)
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
				a.serverError(w, r, "The section form could not be built", err)
				return
			}
			reply.HTML = string(html)
		}
	default:
		jsonx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "Unknown mode."})
		return
	}
	jsonx.WriteJSON(w, http.StatusOK, reply)
}
