package schemaform

import (
	"encoding/json/jsontext"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
)

// validator is built on first use: compiling its schema compiler is not free.
var validator = sync.OnceValue(entity.NewValidator)

var quoted = regexp.MustCompile(`'([^']+)'|"([^"]+)"`)

// Validate checks attrs against schema with the same validator the API uses
// and returns friendly messages keyed by dotted path, in l's language (zero is
// English). A schema or document
// failure that cannot be tied to a field lands under the "" key.
func Validate(l i18n.Localizer, schema, attrs jsontext.Value) Errors {
	res := validator().ValidateWithDetails(schema, attrs)
	if res.Valid {
		return nil
	}
	root, _ := ParseSchema(schema)
	errs := Errors{}
	add := func(path, msg string) {
		for _, m := range errs[path] {
			if m == msg {
				return
			}
		}
		errs[path] = append(errs[path], msg)
	}
	var generic []entity.ValidationError
	leafSeen := false
	for _, e := range res.Errors {
		if e.Keyword == "" {
			generic = append(generic, e)
			continue
		}
		leafSeen = true
		path := dotted(e.Path)
		if e.Keyword == "required" {
			for _, m := range quoted.FindAllStringSubmatch(e.Message, -1) {
				prop := m[1] + m[2]
				child := join(path, prop)
				add(child, friendly(l, "required", root, child, ""))
			}
			continue
		}
		add(path, friendly(l, e.Keyword, root, path, e.Message))
	}
	if !leafSeen {
		for _, e := range generic {
			add(dotted(e.Path), capitalise(e.Message))
		}
	}
	return errs
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "." + b
}

// dotted turns a JSON pointer "/faqs/2/question" into "faqs.2.question".
func dotted(ptr string) string {
	ptr = strings.TrimPrefix(ptr, "/")
	if ptr == "" {
		return ""
	}
	parts := strings.Split(ptr, "/")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
	}
	return strings.Join(parts, ".")
}

// nodeAt finds the schema node of a dotted path (indices step into items).
func nodeAt(root *Node, path string) (*Node, string) {
	n, name := root, ""
	if path == "" {
		return n, name
	}
	for _, seg := range strings.Split(path, ".") {
		if n == nil {
			return nil, name
		}
		if _, err := strconv.Atoi(seg); err == nil {
			n = n.Items
			continue
		}
		n, name = n.prop(seg), seg
	}
	return n, name
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// friendly maps a failed keyword to the admin's wording, in l's language.
func friendly(l i18n.Localizer, keyword string, root *Node, path, libMsg string) string {
	l = loc(l)
	n, name := nodeAt(root, path)
	label := name
	if n != nil {
		label = n.label(name)
	}
	// named picks the labelled sentence, or its "This field" twin when the field
	// has no label (a whole id each, so no sentence is built from fragments).
	named := func(withLabel, without string) string {
		if label == "" {
			return l.T(without)
		}
		return l.T(withLabel, i18n.A("label", label))
	}
	num := func(f *float64) string { return strconv.FormatFloat(*f, 'f', -1, 64) }
	switch keyword {
	case "required":
		return named(msgSfErrRequiredNamed, msgSfErrRequired)
	case "minLength":
		if n != nil && n.MinLength != nil {
			return l.Plural(msgSfErrMinLength, *n.MinLength)
		}
	case "maxLength":
		if n != nil && n.MaxLength != nil {
			return l.Plural(msgSfErrMaxLength, *n.MaxLength)
		}
	case "pattern":
		return named(msgSfErrPatternNamed, msgSfErrPattern)
	case "format":
		switch {
		case n != nil && n.Format == "email":
			return l.T(msgSfErrEmail)
		case n != nil && (n.Format == "uri" || n.Format == "url"):
			return l.T(msgSfErrURL)
		case n != nil && strings.HasPrefix(n.Format, "date"):
			return l.T(msgSfErrDate)
		case n != nil && n.Format == "time":
			return l.T(msgSfErrTime)
		}
	case "minimum", "exclusiveMinimum":
		if n != nil && n.Minimum != nil {
			return l.T(msgSfErrMinNumber, i18n.A("min", num(n.Minimum)))
		}
	case "maximum", "exclusiveMaximum":
		if n != nil && n.Maximum != nil {
			return l.T(msgSfErrMaxNumber, i18n.A("max", num(n.Maximum)))
		}
	case "enum":
		return l.T(msgSfErrChooseOption)
	case "type":
		if n != nil {
			switch n.Type {
			case "integer":
				return l.T(msgSfErrWholeNumber)
			case "number":
				return l.T(msgSfErrNumber)
			case "boolean":
				return l.T(msgSfErrYesNo)
			case "array":
				return l.T(msgSfErrList)
			case "object":
				return l.T(msgSfErrObject)
			}
		}
		return l.T(msgSfErrValidValue)
	case "minItems":
		if n != nil && n.MinItems != nil {
			return l.Plural(msgSfErrMinItems, *n.MinItems)
		}
	case "maxItems":
		if n != nil && n.MaxItems != nil {
			return l.Plural(msgSfErrMaxItems, *n.MaxItems)
		}
	}
	if libMsg == "" {
		return named(msgSfErrInvalidNamed, msgSfErrInvalid)
	}
	return capitalise(libMsg) // library text: pass-through
}
