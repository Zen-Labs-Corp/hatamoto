package entity

import (
	"encoding/json/jsontext"
	"slices"
	"strings"
)

// ChangeKind names one way a field differs between two versions of a schema.
type ChangeKind string

const (
	ChangeRemoved       ChangeKind = "removed"
	ChangeRenamed       ChangeKind = "renamed"
	ChangeRetyped       ChangeKind = "retyped"
	ChangeRequired      ChangeKind = "required"
	ChangeAddedRequired ChangeKind = "added_required"
	ChangeAdded         ChangeKind = "added"
	ChangeOptional      ChangeKind = "optional"
	ChangeEnum          ChangeKind = "enum"
)

// FieldChange is one difference between two schemas. Field is the name in
// the old schema (the new name for an added field); To is the new name of a
// renamed field.
type FieldChange struct {
	Field    string     `json:"field"`
	To       string     `json:"to,omitempty"`
	Kind     ChangeKind `json:"kind"`
	FromType string     `json:"from_type,omitempty"`
	ToType   string     `json:"to_type,omitempty"`
	Breaking bool       `json:"breaking"`
}

// DiffSchemas compares the top-level fields of two schemas. renames maps an
// old field name to its new name; an entry counts only when the old name is
// gone and the new name is not in the old schema. The result is sorted by
// Field.
func DiffSchemas(was, now jsontext.Value, renames map[string]string) ([]FieldChange, error) {
	ws, err := SchemaShape(was)
	if err != nil {
		return nil, err
	}
	ns, err := SchemaShape(now)
	if err != nil {
		return nil, err
	}
	old := shapeIndex(ws)
	cur := shapeIndex(ns)
	var out []FieldChange
	renamedTo := map[string]bool{}
	for _, w := range ws {
		if n, ok := cur[w.Name]; ok {
			out = append(out, diffField(w, n)...)
			continue
		}
		to := renames[w.Name]
		_, inOld := old[to]
		n, inNow := cur[to]
		if to != "" && !inOld && inNow {
			renamedTo[to] = true
			out = append(out, FieldChange{Field: w.Name, To: to, Kind: ChangeRenamed, FromType: w.TypeLabel(), ToType: n.TypeLabel(), Breaking: true})
			continue
		}
		out = append(out, FieldChange{Field: w.Name, Kind: ChangeRemoved, FromType: w.TypeLabel(), Breaking: true})
	}
	for _, n := range ns {
		if _, ok := old[n.Name]; ok || renamedTo[n.Name] {
			continue
		}
		kind := ChangeAdded
		if n.Required {
			kind = ChangeAddedRequired
		}
		out = append(out, FieldChange{Field: n.Name, Kind: kind, ToType: n.TypeLabel(), Breaking: n.Required})
	}
	slices.SortStableFunc(out, func(a, b FieldChange) int { return strings.Compare(a.Field, b.Field) })
	return out, nil
}

func shapeIndex(s []FieldShape) map[string]FieldShape {
	m := make(map[string]FieldShape, len(s))
	for _, f := range s {
		m[f.Name] = f
	}
	return m
}

// diffField reports the changes between two shapes of the same field.
func diffField(w, n FieldShape) []FieldChange {
	var out []FieldChange
	if w.Type != n.Type || w.Format != n.Format || w.Items != n.Items || w.Ref != n.Ref || w.Widget != n.Widget {
		out = append(out, FieldChange{Field: w.Name, Kind: ChangeRetyped, FromType: w.TypeLabel(), ToType: n.TypeLabel(), Breaking: true})
	}
	switch {
	case !w.Required && n.Required:
		out = append(out, FieldChange{Field: w.Name, Kind: ChangeRequired, FromType: w.TypeLabel(), ToType: n.TypeLabel(), Breaking: true})
	case w.Required && !n.Required:
		out = append(out, FieldChange{Field: w.Name, Kind: ChangeOptional, FromType: w.TypeLabel(), ToType: n.TypeLabel()})
	}
	if !slices.Equal(w.Enum, n.Enum) {
		out = append(out, FieldChange{Field: w.Name, Kind: ChangeEnum, FromType: w.TypeLabel(), ToType: n.TypeLabel()})
	}
	return out
}

// BreakingChanges reports whether any change in cs is breaking.
func BreakingChanges(cs []FieldChange) bool {
	return slices.ContainsFunc(cs, func(c FieldChange) bool { return c.Breaking })
}
