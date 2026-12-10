package platformimport

import (
	"encoding/json/jsontext"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

// SchemaProp is a top-level property of a content type and its JSON type.
type SchemaProp struct{ Name, Type string }

// SchemaProps lists the top-level properties of a JSON Schema document, sorted
// by name. Type is the "type" keyword, the first entry other than "null" of a
// type array, or "" when the schema names none.
func SchemaProps(schema jsontext.Value) []SchemaProp {
	var doc struct {
		Properties map[string]struct {
			Type any `json:"type"`
		} `json:"properties"`
	}
	if err := jsonx.Unmarshal(schema, &doc, jsonx.StoredLoose); err != nil {
		return nil
	}
	out := make([]SchemaProp, 0, len(doc.Properties))
	for name, p := range doc.Properties {
		sp := SchemaProp{Name: name}
		switch t := p.Type.(type) {
		case string:
			sp.Type = t
		case []any:
			for _, v := range t {
				if s, ok := v.(string); ok && s != "null" {
					sp.Type = s
					break
				}
			}
		}
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// feedLabel is the display label of a feed field key.
func feedLabel(key string) string {
	for _, f := range FeedFields {
		if f.Key == key {
			return f.Label
		}
	}
	return key
}

// coerce turns a raw feed value into the JSON type of the target property.
func coerce(key, raw, typ string) (any, error) {
	raw = strings.TrimSpace(raw)
	switch typ {
	case "", "string":
		return raw, nil
	case "integer":
		n, err := wholeNumber(key, raw)
		if err != nil {
			return nil, err
		}
		return n, nil
	case "number":
		if n, err := wholeNumber(key, raw); err == nil {
			return n, nil
		}
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a number", raw)
		}
		return f, nil
	case "boolean":
		switch strings.ToLower(raw) {
		case "yes", "true", "explicit":
			return true, nil
		case "no", "false", "clean":
			return false, nil
		}
		return nil, fmt.Errorf("%q is not yes or no", raw)
	}
	return nil, fmt.Errorf("cannot go into a %s attribute", typ)
}

// wholeNumber reads digits; a duration may also be HH:MM:SS or MM:SS (seconds).
func wholeNumber(key, raw string) (int, error) {
	if key == FieldDuration && strings.Contains(raw, ":") {
		parts := strings.Split(raw, ":")
		if len(parts) > 3 {
			return 0, fmt.Errorf("%q is not a duration", raw)
		}
		total := 0
		for _, part := range parts {
			n, err := strconv.Atoi(part)
			if err != nil || n < 0 {
				return 0, fmt.Errorf("%q is not a duration", raw)
			}
			total = total*60 + n
		}
		return total, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%q is not a whole number", raw)
	}
	return n, nil
}
