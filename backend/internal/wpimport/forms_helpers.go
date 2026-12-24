package wpimport

import (
	"bytes"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/jsonx"
)

// maxNotifySubjectRunes is the longest notification subject the form checks accept.
const maxNotifySubjectRunes = 200

// ErrFormFile is returned for an upload that is not a supported form export.
var ErrFormFile = errors.New("not a form export file")

// jsonNumberOrString decodes ids that plugins write as 3 or "3".
type jsonNumberOrString string

// UnmarshalJSON accepts a JSON string, a number or null; anything else reads as "".
func (j *jsonNumberOrString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	var s string
	switch {
	case len(b) > 0 && b[0] == '"':
		if jsonx.Unmarshal(b, &s, jsonx.StoredLoose) != nil {
			s = ""
		}
	case len(b) > 0 && (b[0] == '-' || b[0] >= '0' && b[0] <= '9'):
		s = string(b)
	}
	*j = jsonNumberOrString(strings.TrimSpace(s))
	return nil
}

// notification is the settings of a source notification mail.
type notification struct {
	// To are explicit recipient addresses.
	To []string
	// ToAdmin is true when the mail goes to the site administrator.
	ToAdmin bool
	// Subject may hold {{name}} tokens already.
	Subject string
	// ReplyToField is the Hatamoto name of an email field to reply to.
	ReplyToField string
	// Extra counts further notifications that are not carried.
	Extra int
}

// oneLine joins lines with a space and drops CR and LF, so a value cannot
// inject mail headers.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Join(strings.Fields(strings.NewReplacer("\r", " ", "\n", " ").Replace(s)), " "))
}

// applyNotification sets NotifyEmail, NotifySubject and NotifyReplyTo and
// appends notes. With only the site admin as recipient NotifyEmail stays nil,
// which sends to the site admin address. Explicit addresses win when both are
// given, and a note says the admin is not copied.
var (
	// emptyPairRe finds the quotes or brackets a removed placeholder left empty.
	emptyPairRe = sync.OnceValue(func() *regexp.Regexp {
		return regexp.MustCompile(`"\s*"|\x{201C}\s*\x{201D}|'\s*'|\x{2018}\s*\x{2019}|\(\s*\)|\[\s*\]`)
	})
	// spaceBeforePunctRe finds the space a removed placeholder left before punctuation.
	spaceBeforePunctRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`\s+([,.;:!?])`) })
	// commaBeforeEndRe finds a comma left before the end of a sentence ("writing, !").
	commaBeforeEndRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`[,;:]+([.!?])`) })
)

// tidyRemoved cleans what removing placeholders left in a subject or a
// message: empty quotes and brackets ("[_site_title] \"[your-subject]\""
// became "\"\""), a space before punctuation ("Thanks {name}, we" became
// "Thanks , we", and "writing, !" became "writing!") and separators at
// either end. Text with no letter or digit
// left is "", so the default applies instead.
func tidyRemoved(s string) string {
	s = emptyPairRe().ReplaceAllString(s, "")
	s = spaceBeforePunctRe().ReplaceAllString(s, "$1")
	s = commaBeforeEndRe().ReplaceAllString(s, "$1")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("-\u2013\u2014|:,;\u00b7\u2022", r)
	})
	if !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return ""
	}
	return s
}

// loneChoice settles a checkbox field with one choice. When the field has a
// label of its own that the choice does not repeat ("Newsletter" over "Send me
// seasonal garden tips"), the one choice stays, so the visitor reads both.
// Otherwise the field becomes a yes/no box, labelled with the choice's words
// when the source gave the field no label.
func loneChoice(f *form.FormField, labelled bool) {
	if f.Type != form.FieldTypeCheckbox || len(f.Options) != 1 {
		return
	}
	own := strings.TrimSpace(f.Options[0].Label)
	if labelled && own != "" && !strings.EqualFold(own, strings.TrimSpace(f.Label)) {
		return
	}
	if !labelled && own != "" {
		f.Label = own
	}
	f.Options = nil
}

// consentWording makes the sentence next to a consent box the field's label:
// the label is all a visitor sees. A sentence too long for one goes under the box.
func consentWording(f *form.FormField) {
	own := strings.TrimSpace(stripTags(f.Text))
	switch {
	case f.Type != form.FieldTypeConsent || own == "":
	case utf8.RuneCountInString(own) <= maxFormLabel:
		f.Label = own
	case f.HelpText == "":
		f.HelpText = own
	}
}

// maxFormLabel is the longest field label, in characters.
const maxFormLabel = 200

func applyNotification(m *MappedForm, n notification) {
	var to []string
	for _, a := range n.To {
		if a = oneLine(a); a != "" && !strings.ContainsAny(a, " ,") {
			to = append(to, a)
		}
	}
	if len(to) > 0 {
		joined := strings.Join(to, ",")
		m.Settings.NotifyEmail = &joined
		if n.ToAdmin {
			m.Notes = append(m.Notes, "the site admin address is not added to notifications")
		}
	}
	if sub := tidyRemoved(oneLine(n.Subject)); sub != "" {
		if utf8.RuneCountInString(sub) > maxNotifySubjectRunes {
			sub = string([]rune(sub)[:maxNotifySubjectRunes])
		}
		m.Settings.NotifySubject = sub
	}
	m.Settings.NotifyReplyTo = n.ReplyToField
	if n.Extra > 0 {
		m.Notes = append(m.Notes, strconv.Itoa(n.Extra)+" more notifications not carried")
	}
}

// rewriteTokens replaces the source tokens matched by re with {{name}}.
// Tokens the name func does not know are removed and returned (distinct).
// When re has a capture group, the first group is the token passed to name.
func rewriteTokens(tpl string, re *regexp.Regexp, name func(tok string) (string, bool)) (string, []string) {
	var removed []string
	seen := map[string]bool{}
	out := re.ReplaceAllStringFunc(tpl, func(match string) string {
		tok := match
		if sub := re.FindStringSubmatch(match); len(sub) > 1 {
			tok = sub[1]
		}
		if n, ok := name(tok); ok {
			return "{{" + n + "}}"
		}
		if !seen[match] {
			seen[match] = true
			removed = append(removed, match)
		}
		return ""
	})
	return out, removed
}

// rule is one source condition. Op is normalised: is, is_not, contains,
// filled, empty or other.
type rule struct{ Field, Op, Value string }

// fieldLogic turns a single show/hide rule into a field logic. It returns
// false for several rules, an unknown operator, or a hide-when rule that has
// no inverse. ids maps a source field id to the Hatamoto field id.
func fieldLogic(show bool, rules []rule, ids map[string]string) (*form.FieldLogic, bool) {
	if len(rules) != 1 {
		return nil, false
	}
	r := rules[0]
	id, ok := ids[r.Field]
	if !ok || id == "" {
		return nil, false
	}
	op := r.Op
	if !show {
		switch op {
		case "is":
			op = "is_not"
		case "is_not":
			op = "is"
		case "filled":
			op = "empty"
		case "empty":
			op = "filled"
		default:
			return nil, false
		}
	}
	switch op {
	case "is", "is_not", "contains":
		return &form.FieldLogic{FieldID: id, Op: op, Value: r.Value}, true
	case "filled", "empty":
		return &form.FieldLogic{FieldID: id, Op: op}, true
	}
	return nil, false
}

// captchaNote is the report note of a form that had a captcha in WordPress.
// The keys cannot come across (they live in the plugin's settings, which
// neither the REST API nor an export file holds), so the owner adds them.
const captchaNote = "had a captcha: the spam check is switched on here, and it runs once captcha keys are set under Forms > Spam protection"

// markCaptcha switches on the spam check of a form that had a captcha. Without
// captcha keys on the site the form still takes submissions, unchecked, and the
// form's settings and Spam protection say that keys are missing; once they are
// set the form asks for the check, as it did in WordPress.
func markCaptcha(m *MappedForm) {
	m.Settings.EnableCaptcha = true
	if !hasString(m.Notes, captchaNote) {
		m.Notes = append(m.Notes, captchaNote)
	}
}

// applyConfirmation sets the success message (text only) and the redirect
// when it is a valid target.
func applyConfirmation(m *MappedForm, message, redirect string) {
	if msg := tidyRemoved(stripTags(message)); msg != "" {
		m.Settings.SuccessMessage = msg
	}
	if redirect = strings.TrimSpace(redirect); redirect != "" && form.ValidRedirectTarget(redirect) {
		m.Settings.SuccessRedirectURL = redirect
	}
}

// uniqueFieldName makes a form field name from a source name or label.
func uniqueFieldName(raw string, taken map[string]bool) string {
	var b strings.Builder
	for _, r := range strings.ToLower(raw) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	n := b.String()
	if n == "" || n[0] < 'a' || n[0] > 'z' {
		n = "f_" + n
	}
	if len(n) > 64 {
		n = n[:64]
	}
	base := n
	for i := 2; taken[n]; i++ {
		suffix := "_" + strconv.Itoa(i)
		n = base
		if len(n)+len(suffix) > 64 {
			n = n[:64-len(suffix)]
		}
		n += suffix
	}
	taken[n] = true
	return n
}

// validateMapped drops what the form definition checks refuse, so the rest
// of the form can still be created: logic that points nowhere, at itself or
// in a loop (counted off Rules), then the fields that stay invalid.
func validateMapped(m *MappedForm) {
	for range len(m.Fields) + 1 {
		errs := form.ValidateLogic(m.Fields)
		if len(errs) == 0 {
			break
		}
		cleared := false
		for _, e := range errs {
			for i := range m.Fields {
				if m.Fields[i].ID == e.FieldID && m.Fields[i].Logic != nil {
					m.Fields[i].Logic = nil
					m.Rules = max(m.Rules-1, 0)
					cleared = true
				}
			}
		}
		if !cleared {
			break
		}
	}
	errs := form.ValidateDefinitionStrict(m.Fields)
	if len(errs) == 0 {
		return
	}
	bad := map[string]bool{}
	for _, e := range errs {
		if e.FieldID != "" {
			bad[e.FieldID] = true
		}
	}
	kept := m.Fields[:0]
	for _, f := range m.Fields {
		if bad[f.ID] {
			m.Dropped = append(m.Dropped, strings.TrimSpace(f.Type+" "+f.Name))
			continue
		}
		f.Position = len(kept)
		kept = append(kept, f)
	}
	m.Fields = kept
}
