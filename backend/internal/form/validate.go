package form

import (
	"math"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/core/internal/i18n"
)

// maxAnswerRunes bounds an answer that sets no longest-answer check.
const maxAnswerRunes = 20000

// SubmitContext is what the server knows about a submission besides the
// posted answers. Hidden fields resolve from it, never from posted data.
type SubmitContext struct {
	PageURL   string
	Referrer  string
	Localizer i18n.Localizer // visitor's locale for messages; zero: English
}

// maxHiddenValueRunes bounds a resolved hidden value.
const maxHiddenValueRunes = 500

// ValidateSubmission validates without submit context. It is Validate with an
// empty SubmitContext.
func ValidateSubmission(fields []FormField, data map[string]any) (map[string]any, map[string]string) {
	return Validate(fields, data, SubmitContext{})
}

// Validate checks a public submission against the form's fields. It is the
// one validator behind the JSON and the urlencoded submit endpoints.
//
// Layout fields are skipped. A field hidden by its logic is never required
// and its posted value is dropped. Hidden fields store the value resolved
// from ctx. Only answers to fields the form defines are returned: unknown
// keys are ignored (never stored). Empty optional answers are dropped. The
// errors are keyed by field name; the returned data is nil when there is any
// error.
func Validate(fields []FormField, data map[string]any, ctx SubmitContext) (map[string]any, map[string]string) {
	l := ctx.Localizer.OrEnglish()
	vis := Visible(fields, data)
	clean := make(map[string]any, len(fields))
	errs := map[string]string{}
	for i := range fields {
		f := &fields[i]
		if f.IsLayout() || f.Name == "" {
			continue
		}
		if f.ID != "" && !vis[f.ID] {
			continue
		}
		if f.Type == FieldTypeHidden {
			if v := resolveHidden(f.Hidden, ctx); v != "" {
				clean[f.Name] = v
			}
			continue
		}
		val, msg := validateAnswer(l, f, data[f.Name])
		if msg == "" && f.Type == FieldTypeEmail && f.BlockFreeEmail {
			if s, ok := val.(string); ok && IsFreeEmail(s) {
				msg = l.T(idWorkEmail, i18n.A("label", fieldLabel(f)))
			}
		}
		switch {
		case msg != "":
			errs[f.Name] = msg
		case val != nil:
			clean[f.Name] = val
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return clean, nil
}

func fieldLabel(f *FormField) string {
	if f.Label == "" {
		return f.Name
	}
	return f.Label
}

// resolveHidden returns the server-side value of a hidden field ("" for none).
func resolveHidden(h *HiddenSpec, ctx SubmitContext) string {
	if h == nil {
		return ""
	}
	var v string
	switch h.Source {
	case "param":
		if u, err := url.Parse(ctx.PageURL); err == nil {
			v = u.Query().Get(h.Param)
		}
	case "page":
		v = ctx.PageURL
	case "referrer":
		v = ctx.Referrer
	case "static":
		v = h.Value
	}
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > maxHiddenValueRunes {
		v = string([]rune(v)[:maxHiddenValueRunes])
	}
	return v
}

func isEmptyAnswer(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	}
	return false
}

// validateAnswer returns the normalised answer (nil when there is none) or an
// error message for the field.
func validateAnswer(l i18n.Localizer, f *FormField, raw any) (any, string) {
	label := fieldLabel(f)
	if f.Type == FieldTypeConsent {
		return validateConsent(l, label, raw)
	}
	if f.Type == FieldTypeFile {
		return validateFile(l, f, label, raw)
	}
	// A checkbox without choices is a yes/no box: false counts as not ticked.
	if f.Type == FieldTypeCheckbox && len(f.Options) == 0 {
		return validateTickbox(l, f, label, raw)
	}
	if isEmptyAnswer(raw) {
		if f.Required {
			return nil, l.T(idRequired, i18n.A("label", label))
		}
		return nil, ""
	}
	switch f.Type {
	case FieldTypeSelect, FieldTypeRadio:
		s, ok := raw.(string)
		if !ok || !hasOption(f.Options, s) {
			return nil, l.T(idChooseOne, i18n.A("label", label))
		}
		return s, ""
	case FieldTypeCheckbox:
		list, ok := raw.([]any)
		if !ok {
			list = []any{raw}
		}
		out := make([]any, 0, len(list))
		for _, it := range list {
			s, ok := it.(string)
			if !ok || !hasOption(f.Options, s) {
				return nil, l.T(idChooseListed, i18n.A("label", label))
			}
			out = append(out, s)
		}
		return out, ""
	case FieldTypeNumber:
		return validateNumber(l, f, label, raw)
	}
	s, ok := raw.(string)
	if !ok {
		return nil, l.T(idNotText, i18n.A("label", label))
	}
	s = strings.TrimSpace(s)
	if msg := checkText(l, f, label, s); msg != "" {
		return nil, msg
	}
	return s, ""
}

// validateFile accepts only a FileRef, which the server builds from a stored
// upload. Anything a client can send in JSON or a urlencoded body (a string, a
// map) is refused, so a client can never point an answer at a stored file.
func validateFile(l i18n.Localizer, f *FormField, label string, raw any) (any, string) {
	if ref, ok := raw.(FileRef); ok && ref.ID != "" {
		return ref, ""
	}
	if isEmptyAnswer(raw) {
		if f.Required {
			return nil, ruleMessage(f, l.T(idRequired, i18n.A("label", label)))
		}
		return nil, ""
	}
	return nil, ruleMessage(f, l.T(idNotFile, i18n.A("label", label)))
}

// validateConsent is always required and stores "Yes".
func validateConsent(l i18n.Localizer, label string, raw any) (any, string) {
	switch x := raw.(type) {
	case bool:
		if x {
			return "Yes", ""
		}
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "yes", "on", "true", "1":
			return "Yes", ""
		}
	}
	return nil, l.T(idRequired, i18n.A("label", label))
}

func validateTickbox(l i18n.Localizer, f *FormField, label string, raw any) (any, string) {
	ticked := false
	switch x := raw.(type) {
	case bool:
		ticked = x
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "", "0", "false", "off", "no":
		default:
			ticked = true
		}
	case nil:
	default:
		return nil, l.T(idNotYesNo, i18n.A("label", label))
	}
	if !ticked {
		if f.Required {
			return nil, l.T(idRequired, i18n.A("label", label))
		}
		return nil, ""
	}
	return true, ""
}

func hasOption(opts []FieldOption, v string) bool {
	for _, o := range opts {
		if o.Value == v {
			return true
		}
	}
	return false
}

func validateNumber(l i18n.Localizer, f *FormField, label string, raw any) (any, string) {
	var n float64
	switch x := raw.(type) {
	case float64:
		n = x
	case string:
		var err error
		if n, err = strconv.ParseFloat(strings.TrimSpace(x), 64); err != nil {
			return nil, l.T(idNotNumber, i18n.A("label", label))
		}
	default:
		return nil, l.T(idNotNumber, i18n.A("label", label))
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return nil, l.T(idNotNumber, i18n.A("label", label))
	}
	if v := f.Validation; v != nil {
		if (v.Min != nil && n < float64(*v.Min)) || (v.Max != nil && n > float64(*v.Max)) {
			return nil, ruleMessage(f, l.T(idOutOfRange, i18n.A("label", label)))
		}
	}
	return n, ""
}

// checkText applies the type check, the length limits and the pattern.
func checkText(l i18n.Localizer, f *FormField, label, s string) string {
	n := utf8.RuneCountInString(s)
	switch f.Type {
	case FieldTypeEmail:
		if a, err := mail.ParseAddress(s); err != nil || a.Address != s || len(s) > 254 {
			return l.T(idNotEmail, i18n.A("label", label))
		}
	case FieldTypeURL:
		if u, err := url.Parse(s); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return l.T(idNotURL, i18n.A("label", label))
		}
	case FieldTypeDate:
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return l.T(idNotDate, i18n.A("label", label))
		}
	}
	v := f.Validation
	if v == nil {
		if n > maxAnswerRunes {
			return l.T(idTooLong, i18n.A("label", label))
		}
		return ""
	}
	if v.MinLength != nil && n < *v.MinLength {
		return ruleMessage(f, l.Plural(idTooShort, *v.MinLength, i18n.A("label", label)))
	}
	if (v.MaxLength != nil && n > *v.MaxLength) || (v.MaxLength == nil && n > maxAnswerRunes) {
		return ruleMessage(f, l.T(idTooLong, i18n.A("label", label)))
	}
	if v.Pattern != nil && *v.Pattern != "" {
		// Like an HTML pattern, the answer must match as a whole.
		re, err := regexp.Compile(`^(?:` + *v.Pattern + `)$`)
		if err == nil && !re.MatchString(s) {
			return ruleMessage(f, l.T(idBadFormat, i18n.A("label", label)))
		}
	}
	return ""
}

// ruleMessage is the editor's own message when set, else the default.
func ruleMessage(f *FormField, def string) string {
	if f.Validation != nil && f.Validation.Message != nil && strings.TrimSpace(*f.Validation.Message) != "" {
		return *f.Validation.Message
	}
	return def
}
