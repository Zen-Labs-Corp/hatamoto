package wpimport

import (
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/taxonomy"
)

// PluginElementor is the Elementor Pro form widget.
const PluginElementor = "elementor"

const (
	// elementorFormWidget is the widgetType of an Elementor Pro form.
	elementorFormWidget = "form"
	// maxElementorFormFields bounds the source fields read from one widget.
	maxElementorFormFields = 200
	// maxElementorFieldOptions bounds the options kept for one choice field.
	maxElementorFieldOptions = 100
	// maxElementorForms bounds the form widgets read from one export.
	maxElementorForms = 200
)

// settingString reads a settings value as trimmed text; numbers and bools
// read as "".
func settingString(s map[string]any, key string) string {
	v, _ := s[key].(string)
	return strings.TrimSpace(v)
}

// elementorTrue reads Elementor's "true"/"yes"/"on" flags.
func elementorTrue(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "yes", "on", "1":
			return true
		}
	}
	return false
}

// elementorOptions reads "label|value" lines.
func elementorOptions(raw string) []form.FieldOption {
	var out []form.FieldOption
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(out) >= maxElementorFieldOptions {
			break
		}
		label, value, found := strings.Cut(line, "|")
		label, value = strings.TrimSpace(label), strings.TrimSpace(value)
		if !found || value == "" {
			value = label
		}
		out = append(out, form.FieldOption{Label: label, Value: value})
	}
	return out
}

// MapElementorForm maps the settings of an Elementor Pro form widget. Mail
// settings are not imported: notifications go to the site admin.
func MapElementorForm(settings map[string]any) MappedForm {
	m := MappedForm{FieldNames: map[string]string{}}
	taken := map[string]bool{}
	list, _ := settings["form_fields"].([]any)
	for i, raw := range list {
		if i >= maxElementorFormFields {
			m.Dropped = append(m.Dropped, "further fields (too many fields)")
			break
		}
		ef, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		elementorField(&m, taken, ef)
	}
	m.Submit = settingString(settings, "button_text")
	applyConfirmation(&m, settingString(settings, "success_message"), "")
	m.Notes = append(m.Notes, "notifications go to the site admin")
	validateMapped(&m)
	return m
}

func elementorField(m *MappedForm, taken map[string]bool, ef map[string]any) {
	typ := strings.ToLower(settingString(ef, "field_type"))
	if typ == "" {
		typ = "text"
	}
	label := settingString(ef, "field_label")
	srcID := firstNonEmpty(settingString(ef, "custom_id"), settingString(ef, "_id"))
	f := form.FormField{
		Label:       firstNonEmpty(label, typ+" "+srcID),
		Placeholder: settingString(ef, "placeholder"),
		Required:    elementorTrue(ef["required"]),
	}
	switch typ {
	case "text", "email", "textarea", "url", "number":
		f.Type = typ
	case "tel":
		f.Type = form.FieldTypePhone
	case "date":
		f.Type = form.FieldTypeDate
	case "select", "radio", "checkbox":
		f.Type = typ
		f.Options = elementorOptions(settingString(ef, "field_options"))
		loneChoice(&f, label != "")
		if f.Type != form.FieldTypeCheckbox && len(f.Options) == 0 {
			m.Dropped = append(m.Dropped, strings.TrimSpace(typ+" "+label))
			return
		}
	case "acceptance":
		f.Type = form.FieldTypeConsent
		f.Text = firstNonEmpty(settingString(ef, "acceptance_text"), f.Label)
		consentWording(&f)
		f.Placeholder = ""
	case "hidden":
		f.Type = form.FieldTypeHidden
		f.Hidden = &form.HiddenSpec{Source: "static", Value: settingString(ef, "field_value")}
		f.Required, f.Placeholder = false, ""
	default: // upload, recaptcha, html, step, honeypot ...
		m.Dropped = append(m.Dropped, strings.TrimSpace(typ+" "+label))
		return
	}
	if len(m.Fields) >= cf7MaxFields {
		m.Dropped = append(m.Dropped, strings.TrimSpace(typ+" "+label)+" (too many fields)")
		return
	}
	if r := []rune(f.Label); len(r) > 200 {
		f.Label = string(r[:200])
	}
	f.Name = uniqueFieldName(firstNonEmpty(srcID, f.Label), taken)
	f.ID = "f" + strconv.Itoa(len(m.Fields)+1)
	f.Position = len(m.Fields)
	m.Fields = append(m.Fields, f)
	if srcID != "" {
		if _, dup := m.FieldNames[srcID]; !dup {
			m.FieldNames[srcID] = f.Name
		}
	}
}

// elementorForms walks every item's _elementor_data and returns one
// SourceForm per form widget. Unreadable data is skipped.
func elementorForms(items []Item) []SourceForm {
	var out []SourceForm
	seen := map[string]bool{}
	for _, it := range items {
		if !builtWithElementor(it.Meta) {
			continue
		}
		els, err := parseElementorData(it.Meta[elementorDataKey])
		if err != nil {
			continue
		}
		var walk func([]elElement)
		walk = func(list []elElement) {
			for _, e := range list {
				if len(out) >= maxElementorForms {
					return
				}
				if e.ElType == "widget" && e.WidgetType == elementorFormWidget && e.ID != "" {
					// a form of a saved template is one form, on every page that shows it
					fid := firstNonEmpty(settingString(e.Settings, elTemplateOwner), it.ID) + "-" + e.ID
					if !seen[fid] {
						title := firstNonEmpty(settingString(e.Settings, "form_name"), strings.TrimSpace(it.Title+" form"))
						out = append(out, SourceForm{
							Plugin: PluginElementor, Via: ViaWXR, ID: fid,
							Title: title, Slug: taxonomy.Slugify(title), Mapped: MapElementorForm(e.Settings),
						})
					}
					seen[fid] = true
				}
				walk(e.Elements)
			}
		}
		walk(els)
	}
	return out
}
