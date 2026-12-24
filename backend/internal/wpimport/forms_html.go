package wpimport

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"

	"hatamoto.dev/core/internal/form"
)

const (
	// maxFormHTMLBytes is how much of a page FormsFromHTML reads.
	maxFormHTMLBytes = 2 << 20
	// maxHTMLForms is the most forms read from one page.
	maxHTMLForms = 50
)

// htmlPageNote is the note on every form rebuilt from a page.
const htmlPageNote = "fields rebuilt, notifications go to the site admin"

// htmlWrapperClass is the class a plugin puts on the element around a form.
var htmlWrapperClass = []string{"wpcf7", "gform_wrapper", "wpforms-container", "nf-form-cont"}

// htmlHoneypotClass marks the containers of spam traps.
var htmlHoneypotClass = []string{"wpcf7-honeypot", "gform_validation_container", "wpforms-field-hp", "nf-field-hp", "akismet-fields-container"}

// htmlTrapControlClass marks a spam trap that an anti-spam plugin adds to every
// form as a bare control, hidden by its stylesheet: CleanTalk's
// <input class="apbct_special_field" name="apbct__email_id__gravity_form"
// aria-label="apbct__label_id__gravity_form">.
var htmlTrapControlClass = []string{"apbct_special_field"}

// wpformsTrapRe finds the spam trap of WPForms 1.9 and later: a plain text
// field, put before a random field, whose label is made of words from the
// other labels. Only the style rule its script adds tells it apart, by the id
// of its container.
var wpformsTrapRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`#(wpforms-\d{1,9}-field_\d{1,9}-container)\s*\{\s*position:\s*absolute`)
})

// htmlTrapIDs lists the ids of the WPForms trap containers that the scripts
// inside wrap hide.
func htmlTrapIDs(wrap *xhtml.Node) map[string]bool {
	ids := map[string]bool{}
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != xhtml.ElementNode {
				continue
			}
			if c.Data == "script" {
				for t := c.FirstChild; t != nil; t = t.NextSibling {
					for _, m := range wpformsTrapRe().FindAllStringSubmatch(t.Data, -1) {
						ids[m[1]] = true
					}
				}
				continue
			}
			walk(c)
		}
	}
	walk(wrap)
	return ids
}

// htmlRequiredClass marks a field container as required.
var htmlRequiredClass = []string{"gfield_contains_required", "wpforms-field-required", "wpcf7-validates-as-required", "ninja-forms-field-required"}

// FormsFromHTML rebuilds the forms rendered in a page: Contact Form 7, Gravity
// Forms, WPForms and Ninja Forms wrappers. Each form has Via "page" and no
// notification settings. A wrapper without fields gives a form with none, so
// the caller can say the export file is needed. The input is untrusted and is
// read up to 2 MiB; nothing in it is fetched.
func FormsFromHTML(doc string) []SourceForm {
	if len(doc) > maxFormHTMLBytes {
		doc = doc[:maxFormHTMLBytes]
	}
	root, err := xhtml.Parse(strings.NewReader(doc))
	if err != nil {
		return nil
	}
	var out []SourceForm
	seen := map[string]bool{}
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if len(out) >= maxHTMLForms {
			return
		}
		if n.Type == xhtml.ElementNode && n.Data == "div" && htmlHasAnyClass(n, htmlWrapperClass) {
			if plugin, id := htmlWrapperOf(n); plugin != "" {
				if !seen[formKey(plugin, id)] {
					seen[formKey(plugin, id)] = true
					out = append(out, htmlSourceForm(n, plugin, id))
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

// htmlWrapperOf reads the plugin and form id of a wrapper from its id or, when
// that has none, from the id of the form inside it.
func htmlWrapperOf(n *xhtml.Node) (plugin, id string) {
	if r, ok := wrapperFormRef(attr(n, "id")); ok {
		return r.Plugin, r.ID
	}
	var found func(c *xhtml.Node)
	found = func(c *xhtml.Node) {
		if plugin != "" {
			return
		}
		if c.Type == xhtml.ElementNode && c.Data == "form" {
			if r, ok := wrapperFormRef(attr(c, "id")); ok {
				plugin, id = r.Plugin, r.ID
			}
		}
		for k := c.FirstChild; k != nil; k = k.NextSibling {
			found(k)
		}
	}
	found(n)
	return plugin, id
}

func htmlClasses(n *xhtml.Node) []string { return strings.Fields(attr(n, "class")) }

func htmlHasClass(n *xhtml.Node, class string) bool {
	for _, c := range htmlClasses(n) {
		if c == class {
			return true
		}
	}
	return false
}

func htmlHasAnyClass(n *xhtml.Node, classes []string) bool {
	for _, c := range classes {
		if htmlHasClass(n, c) {
			return true
		}
	}
	return false
}

// htmlIsControl reports whether the element is an input, select or textarea.
func htmlIsControl(n *xhtml.Node) bool {
	return n.Type == xhtml.ElementNode && (n.Data == "input" || n.Data == "select" || n.Data == "textarea")
}

// htmlHasControl reports whether a control sits below n.
func htmlHasControl(n *xhtml.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if htmlIsControl(c) || htmlHasControl(c) {
			return true
		}
	}
	return false
}

// formNodeText is the visible text of n: scripts, styles, "required" markers and
// elements that hold a control are left out.
func formNodeText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(n *xhtml.Node, top bool)
	walk = func(n *xhtml.Node, top bool) {
		switch {
		case n.Type == xhtml.TextNode:
			b.WriteString(n.Data)
			return
		case n.Type != xhtml.ElementNode:
		case n.Data == "script" || n.Data == "style" || n.Data == "select" || n.Data == "textarea":
			return
		case !top && (strings.Contains(attr(n, "class"), "required") || htmlHasControl(n)):
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, false)
		}
	}
	walk(n, true)
	t := strings.Join(strings.Fields(b.String()), " ")
	return strings.TrimSpace(strings.TrimSuffix(t, "*"))
}

// htmlForm collects the controls of one wrapper.
type htmlForm struct {
	labelFor map[string]*xhtml.Node // control id -> label element
	groups   []*htmlGroup
	byName   map[string]*htmlGroup
	submit   string
	dropped  []string
	traps    map[string]bool // ids of spam trap containers, from htmlTrapIDs
}

// htmlGroup is one field: a control, or the radios/checkboxes sharing a name.
type htmlGroup struct {
	name     string
	controls []*xhtml.Node
}

func htmlSourceForm(wrap *xhtml.Node, plugin, id string) SourceForm {
	h := &htmlForm{labelFor: map[string]*xhtml.Node{}, byName: map[string]*htmlGroup{}, traps: htmlTrapIDs(wrap)}
	h.scan(wrap, wrap)
	m := MappedForm{FieldNames: map[string]string{}, Submit: h.submit, Dropped: h.dropped, Notes: []string{htmlPageNote}}
	taken := map[string]bool{}
	for _, g := range h.groups {
		f, ok := h.field(g, wrap, plugin, taken)
		if !ok {
			m.Dropped = append(m.Dropped, strings.TrimSpace(htmlControlType(g.controls[0])+" "+g.name))
			continue
		}
		if len(m.Fields) >= cf7MaxFields {
			m.Dropped = append(m.Dropped, strings.TrimSpace(f.Type+" "+g.name+" (too many fields)"))
			continue
		}
		f.ID = "f" + strconv.Itoa(len(m.Fields)+1)
		f.Position = len(m.Fields)
		m.Fields = append(m.Fields, f)
		m.FieldNames[g.name] = f.Name
	}
	validateMapped(&m)
	return SourceForm{Plugin: plugin, Via: ViaPage, ID: id, Title: htmlFormTitle(wrap), Mapped: m}
}

// htmlFormTitle is the text of the first heading inside a wrapper (Gravity
// Forms writes gform_title, WPForms wpforms-title), "" when it has none.
func htmlFormTitle(wrap *xhtml.Node) string {
	title := ""
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		for c := n.FirstChild; c != nil && title == ""; c = c.NextSibling {
			if c.Type != xhtml.ElementNode {
				continue
			}
			switch c.Data {
			case "script", "style", "template":
				continue
			case "h1", "h2", "h3", "h4", "h5", "h6":
				if t := oneLine(formNodeText(c)); t != "" && utf8.RuneCountInString(t) <= 120 {
					title = t
					return
				}
			}
			walk(c)
		}
	}
	walk(wrap)
	return title
}

// scan walks the wrapper in document order and fills the groups.
func (h *htmlForm) scan(n, wrap *xhtml.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		switch c.Data {
		case "script", "style", "noscript", "template":
			continue
		case "label":
			if f := attr(c, "for"); f != "" && h.labelFor[f] == nil {
				h.labelFor[f] = c
			}
		case "button":
			if t := strings.ToLower(attr(c, "type")); (t == "" || t == "submit") && h.submit == "" {
				h.submit = formNodeText(c)
			}
		case "input", "select", "textarea":
			h.control(c, wrap)
			continue
		}
		if htmlHasAnyClass(c, htmlHoneypotClass) || h.traps[attr(c, "id")] {
			continue
		}
		h.scan(c, wrap)
	}
}

// htmlSkipName lists control names that belong to the plugin, a captcha or an
// anti-spam plugin (CleanTalk apbct_ and ct_ fields, Akismet ak_hp_ and ak_js).
func htmlSkipName(name string) bool {
	for _, p := range []string{"_wpcf7", "gform_", "wpforms[id]", "wpforms[hp]", "wpforms[nonce]", "wpforms[author]", "wpforms[post_id]",
		"wpforms[token]", "wpforms[submit]", "g-recaptcha", "h-captcha", "cf-turnstile", "_wp_", "nf-field-hp", "_nf_",
		"apbct_", "ct_checkjs", "ct_no_cookie_hidden_field", "ct_bot_detector", "ak_hp_", "ak_js"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// control adds one input, select or textarea to its group.
func (h *htmlForm) control(c, wrap *xhtml.Node) {
	typ := htmlControlType(c)
	name := strings.TrimSuffix(attr(c, "name"), "[]")
	switch typ {
	case "submit", "image":
		if h.submit == "" {
			h.submit = firstNonEmpty(strings.TrimSpace(attr(c, "value")), strings.TrimSpace(attr(c, "alt")))
		}
		return
	case "hidden", "button", "reset":
		return
	}
	if name == "" || htmlSkipName(name) || htmlHasAnyClass(c, htmlTrapControlClass) || htmlInsideClass(c, wrap, htmlHoneypotClass) {
		return
	}
	if typ == "checkbox" {
		name = htmlChoiceName(name)
	}
	if typ == "radio" || typ == "checkbox" {
		if g := h.byName[name]; g != nil {
			g.controls = append(g.controls, c)
			return
		}
	}
	g := &htmlGroup{name: name, controls: []*xhtml.Node{c}}
	if typ == "radio" || typ == "checkbox" {
		h.byName[name] = g
	}
	h.groups = append(h.groups, g)
}

// htmlChoiceName drops the choice number Gravity Forms adds to checkbox
// names: "input_3.2" belongs to the field "input_3".
func htmlChoiceName(name string) string {
	base, num, ok := strings.Cut(name, ".")
	if _, err := strconv.Atoi(num); !ok || err != nil || strings.Contains(num, ".") {
		return name
	}
	return base
}

// htmlControlType is the lower-case input type, or the tag for select and textarea.
func htmlControlType(c *xhtml.Node) string {
	if c.Data != "input" {
		return c.Data
	}
	if t := strings.ToLower(strings.TrimSpace(attr(c, "type"))); t != "" {
		return t
	}
	return "text"
}

// htmlInsideClass reports whether an ancestor of n below stop has one of the classes.
func htmlInsideClass(n, stop *xhtml.Node, classes []string) bool {
	for p := n.Parent; p != nil && p != stop; p = p.Parent {
		if p.Type == xhtml.ElementNode && htmlHasAnyClass(p, classes) {
			return true
		}
	}
	return false
}

// field converts one group; false when the control has no Hatamoto type.
func (h *htmlForm) field(g *htmlGroup, wrap *xhtml.Node, plugin string, taken map[string]bool) (form.FormField, bool) {
	c := g.controls[0]
	typ := htmlControlType(c)
	var f form.FormField
	switch typ {
	case "text", "search":
		f.Type = form.FieldTypeText
	case "email", "url", "number", "date":
		f.Type = typ
	case "tel":
		f.Type = form.FieldTypePhone
	case "range":
		f.Type = form.FieldTypeNumber
	case "textarea":
		f.Type = form.FieldTypeTextarea
	case "file":
		f.Type = form.FieldTypeFile
		f.Validation = &form.FieldValidation{Accept: htmlAccept(attr(c, "accept"))}
	case "select":
		f.Type, f.Options = form.FieldTypeSelect, htmlSelectOptions(c)
		if len(f.Options) == 0 {
			return f, false
		}
	case "radio", "checkbox":
		for _, ctl := range g.controls {
			label := h.ownLabel(ctl)
			val := firstNonEmpty(attr(ctl, "value"), label)
			if label == "" {
				label = val
			}
			if label != "" {
				f.Options = append(f.Options, form.FieldOption{Label: label, Value: val})
			}
		}
		f.Type = typ
		if len(f.Options) == 0 {
			return f, false
		}
	default:
		return f, false
	}
	required := htmlRequired(c, wrap)
	label := h.groupLabel(g, wrap)
	if typ == "checkbox" && len(f.Options) == 1 {
		// A lone checkbox is a consent or a switch: its own label is the text.
		// Under a label of its own that the box does not repeat ("Updates"
		// over "Subscribe to updates") it keeps its one choice, so both are read.
		own := f.Options[0].Label
		switch {
		case label != "" && own != "" && !strings.EqualFold(strings.TrimSpace(own), strings.TrimSpace(label)):
		case required:
			f.Options = nil
			f.Type, f.Text, label = form.FieldTypeConsent, own, firstNonEmpty(label, own)
		default:
			f.Options = nil
			label = firstNonEmpty(label, own)
		}
	}
	nameSrc := g.name
	if plugin != PluginCF7 {
		nameSrc = firstNonEmpty(label, g.name)
	}
	f.Name = uniqueFieldName(nameSrc, taken)
	f.Label = firstNonEmpty(label, f.Name)
	consentWording(&f)
	if utf8.RuneCountInString(f.Label) > 200 {
		f.Label = string([]rune(f.Label)[:200])
	}
	if f.Type != form.FieldTypeConsent {
		f.Required = required
	} else {
		f.Required = true
	}
	if typ != "select" && typ != "radio" && typ != "checkbox" && typ != "file" {
		f.Placeholder = strings.TrimSpace(attr(c, "placeholder"))
	}
	return f, true
}

// htmlRequired reads the required marks of a control and its containers.
func htmlRequired(c, wrap *xhtml.Node) bool {
	if _, ok := attrOK(c, "required"); ok || strings.EqualFold(attr(c, "aria-required"), "true") || htmlHasAnyClass(c, htmlRequiredClass) {
		return true
	}
	return htmlInsideClass(c, wrap, htmlRequiredClass)
}

// attrOK reads an attribute and whether it is present.
func attrOK(n *xhtml.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// ownLabel is the label of one control: label[for], a wrapping label, or aria-label.
func (h *htmlForm) ownLabel(c *xhtml.Node) string {
	if id := attr(c, "id"); id != "" && h.labelFor[id] != nil {
		if t := formNodeText(h.labelFor[id]); t != "" {
			return t
		}
	}
	for p := c.Parent; p != nil; p = p.Parent {
		if p.Type == xhtml.ElementNode && p.Data == "label" {
			if t := formNodeText(p); t != "" {
				return t
			}
			break
		}
	}
	return strings.TrimSpace(attr(c, "aria-label"))
}

// groupLabel is the label of a field. For radios and checkboxes it is the
// legend of the fieldset, an outer label, or the first label of the field's
// container; the label of one option is not the label of the group.
func (h *htmlForm) groupLabel(g *htmlGroup, wrap *xhtml.Node) string {
	c := g.controls[0]
	typ := htmlControlType(c)
	if typ != "radio" && typ != "checkbox" {
		return firstNonEmpty(h.ownLabel(c), strings.TrimSpace(attr(c, "placeholder")))
	}
	labels := 0
	for p := c.Parent; p != nil && p != wrap; p = p.Parent {
		if p.Type != xhtml.ElementNode {
			continue
		}
		switch p.Data {
		case "label":
			if labels++; labels == 2 {
				if t := formNodeText(p); t != "" {
					return t
				}
			}
		case "fieldset":
			for k := p.FirstChild; k != nil; k = k.NextSibling {
				if k.Type == xhtml.ElementNode && k.Data == "legend" {
					if t := formNodeText(k); t != "" {
						return t
					}
				}
			}
		}
		if htmlHasAnyClass(p, []string{"gfield", "wpforms-field", "nf-field-container"}) {
			if l := htmlFirstLabel(p); l != nil {
				return formNodeText(l)
			}
			break
		}
	}
	if len(g.controls) == 1 {
		return h.ownLabel(c)
	}
	return ""
}

// htmlFirstLabel finds the first label or legend below n that holds no control.
func htmlFirstLabel(n *xhtml.Node) *xhtml.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		if (c.Data == "label" || c.Data == "legend") && !htmlHasControl(c) && formNodeText(c) != "" {
			return c
		}
		if l := htmlFirstLabel(c); l != nil {
			return l
		}
	}
	return nil
}

// htmlSelectOptions lists the options of a select; an empty value is the placeholder.
func htmlSelectOptions(sel *xhtml.Node) []form.FieldOption {
	var out []form.FieldOption
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != xhtml.ElementNode {
				continue
			}
			if c.Data == "option" {
				label := formNodeText(c)
				val, has := attrOK(c, "value")
				if !has {
					val = label
				}
				if val != "" && label != "" {
					out = append(out, form.FieldOption{Label: label, Value: val})
				}
				continue
			}
			walk(c)
		}
	}
	walk(sel)
	return out
}

// htmlAccept reads an accept attribute (".pdf,image/png") as allowed extensions.
func htmlAccept(s string) []string {
	var out []string
	for _, part := range strings.Split(strings.ToLower(s), ",") {
		ext := strings.TrimPrefix(strings.TrimSpace(part), ".")
		if ext == "image/png" {
			ext = "png"
		}
		if form.ValidAcceptExt(ext) && !hasString(out, ext) {
			out = append(out, ext)
		}
	}
	if len(out) == 0 {
		return []string{"pdf"}
	}
	return out
}
