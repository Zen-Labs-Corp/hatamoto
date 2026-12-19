package wpimport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/builder"
)

// Elementor keeps saved parts (a call to action, a contact strip) in its
// library. A page that shows one holds only its number: in a shortcode, a
// Template widget or a global widget. The export file has the library too, so
// the part is put into the page's data before anything reads it; its forms,
// pictures and links then come across like the page's own.

// elTemplateDepth is how many templates may sit inside each other.
const elTemplateDepth = 4

// elTemplateOwner names, on a form widget, the template the form belongs to:
// a form shown on forty pages is one form.
const elTemplateOwner = "_template_post"

var elTemplateCodeRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^\s*\[elementor-template\s(?:[^\]]*\s)?id\s*=\s*["']?(\d+)["']?[^\]]*\]\s*$`)
})

// elTemplates is the library: post id to _elementor_data.
type elTemplates map[string]string

type elTemplateFill struct {
	lib     elTemplates
	room    int             // bytes of template data that may still be added to the page
	missing map[string]bool // templates the file does not hold
}

// fillElementorTemplates puts the library's parts into the pages that show
// them and returns a warning for the parts the file does not hold.
func fillElementorTemplates(items []Item, lib elTemplates) string {
	missing := map[string]bool{}
	for _, it := range items {
		if data, ok := it.Meta[elementorDataKey]; ok && builtWithElementor(it.Meta) {
			it.Meta[elementorDataKey] = lib.fill(data, missing)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("%d saved Elementor template(s) used on pages are not in the export, or not published, and were left out; an export of all content has them", len(missing))
}

// fill returns data with the templates it shows put in. Data that cannot be
// read, or that would get too big, comes back as it was.
func (lib elTemplates) fill(data string, missing map[string]bool) string {
	if !strings.Contains(data, "elementor-template") && !strings.Contains(data, `"template"`) && !strings.Contains(data, `"global"`) {
		return data
	}
	if jsonDepth([]byte(data)) > maxElementorDepth {
		return data
	}
	els, ok := elTemplateJSON(data)
	if !ok {
		return data
	}
	f := &elTemplateFill{lib: lib, room: maxElementorDataBytes - len(data), missing: missing}
	if !f.walk(els, "", nil) {
		return data
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(els) != nil {
		return data
	}
	out := strings.TrimSpace(b.String())
	if _, err := parseElementorData(out); err != nil {
		return data
	}
	return out
}

func elTemplateJSON(data string) ([]any, bool) {
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()
	var els []any
	return els, dec.Decode(&els) == nil
}

// walk replaces the references in els and reports whether it changed any.
// owner is the template els come from, open the templates around them.
func (f *elTemplateFill) walk(els []any, owner string, open []string) bool {
	changed := false
	for i, v := range els {
		e, ok := v.(map[string]any)
		if !ok {
			continue
		}
		set, _ := e["settings"].(map[string]any)
		if owner != "" && e["widgetType"] == elementorFormWidget && set != nil {
			set[elTemplateOwner] = owner
		}
		if id := elTemplateID(e, set); id != "" {
			if part := f.template(id, open); len(part) > 0 {
				els[i], changed = elTemplateBox(e, set, part), true
				continue
			}
		}
		if kids, ok := e["elements"].([]any); ok && f.walk(kids, owner, open) {
			changed = true
		}
	}
	return changed
}

// elTemplateID is the number of the template e shows, "" when it shows none.
func elTemplateID(e, set map[string]any) string {
	id := ""
	switch e["widgetType"] {
	case "shortcode":
		code, _ := set["shortcode"].(string)
		if m := elTemplateCodeRe().FindStringSubmatch(code); m != nil {
			id = m[1]
		}
	case "template":
		id = fmt.Sprint(set["template_id"])
	case "global":
		id = fmt.Sprint(e["templateID"])
	}
	if !numericIDRe().MatchString(id) {
		return ""
	}
	return id
}

// template is a fresh copy of the template's elements, its own templates put in.
func (f *elTemplateFill) template(id string, open []string) []any {
	data := f.lib[id]
	if data == "" {
		f.missing[id] = true
		return nil
	}
	if slices.Contains(open, id) || len(open) >= elTemplateDepth || len(data) > f.room || jsonDepth([]byte(data)) > maxElementorDepth {
		return nil
	}
	f.room -= len(data)
	els, ok := elTemplateJSON(data)
	if !ok {
		return nil
	}
	f.walk(els, id, append(slices.Clone(open), id))
	return els
}

// elTemplateBox is what takes the widget's place: the part itself, or a box
// around it when the part has several elements or the widget is hidden on a device.
func elTemplateBox(e, set map[string]any, part []any) any {
	box := map[string]any{"content_width": "full", "flex_direction": "column"}
	hidden := false
	for k, v := range set {
		if strings.HasPrefix(k, "hide_") && v != "" {
			box[k], hidden = v, true
		}
	}
	if len(part) == 1 && !hidden {
		return part[0]
	}
	return map[string]any{"id": e["id"], "elType": "container", "settings": box, "elements": part}
}

// shortcode is a Shortcode widget: an imported form is shown, any other
// shortcode is left out as in a page body, and text around it is kept.
func (m *elMapper) shortcode(id, code string) []*builder.Node {
	closing := map[string]bool{}
	for _, p := range shortcodeRe().FindAllStringSubmatch(code, -1) {
		if p[1] == "/" {
			closing[p[2]] = true
		}
	}
	var out []*builder.Node
	rest := shortcodeRe().ReplaceAllStringFunc(code, func(s string) string {
		p := shortcodeRe().FindStringSubmatch(s)
		name, attrs := p[2], strings.TrimSpace(p[3])
		if p[1] != "/" && attrs == "" && !closing[name] && !knownShortcodes[name] {
			return s // "[sic]", "[1]": not a shortcode
		}
		if ref, ok := shortcodeFormRef(name, attrs); ok && p[1] != "/" && m.env.formSlug != nil {
			slug, found := m.env.formSlug(ref.Key())
			if !found && ref.Plugin == PluginCF7 {
				slug, found = m.env.formSlug(ref.ID) // the hash newer shortcodes hold
			}
			if found && slug != "" && len(slug) <= elMaxSlug {
				m.mapped++
				out = append(out, m.mk(m.sub(id, "f"), "form", map[string]any{"slug": slug}, nil))
				return ""
			}
		}
		m.drop("shortcode")
		return ""
	})
	var parts []string
	harvestText(map[string]any{"text": rest}, &parts)
	return append(out, m.rich(strings.Join(parts, "\n"), id)...)
}
