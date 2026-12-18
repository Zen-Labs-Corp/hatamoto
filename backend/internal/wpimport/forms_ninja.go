package wpimport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
)

// maxNinjaForms is the most forms one export file may hold.
const maxNinjaForms = 200

// maxNinjaFileBytes bounds what the parser reads from one export file.
const maxNinjaFileBytes = 8 << 20

var ninjaTokenRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`\{\s*([a-zA-Z_]+\s*:[^{}]{1,100}?)\s*\}`)
})

// ninjaToken splits a "{kind:key}" placeholder (or its inner "kind:key") into
// kind and key.
func ninjaToken(tok string) (kind, key string, ok bool) {
	tok = strings.TrimSpace(strings.Trim(strings.TrimSpace(tok), "{}"))
	kind, key, ok = strings.Cut(tok, ":")
	return strings.ToLower(strings.TrimSpace(kind)), strings.TrimSpace(key), ok
}

// nfForm is a Ninja Forms export of one form.
type nfForm struct {
	// ID is the form id when the export carries one.
	ID jsonNumberOrString
	// Settings are the form settings: title and so on.
	Settings map[string]any
	// Fields are the form fields in order.
	Fields []nfField
	// Actions are the form actions: emails, messages, redirects.
	Actions []nfAction
}

// nfField is one Ninja Forms field. Exports nest its data under "settings";
// older ones keep it flat. Both read into Settings.
type nfField struct {
	ID       jsonNumberOrString
	Settings map[string]any
}

// nfAction is one Ninja Forms action, read like a field.
type nfAction struct {
	Settings map[string]any
}

// nfFlat reads an object whose data sits under "settings" or at the top.
func nfFlat(b []byte) (id jsonNumberOrString, settings map[string]any, err error) {
	var raw map[string]any
	if err = jsonx.Unmarshal(b, &raw, jsonx.StoredLoose); err != nil {
		return "", nil, err
	}
	settings = raw
	if s, ok := raw["settings"].(map[string]any); ok {
		settings = s
	}
	switch v := raw["id"].(type) {
	case string:
		id = jsonNumberOrString(strings.TrimSpace(v))
	case float64:
		id = jsonNumberOrString(strconv.FormatInt(int64(v), 10))
	}
	return id, settings, nil
}

// UnmarshalJSON reads a field in either layout.
func (f *nfField) UnmarshalJSON(b []byte) error {
	id, s, err := nfFlat(b)
	f.ID, f.Settings = id, s
	return err
}

// UnmarshalJSON reads an action in either layout.
func (a *nfAction) UnmarshalJSON(b []byte) error {
	_, s, err := nfFlat(b)
	a.Settings = s
	return err
}

// nfStr reads a setting as trimmed text.
func nfStr(s map[string]any, key string) string {
	switch v := s[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// nfOn reads a setting as a switch: 1, "1" and true are on.
func nfOn(s map[string]any, key string) bool {
	switch v := s[key].(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v == "1" || strings.EqualFold(v, "true")
	}
	return false
}

// nfActive is true unless the action is switched off.
func nfActive(s map[string]any) bool {
	if _, ok := s["active"]; !ok {
		return true
	}
	return nfOn(s, "active")
}

// nfOptions reads a list field's options.
func nfOptions(s map[string]any) []form.FieldOption {
	list, _ := s["options"].([]any)
	var out []form.FieldOption
	for _, it := range list {
		o, _ := it.(map[string]any)
		label := nfStr(o, "label")
		val := firstNonEmpty(nfStr(o, "value"), label)
		if label == "" {
			label = val
		}
		if label != "" {
			out = append(out, form.FieldOption{Label: label, Value: val})
		}
	}
	return out
}

// MapNinja converts a Ninja Forms form. Fields without a Hatamoto type are
// listed in Dropped; add-on conditional logic is not carried.
func MapNinja(f nfForm) MappedForm {
	m := MappedForm{FieldNames: map[string]string{}}
	taken := map[string]bool{}
	byKey := map[string]string{} // field key -> Hatamoto name
	emailKeys := map[string]bool{}
	conditions, captcha := 0, false
	for _, nf := range f.Fields {
		s := nf.Settings
		typ := strings.ToLower(nfStr(s, "type"))
		key := nfStr(s, "key")
		label := nfStr(s, "label")
		if c, ok := s["conditions"].([]any); ok && len(c) > 0 {
			conditions++
		}
		var fld form.FormField
		switch typ {
		case "submit":
			if m.Submit == "" {
				m.Submit = label
			}
			continue
		case "honeypot", "hr", "html", "textbox", "email", "phone", "textarea", "listselect", "listradio", "listcheckbox",
			"listmultiselect", "checkbox", "hidden", "number", "date", "firstname", "lastname", "address", "address2", "city", "zip", "starrating":
		case "recaptcha", "recaptcha_v3", "hcaptcha", "turnstile":
			captcha = true
			continue
		default:
			m.Dropped = append(m.Dropped, strings.TrimSpace(typ+" "+key))
			continue
		}
		if typ == "honeypot" {
			continue
		}
		switch typ {
		case "hr":
			fld.Type = form.FieldTypeDivider
		case "html":
			fld.Type, fld.Text = form.FieldTypeParagraph, stripTags(nfStr(s, "default"))
			if fld.Text == "" {
				continue
			}
		case "textbox", "firstname", "lastname", "address", "address2", "city", "zip":
			fld.Type = form.FieldTypeText
		case "starrating":
			fld.Type = form.FieldTypeNumber
		case "email", "phone", "textarea", "number", "date", "hidden":
			fld.Type = typ
		case "listselect":
			fld.Type, fld.Options = form.FieldTypeSelect, nfOptions(s)
		case "listradio":
			fld.Type, fld.Options = form.FieldTypeRadio, nfOptions(s)
		case "listcheckbox", "listmultiselect":
			fld.Type, fld.Options = form.FieldTypeCheckbox, nfOptions(s)
		case "checkbox":
			fld.Type, fld.Required = form.FieldTypeConsent, true
			fld.Text = label
		}
		if len(m.Fields) >= cf7MaxFields {
			m.Dropped = append(m.Dropped, strings.TrimSpace(typ+" "+key+" (too many fields)"))
			continue
		}
		if fld.Type == form.FieldTypeHidden {
			fld.Hidden = &form.HiddenSpec{Source: "static", Value: nfStr(s, "default")}
		}
		fld.Name = uniqueFieldName(firstNonEmpty(key, typ), taken)
		fld.Label = firstNonEmpty(label, key, fld.Name)
		if utf8.RuneCountInString(fld.Label) > 200 {
			fld.Label = string([]rune(fld.Label)[:200])
		}
		if fld.Type != form.FieldTypeConsent && fld.Type != form.FieldTypeHidden && !fld.IsLayout() {
			fld.Required = nfOn(s, "required")
		}
		if !fld.IsLayout() && fld.Type != form.FieldTypeHidden {
			fld.Placeholder = nfStr(s, "placeholder")
			if typ != "listselect" {
				fld.DefaultValue = nfStr(s, "default")
			}
		}
		fld.HelpText = stripTags(nfStr(s, "desc_text"))
		fld.ID = "f" + strconv.Itoa(len(m.Fields)+1)
		fld.Position = len(m.Fields)
		m.Fields = append(m.Fields, fld)
		id := firstNonEmpty(string(nf.ID), key)
		if id != "" {
			m.FieldNames[id] = fld.Name
		}
		if key != "" {
			byKey[key] = fld.Name
		}
		if fld.Type == form.FieldTypeEmail && key != "" {
			emailKeys[key] = true
		}
	}
	if conditions > 0 {
		m.Conditional = true
		m.Notes = append(m.Notes, fmt.Sprintf("%d conditional rules not carried", conditions))
	}
	if captcha {
		m.Notes = append(m.Notes, "had a captcha: turn on captcha for this form")
	}
	ninjaActions(&m, f.Actions, byKey, emailKeys)
	validateMapped(&m)
	return m
}

// ninjaActions applies the email, message and redirect actions.
func ninjaActions(m *MappedForm, actions []nfAction, byKey map[string]string, emailKeys map[string]bool) {
	var chosen *notification
	emails, removed := 0, 0
	var msg, redirect string
	for _, a := range actions {
		s := a.Settings
		if !nfActive(s) {
			continue
		}
		switch strings.ToLower(nfStr(s, "type")) {
		case "email":
			emails++
			if chosen != nil {
				continue
			}
			n, gone, ok := ninjaNotification(s, byKey, emailKeys)
			removed += gone
			if ok {
				chosen = &n
			}
		case "successmessage":
			if msg == "" {
				// Merge tags such as {field:name} would show as typed: the
				// success message is plain text here, as for the other plugins.
				msg, _ = rewriteTokens(nfStr(s, "success_msg"), gfMergeTagRe(), func(string) (string, bool) { return "", false })
			}
		case "redirect":
			if redirect == "" {
				redirect = nfStr(s, "redirect_url")
			}
		}
	}
	if chosen != nil {
		chosen.Extra = emails - 1
		applyNotification(m, *chosen)
	} else if emails > 0 {
		m.Notes = append(m.Notes, strconv.Itoa(emails)+" notifications not carried (they mail the visitor)")
	}
	if removed > 0 {
		m.Notes = append(m.Notes, strconv.Itoa(removed)+" notification placeholders not carried")
	}
	applyConfirmation(m, msg, redirect)
}

// ninjaNotification reads an email action. It is usable when it mails the
// site admin or a fixed address; one that mails the visitor is skipped.
func ninjaNotification(s map[string]any, byKey map[string]string, emailKeys map[string]bool) (n notification, removed int, ok bool) {
	for _, to := range strings.FieldsFunc(nfStr(s, "to"), func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		to = strings.TrimSpace(to)
		if ninjaTokenRe().FindString(to) == to {
			kind, key, _ := ninjaToken(to)
			if k := strings.ToLower(key); (kind == "wp" || kind == "system") && (k == "admin_email" || k == "site_email") {
				n.ToAdmin = true
			}
			continue
		}
		if strings.Contains(to, "@") && !strings.ContainsAny(to, "{}") {
			n.To = append(n.To, to)
		}
	}
	if len(n.To) == 0 && !n.ToAdmin {
		return n, 0, false
	}
	var gone []string
	n.Subject, gone = rewriteTokens(nfStr(s, "email_subject"), ninjaTokenRe(), func(tok string) (string, bool) {
		kind, key, _ := ninjaToken(tok)
		name, found := byKey[key]
		return name, found && kind == "field"
	})
	removed = len(gone)
	if kind, key, ok := ninjaToken(nfStr(s, "reply_to")); ok && kind == "field" && emailKeys[key] {
		n.ReplyToField = byKey[key]
	}
	return n, removed, true
}

// ParseNinjaExport reads a Ninja Forms export (.nff): JSON of one form, a
// list of forms, or the older serialized PHP array. Anything else is
// ErrFormFile. Entries are not part of an export.
func ParseNinjaExport(r io.Reader) ([]SourceForm, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxNinjaFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxNinjaFileBytes {
		return nil, fmt.Errorf("%w: file too large", ErrFormFile)
	}
	b = []byte(strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff")))
	if strings.HasPrefix(string(b), "a:") {
		v, err := phpUnserialize(string(b))
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrFormFile, err)
		}
		if b, err = jsonx.Marshal(phpToAny(v)); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrFormFile, err)
		}
	}
	if len(b) == 0 || (b[0] != '{' && b[0] != '[') {
		return nil, ErrFormFile
	}
	var forms []nfForm
	if b[0] == '[' {
		err = jsonx.Unmarshal(b, &forms, jsonx.StoredLoose)
	} else {
		var one nfForm
		if err = jsonx.Unmarshal(b, &one, jsonx.StoredLoose); err == nil {
			forms = []nfForm{one}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFormFile, err)
	}
	if len(forms) > maxNinjaForms {
		forms = forms[:maxNinjaForms]
	}
	var out []SourceForm
	for _, f := range forms {
		if len(f.Fields) == 0 && len(f.Actions) == 0 && f.Settings == nil {
			continue
		}
		out = append(out, ninjaSourceForm(f))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no forms found", ErrFormFile)
	}
	return out, nil
}

// UnmarshalJSON reads a form; settings sit under "settings" and the form id
// may be at the top or in the settings.
func (f *nfForm) UnmarshalJSON(b []byte) error {
	var raw struct {
		ID       jsonNumberOrString `json:"id"`
		Settings map[string]any     `json:"settings"`
		Fields   []nfField          `json:"fields"`
		Actions  []nfAction         `json:"actions"`
	}
	if err := jsonx.Unmarshal(b, &raw, jsonx.StoredLoose); err != nil {
		return err
	}
	*f = nfForm{ID: raw.ID, Settings: raw.Settings, Fields: raw.Fields, Actions: raw.Actions}
	return nil
}

// ninjaSourceForm wraps a mapped form. The form id is read from the export,
// else from the parent_id its fields and actions carry. An export without
// either gets a stable id made from its fields, so the same file dedupes on
// re-import.
func ninjaSourceForm(f nfForm) SourceForm {
	id := string(f.ID)
	if id == "" {
		id = firstNonEmpty(nfStr(f.Settings, "id"), nfStr(f.Settings, "form_id"), ninjaParentID(f))
	}
	noID := id == ""
	if noID {
		h := sha256.New()
		for _, fld := range f.Fields {
			fmt.Fprintf(h, "%s|%s|%s\n", nfStr(fld.Settings, "type"), nfStr(fld.Settings, "key"), nfStr(fld.Settings, "label"))
		}
		id = "x" + hex.EncodeToString(h.Sum(nil))[:10]
	}
	return SourceForm{
		Plugin: PluginNinja, Via: ViaExport, ID: id, NoID: noID,
		Title:  nfStr(f.Settings, "title"),
		Mapped: MapNinja(f),
	}
}

// ninjaParentID is the form id a Ninja Forms 3 export keeps only as the
// parent_id of each field and action: the export has no id of its own. It is
// "" when none carries one, when one is not a number, or when they disagree.
func ninjaParentID(f nfForm) string {
	id := ""
	ok := func(s map[string]any) bool {
		p := nfStr(s, "parent_id")
		switch {
		case p == "":
			return true
		case !numericIDRe().MatchString(p) || id != "" && p != id:
			return false
		}
		id = p
		return true
	}
	for _, fld := range f.Fields {
		if !ok(fld.Settings) {
			return ""
		}
	}
	for _, a := range f.Actions {
		if !ok(a.Settings) {
			return ""
		}
	}
	return id
}

// phpToAny turns a PHP array into JSON-shaped values: a list when its keys
// are 0..n-1, a map otherwise.
func phpToAny(v any) any {
	a, ok := v.(*phpArray)
	if !ok {
		return v
	}
	list := true
	for i, k := range a.Keys {
		if k != strconv.Itoa(i) {
			list = false
			break
		}
	}
	if list {
		out := make([]any, 0, len(a.Keys))
		for _, k := range a.Keys {
			out = append(out, phpToAny(a.Vals[k]))
		}
		return out
	}
	out := make(map[string]any, len(a.Keys))
	for _, k := range a.Keys {
		out[k] = phpToAny(a.Vals[k])
	}
	return out
}
