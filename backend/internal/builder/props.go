package builder

import (
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Component props. A block declares them in its own doc (Doc.Props); a node of
// that block binds one of its props to a definition with b[key] = "prop.<k>";
// each ref node carries the values of one use in p.props.
const (
	PropText   = "text"
	PropLink   = "link"
	PropImage  = "image"
	PropToggle = "toggle"

	// MaxPropDefs caps the definitions of one doc (and the values of one ref).
	MaxPropDefs  = 32
	maxPropLabel = 80
)

// PropDef declares one component prop. The default is the literal on the bound
// node, so a definition stores none.
type PropDef struct {
	Key   string `json:"key"`
	Type  string `json:"type"`
	Label string `json:"label"`
}

var propKeyRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`) })

// ValidPropKey reports whether k is usable as a prop key.
func ValidPropKey(k string) bool { return propKeyRe().MatchString(k) }

// validatePropDefs checks the definitions of one doc.
func validatePropDefs(defs []PropDef) error {
	if len(defs) > MaxPropDefs {
		return invalid("more than %d definitions", MaxPropDefs)
	}
	seen := map[string]bool{}
	for _, d := range defs {
		if !ValidPropKey(d.Key) {
			return invalid("bad key %q", d.Key)
		}
		if seen[d.Key] {
			return invalid("duplicate key %q", d.Key)
		}
		seen[d.Key] = true
		switch d.Type {
		case PropText, PropLink, PropImage, PropToggle:
		default:
			return invalid("%s: unknown type %q", d.Key, d.Type)
		}
		label := strings.TrimSpace(d.Label)
		if label == "" || utf8.RuneCountInString(label) > maxPropLabel {
			return invalid("%s: label must be 1 to %d characters", d.Key, maxPropLabel)
		}
		if strings.IndexFunc(label, unicode.IsControl) >= 0 {
			return invalid("%s: label has control characters", d.Key)
		}
	}
	return nil
}

// defClass maps a definition type to the bind class its values fit.
func defClass(t string) string {
	switch t {
	case PropLink:
		return BindURL
	case PropImage:
		return BindImage
	case PropToggle:
		return PropToggle
	}
	return BindText
}

// propTypes indexes defs by key, or returns nil when there are none.
func propTypes(defs []PropDef) map[string]string {
	if len(defs) == 0 {
		return nil
	}
	m := make(map[string]string, len(defs))
	for _, d := range defs {
		m[d.Key] = d.Type
	}
	return m
}
