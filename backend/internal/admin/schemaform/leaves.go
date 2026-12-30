package schemaform

import (
	"encoding/json/jsontext"
	"regexp"
)

// maxLeafDepth is the most path segments a fact field may have.
const maxLeafDepth = 4

// leafSegmentRe is the shape of one path segment; it mirrors the fact field
// grammar the render side accepts, so every listed path is a valid fact field.
var leafSegmentRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Leaf is one scalar field of an entry a fact may show: its dotted path, the
// label path ("Hours › Friday") and the JSON type.
type Leaf struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Type  string `json:"type"`
}

// ScalarLeaves lists the scalar leaves of a schema in form order, recursing
// into objects up to four segments. Arrays, richtext/html/code/image kinds,
// writeOnly and x-entity-schema properties are skipped. It returns nil when the
// schema does not parse.
func ScalarLeaves(raw jsontext.Value) []Leaf {
	n, err := ParseSchema(raw)
	if err != nil || n == nil {
		return nil
	}
	return appendLeaves(nil, n, "", "", 1)
}

// appendLeaves adds the leaves under object node n to out; prefix and labels
// are the path and label path of n itself, depth is the segment count a child
// of n would have.
func appendLeaves(out []Leaf, n *Node, prefix, labels string, depth int) []Leaf {
	if depth > maxLeafDepth {
		return out
	}
	for _, p := range groupedProps(n.Props) {
		c := p.Node
		if !leafSegmentRe.MatchString(p.Name) || c.WriteOnly || c.XEntitySchema != "" {
			continue
		}
		path, label := p.Name, c.label(p.Name)
		if prefix != "" {
			path, label = prefix+"."+path, labels+" › "+label
		}
		switch fieldKind(c) {
		case "object":
			out = appendLeaves(out, c, path, label, depth+1)
		case "text", "link":
			typ := c.Type
			if typ == "" {
				typ = "string"
			}
			switch typ {
			case "string", "number", "integer", "boolean":
				out = append(out, Leaf{Path: path, Label: label, Type: typ})
			}
		}
	}
	return out
}
