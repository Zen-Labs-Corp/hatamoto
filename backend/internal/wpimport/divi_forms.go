package wpimport

import (
	"html"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
)

const (
	maxDiviOptionsJSON = 64 << 10 // bytes of one options attribute
	maxDiviOptions     = 100      // options kept per field
)

// diviForms returns one SourceForm per distinct et_pb_contact_form in the
// dump's item bodies, keyed by diviFormID so REST and WXR agree and a form
// used on several pages is created once. The body is Content, or Raw when
// Content holds no contact form (a REST body that arrived expanded).
func (r *Runner) diviForms() []SourceForm {
	if r.dump == nil {
		return nil
	}
	via := ViaREST
	if r.dump.RawBodies {
		via = ViaWXR
	}
	var out []SourceForm
	seen := map[string]bool{}
	for _, it := range r.dump.Items {
		body := it.Content
		if !strings.Contains(body, "[et_pb_contact_form") {
			body = it.Raw
		}
		if !strings.Contains(body, "[et_pb_contact_form") {
			body, _, _ = diviSource(&it, true) // Divi 5
		}
		if !strings.Contains(body, "[et_pb_contact_form") {
			continue
		}
		root, _, _ := parseDivi(body)
		var walk func(*diviNode)
		walk = func(n *diviNode) {
			for _, k := range n.Kids {
				if k.Name == "et_pb_contact_form" {
					if id := diviFormID(k); !seen[id] {
						seen[id] = true
						out = append(out, diviSourceForm(k, via, it.Title))
					}
					continue
				}
				walk(k)
			}
		}
		walk(root)
	}
	return out
}

// diviSourceForm maps one et_pb_contact_form. The notification address in its
// email attribute is not copied: the recipient is set under Forms, as for the
// other plugins.
func diviSourceForm(n *diviNode, via, pageTitle string) SourceForm {
	title := oneLine(stripTags(n.Attrs["title"]))
	if title == "" {
		title = "Form on " + oneLine(stripTags(pageTitle))
	}
	b := &diviFormBuilder{taken: map[string]bool{}}
	b.m.FieldNames = map[string]string{}
	b.m.Submit = oneLine(stripTags(n.Attrs["submit_button_text"]))
	for _, k := range n.Kids {
		if k.Name == "et_pb_contact_field" {
			b.field(k)
		}
	}
	applyConfirmation(&b.m, n.Attrs["success_message"], "")
	validateMapped(&b.m)
	return SourceForm{Plugin: PluginDivi, Via: via, ID: diviFormID(n), Title: title, Mapped: b.m}
}

type diviFormBuilder struct {
	m     MappedForm
	taken map[string]bool
}

func (b *diviFormBuilder) field(n *diviNode) {
	label := oneLine(stripTags(n.Attrs["field_title"]))
	id := strings.TrimSpace(n.Attrs["field_id"])
	label = firstNonEmpty(label, id)
	f := form.FormField{Label: label, Required: n.Attrs["required_mark"] != "off"}
	switch n.Attrs["field_type"] {
	case "", "input":
		f.Type = form.FieldTypeText
	case "email":
		f.Type = form.FieldTypeEmail
	case "text":
		f.Type = form.FieldTypeTextarea
	case "checkbox", "radio", "select":
		f.Type = n.Attrs["field_type"]
		f.Options = diviOptions(n.Attrs[f.Type+"_options"])
		if f.Type == form.FieldTypeCheckbox && len(f.Options) <= 1 {
			f.Options = nil
		}
	default:
		b.m.Dropped = append(b.m.Dropped, strings.TrimSpace(n.Attrs["field_type"]+" "+label))
		return
	}
	if len(b.m.Fields) >= cf7MaxFields {
		b.m.Dropped = append(b.m.Dropped, strings.TrimSpace(f.Type+" "+label)+" (too many fields)")
		return
	}
	if len([]rune(f.Label)) > 200 {
		f.Label = string([]rune(f.Label)[:200])
	}
	f.Name = uniqueFieldName(firstNonEmpty(id, label), b.taken)
	f.ID = "f" + strconv.Itoa(len(b.m.Fields)+1)
	f.Position = len(b.m.Fields)
	b.m.Fields = append(b.m.Fields, f)
	if id != "" {
		b.m.FieldNames[id] = f.Name
	}
}

// diviOptions reads the options of a choice field: a JSON list of objects
// with a value. Anything else, or an oversized attribute, gives none.
func diviOptions(v string) []form.FieldOption {
	v = html.UnescapeString(v)
	if len(v) > maxDiviOptionsJSON {
		return nil
	}
	var list []struct {
		Value string `json:"value"`
	}
	if err := jsonx.Unmarshal([]byte(v), &list, remoteOpts); err != nil {
		return nil
	}
	var out []form.FieldOption
	for _, o := range list {
		if val := oneLine(stripTags(o.Value)); val != "" && len(out) < maxDiviOptions {
			out = append(out, form.FieldOption{Label: val, Value: val})
		}
	}
	return out
}
