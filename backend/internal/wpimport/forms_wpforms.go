package wpimport

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
)

// wpfFieldTagRe reads a {field_id="3"} smart tag.
var wpfFieldTagRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^\{field_id="(\d+)"\}$`) })

type wpfChoice struct {
	// Key is the choice id (the key of the choices object, 1-based for a
	// list); conditional rules refer to a choice by it.
	Key   string
	Label jsonNumberOrString `json:"label"`
	Value jsonNumberOrString `json:"value"`
}

// wpfChoices reads the choices of a field, an object keyed by choice id or a
// list, keeping the keys.
type wpfChoices []wpfChoice

func (c *wpfChoices) UnmarshalJSON(b []byte) error {
	*c = nil
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' {
		var list jsonList[wpfChoice]
		if err := list.UnmarshalJSON(b); err != nil {
			return err
		}
		for i, ch := range list {
			ch.Key = strconv.Itoa(i + 1)
			*c = append(*c, ch)
		}
		return nil
	}
	dec := jsontext.NewDecoder(bytes.NewReader(b))
	if _, err := dec.ReadToken(); err != nil {
		return nil
	}
	for dec.PeekKind() != '}' && len(*c) < maxJSONListItems {
		tok, err := dec.ReadToken()
		if err != nil {
			break
		}
		key := tok.String()
		raw, err := dec.ReadValue()
		if err != nil {
			break
		}
		var ch wpfChoice
		if jsonx.Unmarshal(raw, &ch, jsonx.StoredLoose) == nil {
			ch.Key = key
			*c = append(*c, ch)
		}
	}
	return nil
}

// wpfRule is one condition of a field's conditional logic.
type wpfRule struct {
	Field    jsonNumberOrString `json:"field"`
	Operator string             `json:"operator"`
	Value    jsonNumberOrString `json:"value"`
}

type wpfField struct {
	ID               jsonNumberOrString          `json:"id"`
	Type             string                      `json:"type"`
	Label            string                      `json:"label"`
	Description      string                      `json:"description"`
	Required         jsonBool                    `json:"required"`
	Placeholder      string                      `json:"placeholder"`
	DefaultValue     jsonNumberOrString          `json:"default_value"`
	Format           string                      `json:"format"`
	Code             string                      `json:"code"`
	Content          string                      `json:"content"`
	LimitEnabled     jsonBool                    `json:"limit_enabled"`
	LimitCount       jsonNumberOrString          `json:"limit_count"`
	LimitMode        string                      `json:"limit_mode"`
	Min              jsonNumberOrString          `json:"min"`
	Max              jsonNumberOrString          `json:"max"`
	Extensions       string                      `json:"extensions"`
	MaxSize          jsonNumberOrString          `json:"max_size"`
	Choices          wpfChoices                  `json:"choices"`
	ConditionalLogic jsonBool                    `json:"conditional_logic"`
	ConditionalType  string                      `json:"conditional_type"`
	Conditionals     jsonList[jsonList[wpfRule]] `json:"conditionals"`
}

type wpfNotification struct {
	Email   string `json:"email"`
	Subject string `json:"subject"`
	ReplyTo string `json:"replyto"`
	Message string `json:"message"`
}

type wpfConfirmation struct {
	Type     string             `json:"type"`
	Message  string             `json:"message"`
	Redirect string             `json:"redirect"`
	Page     jsonNumberOrString `json:"page"`
}

type wpfSettings struct {
	FormTitle          string                    `json:"form_title"`
	SubmitText         string                    `json:"submit_text"`
	NotificationEnable *jsonBool                 `json:"notification_enable"`
	Notifications      jsonList[wpfNotification] `json:"notifications"`
	Confirmations      jsonList[wpfConfirmation] `json:"confirmations"`
	// Recaptcha is the form's "Enable CAPTCHA" switch: the site's captcha
	// (WPForms > Settings > CAPTCHA) guards the form.
	Recaptcha jsonBool `json:"recaptcha"`
}

// wpfForm is a WPForms form as an export file or a wpforms post holds it.
type wpfForm struct {
	ID       jsonNumberOrString `json:"id"`
	Fields   jsonList[wpfField] `json:"fields"`
	Settings wpfSettings        `json:"settings"`
}

// valid tells a real form from the other members of an export object.
func (f wpfForm) valid() bool { return f.Settings.FormTitle != "" || len(f.Fields) > 0 }

// wpfOp normalises a WPForms operator and value into a rule op.
func wpfOp(op string) string {
	switch op {
	case "==":
		return "is"
	case "!=":
		return "is_not"
	case "c":
		return "contains"
	case "e":
		return "empty"
	case "!e":
		return "filled"
	}
	return "other"
}

// MapWPForms converts a WPForms form into Hatamoto fields and settings.
func MapWPForms(f wpfForm) MappedForm {
	b := &wpfBuilder{taken: map[string]bool{}, ids: map[string]string{}, choices: map[string]map[string]string{}}
	b.m.FieldNames = map[string]string{}
	b.m.Submit = strings.TrimSpace(f.Settings.SubmitText)
	for i, wf := range f.Fields {
		if wf.ID == "" {
			wf.ID = jsonNumberOrString(strconv.Itoa(i + 1))
		}
		b.field(wf)
	}
	droppedRules := 0
	for _, p := range b.logic {
		var rules []rule
		groups := 0
		for _, g := range p.field.Conditionals {
			groups++
			for _, r := range g {
				rules = append(rules, b.wpfRule(r))
			}
		}
		if groups == 1 {
			if l, ok := fieldLogic(!strings.EqualFold(p.field.ConditionalType, "hide"), rules, b.ids); ok {
				b.m.Fields[p.index].Logic = l
				b.m.Rules++
				continue
			}
		}
		droppedRules += max(len(rules), 1)
	}
	b.notification(f.Settings)
	b.confirmation(f.Settings)
	if f.Settings.Recaptcha {
		markCaptcha(&b.m)
	}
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

type wpfBuilder struct {
	m     MappedForm
	taken map[string]bool
	ids   map[string]string // source field id -> Hatamoto field id
	// choices maps a source field id to its choice ids and option values.
	choices map[string]map[string]string
	logic   []wpfPendingLogic
	seen    int // fields that had conditional logic
}

type wpfPendingLogic struct {
	index int // into m.Fields
	field wpfField
}

// wpfRule converts a rule. WPForms stores the choice id as the value of a rule
// on a choice field; Hatamoto compares the option value. A value that is not a
// choice id of its field is kept when it names an option, else the rule is
// marked as not carried.
func (b *wpfBuilder) wpfRule(r wpfRule) rule {
	out := rule{Field: string(r.Field), Op: wpfOp(r.Operator), Value: string(r.Value)}
	choices, ok := b.choices[out.Field]
	if !ok || out.Op == "empty" || out.Op == "filled" {
		return out
	}
	if v, ok := choices[out.Value]; ok {
		out.Value = v
		return out
	}
	for _, v := range choices {
		if v == out.Value {
			return out
		}
	}
	out.Op = "other"
	return out
}

func (b *wpfBuilder) note(s string) {
	if !hasString(b.m.Notes, s) {
		b.m.Notes = append(b.m.Notes, s)
	}
}

// add appends a Hatamoto field and returns its index, or -1 at the field cap.
func (b *wpfBuilder) add(wf wpfField, f form.FormField) int {
	if len(b.m.Fields) >= cf7MaxFields {
		b.m.Dropped = append(b.m.Dropped, wpfDropped(wf)+" (too many fields)")
		return -1
	}
	consentWording(&f) // after the name is made, which stays the label's
	if len([]rune(f.Label)) > 200 {
		f.Label = string([]rune(f.Label)[:200])
	}
	f.ID = "f" + strconv.Itoa(len(b.m.Fields)+1)
	f.Position = len(b.m.Fields)
	b.m.Fields = append(b.m.Fields, f)
	if bool(wf.ConditionalLogic) && len(wf.Conditionals) > 0 {
		b.seen++
		b.logic = append(b.logic, wpfPendingLogic{index: len(b.m.Fields) - 1, field: wf})
	}
	return len(b.m.Fields) - 1
}

func wpfDropped(wf wpfField) string { return strings.TrimSpace(wf.Type + " " + wf.Label) }

// register records the source id of a mapped field.
func (b *wpfBuilder) register(srcID string, idx int) {
	if srcID == "" || idx < 0 {
		return
	}
	if _, dup := b.ids[srcID]; !dup {
		b.ids[srcID] = b.m.Fields[idx].ID
		b.m.FieldNames[srcID] = b.m.Fields[idx].Name
	}
}

func (b *wpfBuilder) field(wf wpfField) {
	label := firstNonEmpty(strings.TrimSpace(wf.Label), strings.TrimSpace(wf.Type+" "+string(wf.ID)))
	f := form.FormField{
		Label: label, Required: bool(wf.Required), Placeholder: wf.Placeholder,
		HelpText: stripTags(wf.Description), DefaultValue: string(wf.DefaultValue),
	}
	switch wf.Type {
	case "text", "textarea", "richtext", "email", "phone", "number", "number-slider", "url":
		f.Type = map[string]string{"richtext": form.FieldTypeTextarea, "phone": form.FieldTypePhone, "number-slider": form.FieldTypeNumber}[wf.Type]
		if f.Type == "" {
			f.Type = wf.Type
		}
		f.Validation = wpfValidation(wf)
	case "select", "radio", "checkbox", "payment-select":
		if strings.HasPrefix(wf.Type, "payment-") {
			b.m.Dropped = append(b.m.Dropped, wpfDropped(wf))
			return
		}
		f.Type = wf.Type
		keys := map[string]string{}
		for _, c := range wf.Choices {
			v := firstNonEmpty(string(c.Value), string(c.Label))
			f.Options = append(f.Options, form.FieldOption{Label: string(c.Label), Value: v})
			keys[c.Key] = v
		}
		b.choices[string(wf.ID)] = keys
		loneChoice(&f, strings.TrimSpace(wf.Label) != "")
	case "gdpr-checkbox":
		f.Type = form.FieldTypeConsent
		f.Text = label
		if len(wf.Choices) > 0 {
			f.Text = firstNonEmpty(string(wf.Choices[0].Label), label)
		}
		f.DefaultValue, f.Placeholder = "", ""
	case "hidden":
		f.Type = form.FieldTypeHidden
		f.Hidden = &form.HiddenSpec{Source: "static", Value: string(wf.DefaultValue)}
		f.DefaultValue, f.Required = "", false
	case "date-time":
		if wf.Format != "date" {
			b.m.Dropped = append(b.m.Dropped, wpfDropped(wf))
			return
		}
		f.Type = form.FieldTypeDate
	case "file-upload":
		f.Type = form.FieldTypeFile
		f.Validation = &form.FieldValidation{Accept: cf7Accept(strings.NewReplacer(",", "|", " ", "").Replace(wf.Extensions))}
		if mb := cf7Int(string(wf.MaxSize)); mb != nil && *mb > 0 {
			mb2 := min(*mb, form.MaxFileUploadMB)
			f.Validation.MaxMB = &mb2
		}
	case "divider":
		text := strings.TrimSpace(wf.Label)
		if text == "" {
			return
		}
		b.add(wf, form.FormField{Type: form.FieldTypeHeading, Label: text, Text: text})
		return
	case "html", "content":
		text := stripTags(firstNonEmpty(wf.Code, wf.Content))
		if text == "" {
			return
		}
		b.add(wf, form.FormField{Type: form.FieldTypeParagraph, Label: "Text", Text: text})
		return
	case "name":
		b.name(wf, f)
		return
	case "captcha", "hcaptcha", "turnstile", "recaptcha":
		markCaptcha(&b.m)
		return
	case "pagebreak":
		b.m.Dropped = append(b.m.Dropped, "multi-page")
		return
	default: // payment-*, credit-card, address, rating, password, layout ...
		b.m.Dropped = append(b.m.Dropped, wpfDropped(wf))
		return
	}
	f.Name = uniqueFieldName(f.Label, b.taken)
	if idx := b.add(wf, f); idx >= 0 {
		b.register(string(wf.ID), idx)
	} else {
		delete(b.taken, f.Name)
	}
}

// name maps a name field to one text field per part of its format.
func (b *wpfBuilder) name(wf wpfField, base form.FormField) {
	parts := []string{"Name"}
	switch wf.Format {
	case "first-last":
		parts = []string{"First name", "Last name"}
	case "first-middle-last":
		parts = []string{"First name", "Middle name", "Last name"}
	}
	first := -1
	for _, p := range parts {
		f := base
		f.Type = form.FieldTypeText
		if len(parts) > 1 {
			f.Label = p
		}
		f.Name = uniqueFieldName(f.Label, b.taken)
		idx := b.add(wf, f)
		if idx < 0 {
			delete(b.taken, f.Name)
			return
		}
		if first < 0 {
			first = idx
		}
	}
	b.register(string(wf.ID), first)
}

func wpfValidation(wf wpfField) *form.FieldValidation {
	v := &form.FieldValidation{}
	if bool(wf.LimitEnabled) && (wf.LimitMode == "" || wf.LimitMode == "characters") {
		v.MaxLength = cf7Int(string(wf.LimitCount))
	}
	if wf.Type == "number-slider" {
		v.Min, v.Max = cf7Int(string(wf.Min)), cf7Int(string(wf.Max))
	}
	if v.MaxLength == nil && v.Min == nil && v.Max == nil {
		return nil
	}
	return v
}

// tokens rewrites {field_id="3"} smart tags to {{name}}; other tags are removed.
func (b *wpfBuilder) tokens(s string) (string, []string) {
	return rewriteTokens(s, gfMergeTagRe(), func(tok string) (string, bool) {
		sub := wpfFieldTagRe().FindStringSubmatch(tok)
		if sub == nil {
			return "", false
		}
		name, ok := b.m.FieldNames[sub[1]]
		return name, ok
	})
}

// notification takes the first notification that mails the site owner.
func (b *wpfBuilder) notification(s wpfSettings) {
	if s.NotificationEnable != nil && !bool(*s.NotificationEnable) {
		b.note("notifications are off in the source: they go to the site admin")
		return
	}
	var primary *wpfNotification
	var n notification
	extra := 0
	for i := range s.Notifications {
		c := &s.Notifications[i]
		cand := notification{}
		for _, part := range strings.Split(c.Email, ",") {
			part = oneLine(part)
			switch {
			case strings.EqualFold(part, "{admin_email}"):
				cand.ToAdmin = true
			case strings.Contains(part, "@") && !strings.Contains(part, "{"):
				cand.To = append(cand.To, part)
			}
		}
		if primary == nil && (cand.ToAdmin || len(cand.To) > 0) {
			primary, n = c, cand
		} else {
			extra++
		}
	}
	if primary == nil {
		if extra > 0 {
			b.m.Notes = append(b.m.Notes, strconv.Itoa(extra)+" notifications not carried")
		}
		return
	}
	n.Extra = extra
	subject, removed := b.tokens(primary.Subject)
	n.Subject = subject
	if len(removed) > 0 {
		b.m.Notes = append(b.m.Notes, "subject tags not carried: "+strings.Join(removed, " "))
	}
	if name, _ := b.tokens(strings.TrimSpace(primary.ReplyTo)); strings.HasPrefix(name, "{{") && strings.HasSuffix(name, "}}") {
		if field := strings.TrimSuffix(strings.TrimPrefix(name, "{{"), "}}"); b.m.fieldType(field) == form.FieldTypeEmail {
			n.ReplyToField = field
		}
	}
	if msg := strings.TrimSpace(primary.Message); msg != "" && !strings.EqualFold(msg, "{all_fields}") {
		b.note("custom mail body not carried: notifications list every field")
	}
	applyNotification(&b.m, n)
}

// confirmation takes the first confirmation.
func (b *wpfBuilder) confirmation(s wpfSettings) {
	if len(s.Confirmations) == 0 {
		return
	}
	if len(s.Confirmations) > 1 {
		b.m.Notes = append(b.m.Notes, strconv.Itoa(len(s.Confirmations)-1)+" more confirmations not carried")
	}
	c := s.Confirmations[0]
	switch c.Type {
	case "redirect":
		if strings.Contains(c.Redirect, "{") {
			b.note("redirect with smart tags not carried")
			return
		}
		applyConfirmation(&b.m, "", c.Redirect)
	case "page":
		if p := string(c.Page); numericIDRe().MatchString(p) {
			b.m.RedirectPage = p
			return
		}
		b.note("page confirmation not carried")
	default:
		msg, _ := rewriteTokens(c.Message, gfMergeTagRe(), func(string) (string, bool) { return "", false })
		applyConfirmation(&b.m, msg, "")
	}
}

// wpformsSourceForm wraps a WPForms form read via the given source.
func wpformsSourceForm(f wpfForm, via string) SourceForm {
	return SourceForm{Plugin: PluginWPForms, Via: via, ID: string(f.ID), Title: strings.TrimSpace(f.Settings.FormTitle), Mapped: MapWPForms(f)}
}

// wpfSniff trims a BOM and space and checks the value is an object or array.
func wpfSniff(b []byte, what string) ([]byte, error) {
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	if len(b) == 0 || b[0] != '{' && b[0] != '[' {
		return nil, fmt.Errorf("%w: not a %s export", ErrFormFile, what)
	}
	return b, nil
}

// ParseWPFormsExport reads a WPForms export file: an array of form objects,
// an object of forms keyed by id, or one form object. The file is data only;
// nothing in it is executed. The size cap is the caller's.
func ParseWPFormsExport(r io.Reader) ([]SourceForm, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read the WPForms export: %w", err)
	}
	b, err := wpfSniff(raw, "WPForms")
	if err != nil {
		return nil, err
	}
	var list jsonList[wpfForm]
	_ = list.UnmarshalJSON(b)
	var forms []wpfForm
	for _, f := range list {
		if f.valid() {
			forms = append(forms, f)
		}
	}
	if len(forms) == 0 && b[0] == '{' {
		var f wpfForm
		if jsonx.Unmarshal(b, &f, jsonx.StoredLoose) == nil && f.valid() {
			forms = append(forms, f)
		}
	}
	if len(forms) == 0 {
		return nil, fmt.Errorf("%w: no WPForms forms found", ErrFormFile)
	}
	var out []SourceForm
	for i, f := range forms {
		if i >= maxExportForms {
			break
		}
		if f.ID == "" {
			f.ID = jsonNumberOrString(strconv.Itoa(i + 1))
		}
		out = append(out, wpformsSourceForm(f, ViaExport))
	}
	return out, nil
}

// wpformsFromJSON reads the JSON of one form, as the post_content of a
// wpforms post (REST or WXR) holds it.
func wpformsFromJSON(b []byte, via string) (SourceForm, error) {
	var f wpfForm
	if err := jsonx.Unmarshal(bytes.TrimSpace(b), &f, jsonx.StoredLoose); err != nil || !f.valid() {
		return SourceForm{}, fmt.Errorf("%w: not a WPForms form", ErrFormFile)
	}
	return wpformsSourceForm(f, via), nil
}
