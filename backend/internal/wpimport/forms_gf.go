package wpimport

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
)

// maxExportForms is the most forms one export file or REST listing yields.
const maxExportForms = 200

// maxJSONListItems is the most elements a lenient list keeps.
const maxJSONListItems = 1000

var (
	gfMergeTagRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`\{[^{}]*\}`) })
	gfFieldTagRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`:(\d+(?:\.\d+)?)(?::[A-Za-z_]+)?\}$`)
	})
)

// jsonList reads plugin JSON that holds a list either as an array or as an
// object of items (in file order), and reads anything else as an empty list.
// Plugins write "" or false where a list is expected, and an element that does
// not fit is skipped.
type jsonList[T any] []T

// UnmarshalJSON accepts an array or an object; other values give an empty list.
func (l *jsonList[T]) UnmarshalJSON(b []byte) error {
	*l = nil
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil
	}
	var out []T
	switch b[0] {
	case '[':
		var items []jsontext.Value
		if jsonx.Unmarshal(b, &items, jsonx.StoredLoose) != nil {
			return nil
		}
		for _, raw := range items {
			var t T
			if len(out) < maxJSONListItems && jsonx.Unmarshal(raw, &t, jsonx.StoredLoose) == nil {
				out = append(out, t)
			}
		}
	case '{':
		dec := jsontext.NewDecoder(bytes.NewReader(b))
		if _, err := dec.ReadToken(); err != nil {
			return nil
		}
		for dec.PeekKind() != '}' {
			if _, err := dec.ReadToken(); err != nil {
				break
			}
			raw, err := dec.ReadValue()
			if err != nil {
				break
			}
			var t T
			if len(out) < maxJSONListItems && jsonx.Unmarshal(raw, &t, jsonx.StoredLoose) == nil {
				out = append(out, t)
			}
		}
	}
	*l = out
	return nil
}

// jsonBool reads a flag that plugins write as true, 1, "1" or "true".
type jsonBool bool

// UnmarshalJSON never fails; anything unknown is false.
func (j *jsonBool) UnmarshalJSON(b []byte) error {
	switch strings.Trim(strings.TrimSpace(string(b)), `"`) {
	case "true", "1":
		*j = true
	default:
		*j = false
	}
	return nil
}

type gfChoice struct {
	Text  jsonNumberOrString `json:"text"`
	Value jsonNumberOrString `json:"value"`
}

type gfInput struct {
	ID       jsonNumberOrString `json:"id"`
	Label    string             `json:"label"`
	IsHidden jsonBool           `json:"isHidden"`
}

type gfRule struct {
	FieldID  jsonNumberOrString `json:"fieldId"`
	Operator string             `json:"operator"`
	Value    jsonNumberOrString `json:"value"`
}

// gfLogic is a field's conditionalLogic. Plugins write "" when it is off.
type gfLogic struct {
	ActionType string
	Rules      []gfRule
}

// UnmarshalJSON reads an object and ignores any other value.
func (l *gfLogic) UnmarshalJSON(b []byte) error {
	*l = gfLogic{}
	var raw struct {
		ActionType string             `json:"actionType"`
		Rules      jsonList[gfRule]   `json:"rules"`
		LogicType  jsonNumberOrString `json:"logicType"`
	}
	if jsonx.Unmarshal(b, &raw, jsonx.StoredLoose) == nil {
		l.ActionType, l.Rules = raw.ActionType, raw.Rules
	}
	return nil
}

type gfField struct {
	ID               jsonNumberOrString `json:"id"`
	Type             string             `json:"type"`
	Label            string             `json:"label"`
	IsRequired       jsonBool           `json:"isRequired"`
	Placeholder      string             `json:"placeholder"`
	Description      string             `json:"description"`
	DefaultValue     jsonNumberOrString `json:"defaultValue"`
	Content          string             `json:"content"`
	CheckboxLabel    string             `json:"checkboxLabel"`
	MaxLength        jsonNumberOrString `json:"maxLength"`
	RangeMin         jsonNumberOrString `json:"rangeMin"`
	RangeMax         jsonNumberOrString `json:"rangeMax"`
	AllowedExt       string             `json:"allowedExtensions"`
	MaxFileSize      jsonNumberOrString `json:"maxFileSize"`
	Choices          jsonList[gfChoice] `json:"choices"`
	Inputs           jsonList[gfInput]  `json:"inputs"`
	ConditionalLogic *gfLogic           `json:"conditionalLogic"`
}

type gfNotification struct {
	IsActive *jsonBool          `json:"isActive"`
	Event    string             `json:"event"`
	ToType   string             `json:"toType"`
	To       jsonNumberOrString `json:"to"`
	Subject  string             `json:"subject"`
	Message  string             `json:"message"`
	ReplyTo  string             `json:"replyTo"`
	BCC      string             `json:"bcc"`
}

type gfConfirmation struct {
	Type      string   `json:"type"`
	Message   string   `json:"message"`
	URL       string   `json:"url"`
	IsDefault jsonBool `json:"isDefault"`
	Logic     *gfLogic `json:"conditionalLogic"`
}

// gfForm is a Gravity Forms form as an export file or /gf/v2/forms/{id} holds it.
type gfForm struct {
	ID            jsonNumberOrString       `json:"id"`
	Title         string                   `json:"title"`
	Fields        jsonList[gfField]        `json:"fields"`
	Notifications jsonList[gfNotification] `json:"notifications"`
	Confirmations jsonList[gfConfirmation] `json:"confirmations"`
	Button        struct {
		Text string `json:"text"`
	} `json:"button"`
}

// valid tells a real form from the other members of an export object.
func (f gfForm) valid() bool { return f.Title != "" || len(f.Fields) > 0 }

// decodeGFForm reads one form object, as /gf/v2/forms/{id} returns it.
func decodeGFForm(b []byte) (gfForm, error) {
	var f gfForm
	if err := jsonx.Unmarshal(b, &f, jsonx.StoredLoose); err != nil || !f.valid() {
		return gfForm{}, fmt.Errorf("%w: not a Gravity Forms form", ErrFormFile)
	}
	return f, nil
}

// gfLogicOp normalises a Gravity Forms operator and value into a rule op.
func gfLogicOp(op, value string) string {
	switch strings.ToLower(op) {
	case "is":
		if value == "" {
			return "empty"
		}
		return "is"
	case "isnot":
		if value == "" {
			return "filled"
		}
		return "is_not"
	case "contains":
		return "contains"
	}
	return "other"
}

// gfBuilder maps one form; it keeps the source-id lookups the logic and
// merge tags need.
type gfBuilder struct {
	m     MappedForm
	taken map[string]bool
	ids   map[string]string // source field id -> Hatamoto field id
	logic []gfPendingLogic
	seen  int // fields that had conditional logic
}

type gfPendingLogic struct {
	index int // into m.Fields
	logic *gfLogic
}

// MapGF converts a Gravity Forms form into Hatamoto fields and settings.
func MapGF(f gfForm) MappedForm {
	b := &gfBuilder{taken: map[string]bool{}, ids: map[string]string{}}
	b.m.FieldNames = map[string]string{}
	b.m.Submit = strings.TrimSpace(f.Button.Text)
	for _, gf := range f.Fields {
		b.field(gf)
	}
	droppedRules := 0
	for _, p := range b.logic {
		var rules []rule
		for _, r := range p.logic.Rules {
			rules = append(rules, rule{Field: string(r.FieldID), Op: gfLogicOp(r.Operator, string(r.Value)), Value: string(r.Value)})
		}
		if l, ok := fieldLogic(!strings.EqualFold(p.logic.ActionType, "hide"), rules, b.ids); ok {
			b.m.Fields[p.index].Logic = l
			b.m.Rules++
		} else {
			droppedRules += max(len(rules), 1)
		}
	}
	b.notification(f)
	b.confirmation(f)
	validateMapped(&b.m)
	validateMapped(&b.m) // a dropped field may have been the target of a rule
	if b.seen > 0 && b.m.Rules == 0 {
		b.m.Conditional = true
	}
	if droppedRules > 0 {
		b.m.Notes = append(b.m.Notes, strconv.Itoa(droppedRules)+" conditional rules not carried")
	}
	return b.m
}

func gfDropped(gf gfField) string {
	return strings.TrimSpace(gf.Type + " " + gf.Label)
}

// add appends a Hatamoto field and returns its index, or -1 at the field cap.
func (b *gfBuilder) add(gf gfField, f form.FormField) int {
	if len(b.m.Fields) >= cf7MaxFields {
		b.m.Dropped = append(b.m.Dropped, gfDropped(gf)+" (too many fields)")
		return -1
	}
	if utf8.RuneCountInString(f.Label) > 200 {
		f.Label = string([]rune(f.Label)[:200])
	}
	f.ID = "f" + strconv.Itoa(len(b.m.Fields)+1)
	f.Position = len(b.m.Fields)
	b.m.Fields = append(b.m.Fields, f)
	if gf.ConditionalLogic != nil && len(gf.ConditionalLogic.Rules) > 0 {
		b.seen++
		b.logic = append(b.logic, gfPendingLogic{index: len(b.m.Fields) - 1, logic: gf.ConditionalLogic})
	}
	return len(b.m.Fields) - 1
}

// register records the source id of a mapped input.
func (b *gfBuilder) register(srcID string, idx int) {
	if srcID == "" || idx < 0 {
		return
	}
	if _, dup := b.ids[srcID]; !dup {
		b.ids[srcID] = b.m.Fields[idx].ID
		b.m.FieldNames[srcID] = b.m.Fields[idx].Name
	}
}

func (b *gfBuilder) label(gf gfField) string {
	return firstNonEmpty(strings.TrimSpace(gf.Label), strings.TrimSpace(gf.Type+" "+string(gf.ID)))
}

func (b *gfBuilder) field(gf gfField) {
	f := form.FormField{
		Label: b.label(gf), Required: bool(gf.IsRequired), Placeholder: gf.Placeholder,
		HelpText: stripTags(gf.Description), DefaultValue: string(gf.DefaultValue),
	}
	switch gf.Type {
	case "text", "email", "phone", "textarea", "number", "date", "website":
		f.Type = map[string]string{"phone": form.FieldTypePhone, "website": form.FieldTypeURL}[gf.Type]
		if f.Type == "" {
			f.Type = gf.Type
		}
		f.Validation = gfValidation(gf)
	case "select", "radio", "checkbox", "multiselect":
		f.Type = gf.Type
		if gf.Type == "multiselect" {
			f.Type = form.FieldTypeCheckbox
		}
		for _, c := range gf.Choices {
			f.Options = append(f.Options, form.FieldOption{Label: string(c.Text), Value: firstNonEmpty(string(c.Value), string(c.Text))})
		}
		if f.Type == form.FieldTypeCheckbox && len(f.Options) <= 1 {
			f.Options = nil
		}
	case "consent":
		f.Type = form.FieldTypeConsent
		f.Text = firstNonEmpty(gf.CheckboxLabel, gf.Label)
		f.DefaultValue, f.Placeholder = "", ""
	case "hidden":
		f.Type = form.FieldTypeHidden
		f.Hidden = &form.HiddenSpec{Source: "static", Value: string(gf.DefaultValue)}
		f.DefaultValue, f.Required = "", false
	case "fileupload":
		f.Type = form.FieldTypeFile
		f.Validation = gfFileValidation(gf)
	case "section":
		text := firstNonEmpty(strings.TrimSpace(gf.Label), stripTags(gf.Description))
		if text == "" {
			return
		}
		b.add(gf, form.FormField{Type: form.FieldTypeHeading, Label: text, Text: text})
		return
	case "html":
		text := stripTags(gf.Content)
		if text == "" {
			return
		}
		b.add(gf, form.FormField{Type: form.FieldTypeParagraph, Label: "Text", Text: text})
		return
	case "name", "address":
		b.composite(gf, f)
		return
	case "captcha":
		b.note("had a captcha: turn on captcha for this form")
		return
	case "honeypot":
		return
	default: // page, product, total, calculation, option, quantity, shipping, creditcard, list, time, post_* ...
		if gf.Type == "page" {
			b.m.Dropped = append(b.m.Dropped, "multi-page")
		} else {
			b.m.Dropped = append(b.m.Dropped, gfDropped(gf))
		}
		return
	}
	f.Name = uniqueFieldName(f.Label, b.taken)
	if idx := b.add(gf, f); idx >= 0 {
		b.register(string(gf.ID), idx)
	} else {
		delete(b.taken, f.Name)
	}
}

// note appends a report note once.
func (b *gfBuilder) note(s string) {
	if !hasString(b.m.Notes, s) {
		b.m.Notes = append(b.m.Notes, s)
	}
}

// composite maps a name or address field to one text field per visible input.
func (b *gfBuilder) composite(gf gfField, base form.FormField) {
	first := -1
	for _, in := range gf.Inputs {
		if in.IsHidden || in.ID == "" {
			continue
		}
		f := base
		f.Type = form.FieldTypeText
		f.Label = firstNonEmpty(strings.TrimSpace(in.Label), b.label(gf))
		f.Name = uniqueFieldName(f.Label, b.taken)
		idx := b.add(gf, f)
		if idx < 0 {
			delete(b.taken, f.Name)
			return
		}
		if first < 0 {
			first = idx
		}
		b.register(string(in.ID), idx)
	}
	if first < 0 {
		f := base
		f.Type = form.FieldTypeText
		f.Name = uniqueFieldName(f.Label, b.taken)
		if first = b.add(gf, f); first < 0 {
			delete(b.taken, f.Name)
		}
	}
	b.register(string(gf.ID), first)
}

func gfValidation(gf gfField) *form.FieldValidation {
	v := &form.FieldValidation{MaxLength: cf7Int(string(gf.MaxLength))}
	if gf.Type == "number" {
		v.Min, v.Max = cf7Int(string(gf.RangeMin)), cf7Int(string(gf.RangeMax))
	}
	if v.MaxLength == nil && v.Min == nil && v.Max == nil {
		return nil
	}
	return v
}

func gfFileValidation(gf gfField) *form.FieldValidation {
	v := &form.FieldValidation{Accept: cf7Accept(strings.NewReplacer(",", "|", " ", "").Replace(gf.AllowedExt))}
	if mb := cf7Int(string(gf.MaxFileSize)); mb != nil && *mb > 0 {
		mb2 := min(*mb, form.MaxFileUploadMB)
		v.MaxMB = &mb2
	}
	return v
}

// gfTokens rewrites merge tags such as {Name:1} or {Email:2} to {{name}}.
func (b *gfBuilder) tokens(s string) (string, []string) {
	return rewriteTokens(s, gfMergeTagRe(), func(tok string) (string, bool) {
		sub := gfFieldTagRe().FindStringSubmatch(tok)
		if sub == nil {
			return "", false
		}
		name, ok := b.m.FieldNames[sub[1]]
		return name, ok
	})
}

// notification takes the first active email notification.
func (b *gfBuilder) notification(f gfForm) {
	var primary *gfNotification
	extra, routing := 0, false
	for i := range f.Notifications {
		n := &f.Notifications[i]
		if n.IsActive != nil && !bool(*n.IsActive) || n.Event != "" && n.Event != "form_submission" {
			continue
		}
		switch n.ToType {
		case "routing":
			routing = true
			extra++
		case "field":
			extra++
		default:
			if primary == nil {
				primary = n
			} else {
				extra++
			}
		}
	}
	if routing {
		b.note("routing rules on notifications not carried")
	}
	if primary == nil {
		if extra > 0 {
			b.m.Notes = append(b.m.Notes, strconv.Itoa(extra)+" notifications not carried")
		}
		return
	}
	n := notification{Extra: extra}
	for _, part := range strings.Split(string(primary.To), ",") {
		part = oneLine(part)
		switch {
		case strings.EqualFold(part, "{admin_email}"):
			n.ToAdmin = true
		case strings.Contains(part, "@") && !strings.Contains(part, "{"):
			n.To = append(n.To, part)
		}
	}
	subject, removed := b.tokens(primary.Subject)
	n.Subject = subject
	if len(removed) > 0 {
		b.m.Notes = append(b.m.Notes, "subject tags not carried: "+strings.Join(removed, " "))
	}
	if r := strings.TrimSpace(primary.ReplyTo); r != "" {
		if name, _ := b.tokens(r); strings.HasPrefix(name, "{{") && strings.HasSuffix(name, "}}") {
			field := strings.TrimSuffix(strings.TrimPrefix(name, "{{"), "}}")
			if b.m.fieldType(field) == form.FieldTypeEmail {
				n.ReplyToField = field
			}
		}
	}
	if strings.TrimSpace(primary.BCC) != "" {
		b.note("Bcc recipients not carried")
	}
	if msg := strings.TrimSpace(primary.Message); msg != "" && !strings.EqualFold(msg, "{all_fields}") {
		b.note("custom mail body not carried: notifications list every field")
	}
	applyNotification(&b.m, n)
}

// confirmation takes the default confirmation.
func (b *gfBuilder) confirmation(f gfForm) {
	var pick *gfConfirmation
	for i := range f.Confirmations {
		c := &f.Confirmations[i]
		if pick == nil || bool(c.IsDefault) && !bool(pick.IsDefault) {
			pick = c
		}
	}
	if pick == nil {
		return
	}
	if len(f.Confirmations) > 1 {
		b.m.Notes = append(b.m.Notes, strconv.Itoa(len(f.Confirmations)-1)+" more confirmations not carried")
	}
	clean := func(s string) string {
		out, _ := rewriteTokens(s, gfMergeTagRe(), func(string) (string, bool) { return "", false })
		return out
	}
	switch pick.Type {
	case "redirect":
		if strings.Contains(pick.URL, "{") {
			b.note("redirect with merge tags not carried")
			return
		}
		applyConfirmation(&b.m, "", pick.URL)
	case "page":
		b.note("page confirmation not carried")
	default:
		applyConfirmation(&b.m, clean(pick.Message), "")
	}
}

// gfSourceForm wraps a Gravity Forms form read via the given source.
func gfSourceForm(f gfForm, via string) SourceForm {
	return SourceForm{Plugin: PluginGF, Via: via, ID: string(f.ID), Title: strings.TrimSpace(f.Title), Mapped: MapGF(f)}
}

// ParseGFExport reads a Gravity Forms export file: an object keyed "0".."n"
// next to a "version" member, a plain array, or one form object. The file is
// data only; nothing in it is executed. The size cap is the caller's.
func ParseGFExport(r io.Reader) ([]SourceForm, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read the Gravity Forms export: %w", err)
	}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	if len(b) == 0 || b[0] != '{' && b[0] != '[' {
		return nil, fmt.Errorf("%w: not a Gravity Forms export", ErrFormFile)
	}
	var list jsonList[gfForm]
	_ = list.UnmarshalJSON(b)
	var forms []gfForm
	for _, f := range list {
		if f.valid() {
			forms = append(forms, f)
		}
	}
	if len(forms) == 0 && b[0] == '{' {
		if f, err := decodeGFForm(b); err == nil {
			forms = append(forms, f)
		}
	}
	if len(forms) == 0 {
		return nil, fmt.Errorf("%w: no Gravity Forms forms found", ErrFormFile)
	}
	var out []SourceForm
	for i, f := range forms {
		if i >= maxExportForms {
			break
		}
		if f.ID == "" {
			f.ID = jsonNumberOrString(strconv.Itoa(i + 1))
		}
		out = append(out, gfSourceForm(f, ViaExport))
	}
	return out, nil
}

// gfEntryText renders an entry value as text.
func gfEntryText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case jsontext.Value:
		return strings.Trim(string(t), `"`)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

// gfEntry reads one entry of /gf/v2/forms/{id}/entries: "id", "date_created"
// (UTC), "status" and the answers under their field ids ("3", "4.1"). names
// maps source field ids to Hatamoto names; the inputs of a checkbox field
// ("4.1", "4.2") are gathered under "4". Everything else is ignored.
func gfEntry(raw map[string]any, names map[string]string) (MappedEntry, bool) {
	e := MappedEntry{SourceID: gfEntryText(raw["id"]), Status: gfEntryText(raw["status"]), Data: map[string]any{}}
	if e.SourceID == "" {
		return MappedEntry{}, false
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", gfEntryText(raw["date_created"]), time.UTC); err == nil {
		e.CreatedAt = t
	}
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		val := gfEntryText(raw[key])
		if val == "" || !gfEntryKey(key) {
			continue
		}
		if _, ok := names[key]; ok {
			e.Data[key] = val
			continue
		}
		if base, _, dotted := strings.Cut(key, "."); dotted {
			if _, ok := names[base]; ok {
				list, _ := e.Data[base].([]any)
				e.Data[base] = append(list, val)
			}
		}
	}
	return e, true
}

// gfEntryKey reports whether an entry key is a field id such as "3" or "4.1".
func gfEntryKey(k string) bool {
	if k == "" || k[0] == '.' || k[len(k)-1] == '.' {
		return false
	}
	return strings.Trim(k, "0123456789.") == "" && strings.Count(k, ".") <= 1
}
