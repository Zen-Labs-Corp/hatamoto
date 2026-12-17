package entity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

// FieldShape is the part of one top-level property that other code can
// depend on: its name, type and whether it is required. Titles,
// descriptions, defaults and ordering are left out on purpose.
type FieldShape struct {
	Name     string
	Type     string
	Format   string
	Items    string
	Ref      string // x-entity-schema: the entity type a reference points at
	Widget   string // x-hm-field, plus "media" for x-media: how the admin edits it
	Required bool
	Enum     []string
}

// TypeLabel is the type as shown in messages: the JSON type plus "/format"
// when one is set.
func (f FieldShape) TypeLabel() string {
	l := f.Type
	if f.Format != "" {
		l += "/" + f.Format
	}
	if f.Ref != "" {
		l += "<ref:" + f.Ref + ">"
	}
	if f.Widget != "" {
		l += "[" + f.Widget + "]"
	}
	return l
}

type shapeProp struct {
	Type   jsontext.Value   `json:"type"`
	Format string           `json:"format"`
	Items  *shapeItems      `json:"items"`
	Enum   []jsontext.Value `json:"enum"`
	Ref    string           `json:"x-entity-schema"`
	Widget string           `json:"x-hm-field"`
	Media  bool             `json:"x-media"`
}

type shapeItems struct {
	Type jsontext.Value `json:"type"`
	Ref  string         `json:"x-entity-schema"`
}

// schemaTypeName turns a JSON Schema "type" member (a string or an array of
// strings) into one comparable string.
func schemaTypeName(raw jsontext.Value) string {
	if len(raw) == 0 {
		return ""
	}
	var one string
	if jsonx.Unmarshal(raw, &one, jsonx.Stored) == nil {
		return one
	}
	var many []string
	if jsonx.Unmarshal(raw, &many, jsonx.Stored) == nil {
		slices.Sort(many)
		return strings.Join(many, "|")
	}
	return ""
}

// SchemaShape reads the top-level properties of a schema into field shapes
// sorted by name. Nested properties are not part of the shape.
func SchemaShape(raw jsontext.Value) ([]FieldShape, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var doc struct {
		Properties map[string]shapeProp `json:"properties"`
		Required   []string             `json:"required"`
	}
	if err := jsonx.Unmarshal(raw, &doc, jsonx.Stored); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidSchema, err)
	}
	out := make([]FieldShape, 0, len(doc.Properties))
	for name, p := range doc.Properties {
		f := FieldShape{
			Name:     name,
			Type:     schemaTypeName(p.Type),
			Format:   p.Format,
			Ref:      p.Ref,
			Widget:   p.Widget,
			Required: slices.Contains(doc.Required, name),
		}
		if p.Items != nil {
			f.Items = schemaTypeName(p.Items.Type)
			if f.Ref == "" {
				f.Ref = p.Items.Ref
			}
		}
		if p.Media {
			f.Widget = strings.TrimPrefix(f.Widget+"+media", "+")
		}
		for _, e := range p.Enum {
			c := slices.Clone(e)
			if err := c.Canonicalize(); err != nil {
				return nil, fmt.Errorf("%w: enum of %s: %v", ErrInvalidSchema, name, err)
			}
			f.Enum = append(f.Enum, string(c))
		}
		slices.Sort(f.Enum)
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b FieldShape) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// SchemaHash is the hex SHA-256 over the field shapes of a schema. It does
// not change when properties are reordered or when defaults, titles,
// descriptions or settings change.
func SchemaHash(raw jsontext.Value) (string, error) {
	shape, err := SchemaShape(raw)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, f := range shape {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%t\x00%s\n", f.Name, f.Type, f.Format, f.Items, f.Ref, f.Widget, f.Required, strings.Join(f.Enum, "\x01"))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ConfirmToken is the value a caller must send to confirm a breaking change
// from the current schema to the proposed one. It covers both sides, so a
// confirmation does not carry over when either has been edited since.
func ConfirmToken(current, proposed jsontext.Value) (string, error) {
	c, err := SchemaHash(current)
	if err != nil {
		return "", err
	}
	p, err := SchemaHash(proposed)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(c + ":" + p))
	return hex.EncodeToString(sum[:]), nil
}

// SchemaFingerprint is "slug@xxxx": the slug and the first four hex digits
// of SchemaHash.
func SchemaFingerprint(slug string, raw jsontext.Value) (string, error) {
	h, err := SchemaHash(raw)
	if err != nil {
		return "", err
	}
	return slug + "@" + h[:4], nil
}
