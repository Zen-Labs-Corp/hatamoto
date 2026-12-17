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

// ApplyProps substitutes the values of one use into ns IN PLACE: ns must be a
// copy the caller owns (PrefixIDs, FreshIDs, CopyWithProps). Every
// b[key] = "prop.<k>" is removed. When k is declared in defs and vals[k] has the
// definition's type (a string for text, link and image, a bool for toggle),
// p[key] takes the value; otherwise the literal p[key] stays, which is the
// default. A toggle sets or clears p.hidden (on = shown). A prop-bound text
// drops p.html: a bound text wins over inline html. vals is the ref's
// p.props as decoded; any other shape is ignored.
func ApplyProps(ns []*Node, defs []PropDef, vals any) {
	m, _ := vals.(map[string]any)
	types := propTypes(defs)
	var walk func(ns []*Node)
	walk = func(ns []*Node) {
		for _, n := range ns {
			if n == nil {
				continue
			}
			applyNodeProps(n, types, m)
			walk(n.C)
		}
	}
	walk(ns)
}

func applyNodeProps(n *Node, types map[string]string, vals map[string]any) {
	for key, src := range n.B {
		pk, ok := strings.CutPrefix(src, PropBindPrefix)
		if !ok {
			continue
		}
		delete(n.B, key)
		if key == "text" {
			delete(n.P, "html")
		}
		typ, declared := types[pk]
		if !declared {
			continue
		}
		switch v := vals[pk].(type) {
		case string:
			if typ != PropToggle {
				setP(n, key, v)
			}
		case bool:
			if typ != PropToggle || key != "hidden" {
				continue
			}
			if v {
				delete(n.P, "hidden")
			} else {
				setP(n, "hidden", true)
			}
		}
	}
	if len(n.B) == 0 {
		n.B = nil
	}
	if len(n.P) == 0 {
		n.P = nil
	}
}

func setP(n *Node, key string, v any) {
	if n.P == nil {
		n.P = map[string]any{}
	}
	n.P[key] = v
}

// CopyWithProps returns a deep copy of ns with the values of one use applied.
// ns is left untouched.
func CopyWithProps(ns []*Node, defs []PropDef, vals any) []*Node {
	out := mapIDs(ns, func(id string) string { return id })
	ApplyProps(out, defs, vals)
	return out
}

// PropDefaults returns the default of each definition of d: the literal of the
// first node, in document order, bound to it (p[key] for text, link and image,
// "" when unset; !p.hidden for a toggle, true when no node binds it).
func PropDefaults(d *Doc) map[string]any {
	out := make(map[string]any, len(d.Props))
	for _, def := range d.Props {
		if def.Type == PropToggle {
			out[def.Key] = true
		} else {
			out[def.Key] = ""
		}
	}
	found := map[string]bool{}
	var walk func(ns []*Node)
	walk = func(ns []*Node) {
		for _, n := range ns {
			if n == nil {
				continue
			}
			for _, key := range sortedKeys(n.B) {
				pk, ok := strings.CutPrefix(n.B[key], PropBindPrefix)
				if !ok || found[pk] {
					continue
				}
				if _, declared := out[pk]; !declared {
					continue
				}
				found[pk] = true
				if key == "hidden" {
					out[pk] = n.P["hidden"] != true
				} else if s, ok := n.P[key].(string); ok {
					out[pk] = s
				}
			}
			walk(n.C)
		}
	}
	walk(d.Nodes)
	return out
}

// DropPropBinds removes every prop.* binding from ns in place; the literals
// stay.
func DropPropBinds(ns []*Node) {
	for _, n := range ns {
		if n == nil {
			continue
		}
		for key, src := range n.B {
			if strings.HasPrefix(src, PropBindPrefix) {
				delete(n.B, key)
			}
		}
		if len(n.B) == 0 {
			n.B = nil
		}
		DropPropBinds(n.C)
	}
}
