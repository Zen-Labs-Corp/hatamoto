package refindex

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

type node struct {
	Properties map[string]*node `json:"properties"`
	Items      *node            `json:"items"`
	Ref        string           `json:"x-entity-schema"`
}

// Walk returns every reference value of value under schema, in a stable order
// (property names sorted). A node is a reference field when it, or its items,
// declares x-entity-schema; its value may be a string or an array of strings,
// anything else is skipped. Object nodes recurse into their properties, array
// nodes recurse per element. Invalid JSON gives nil, never an error.
func Walk(schema, value jsontext.Value) []Ref {
	var root node
	if jsonx.Unmarshal(schema, &root, jsonx.StoredLoose) != nil {
		return nil
	}
	var v any
	if jsonx.Unmarshal(value, &v, jsonx.StoredLoose) != nil {
		return nil
	}
	var out []Ref
	walk(&root, v, "", &out)
	return out
}

func walk(n *node, v any, path string, out *[]Ref) {
	if n == nil || v == nil || len(*out) >= MaxRefsPerUser {
		return
	}
	if n.Ref != "" || (n.Items != nil && n.Items.Ref != "") {
		collect(v, path, out)
		return
	}
	switch t := v.(type) {
	case map[string]any:
		names := make([]string, 0, len(n.Properties))
		for name := range n.Properties {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			child, ok := t[name]
			if !ok {
				continue
			}
			p := name
			if path != "" {
				p = path + "." + name
			}
			walk(n.Properties[name], child, p, out)
		}
	case []any:
		for i, e := range t {
			walk(n.Items, e, fmt.Sprintf("%s[%d]", path, i), out)
		}
	}
}

// collect appends the distinct, non-blank strings of v at path.
func collect(v any, path string, out *[]Ref) {
	var raw []any
	switch t := v.(type) {
	case []any:
		raw = t
	default:
		raw = []any{t}
	}
	seen := map[string]bool{}
	for _, e := range raw {
		s, ok := e.(string)
		s = strings.TrimSpace(s)
		if !ok || s == "" || seen[s] {
			continue
		}
		seen[s] = true
		if len(*out) >= MaxRefsPerUser {
			return
		}
		*out = append(*out, Ref{Path: path, Value: s})
	}
}
