package sdk

import (
	"fmt"
	"slices"
)

// Suggest lets a run suggest edits to entries of Schema it does not own,
// limited to Fields (top-level attribute keys).
type Suggest struct {
	Schema string   `json:"schema"`
	Fields []string `json:"fields"`
}

// validateSuggests checks Run.Suggests (SDK 0.32). It is inert when no run
// declares any, so older manifests are unaffected.
func (m Manifest) validateSuggests() error {
	for _, r := range m.Runs {
		if len(r.Suggests) == 0 {
			continue
		}
		if ok, _ := Satisfies("0.31.0", m.SDK); ok {
			return fmt.Errorf("sdk: plugin %q: run %q: suggests needs SDK 0.32: declare \"sdk\": \"^0.32\"", m.Name, r.Name)
		}
		if !slices.Contains(m.Permissions, PermEntitiesRead) {
			return fmt.Errorf("sdk: plugin %q: run %q: suggests needs the %s permission", m.Name, r.Name, PermEntitiesRead)
		}
		for i, s := range r.Suggests {
			if len(s.Schema) > MaxEntitySchemaLen || !entitySchemaPattern.MatchString(s.Schema) {
				return fmt.Errorf("sdk: plugin %q: run %q: suggests schema %q: lowercase letters, digits and single dashes, starting with a letter, at most %d", m.Name, r.Name, s.Schema, MaxEntitySchemaLen)
			}
			if slices.ContainsFunc(r.Suggests[:i], func(o Suggest) bool { return o.Schema == s.Schema }) {
				return fmt.Errorf("sdk: plugin %q: run %q: suggests lists schema %q twice", m.Name, r.Name, s.Schema)
			}
			if len(s.Fields) == 0 || len(s.Fields) > MaxSuggestFields {
				return fmt.Errorf("sdk: plugin %q: run %q: suggests schema %q has %d fields, want 1..%d", m.Name, r.Name, s.Schema, len(s.Fields), MaxSuggestFields)
			}
			for j, f := range s.Fields {
				if !entityFieldPattern.MatchString(f) {
					return fmt.Errorf("sdk: plugin %q: run %q: suggests schema %q field %q: must match %s", m.Name, r.Name, s.Schema, f, entityFieldPattern)
				}
				if slices.Contains(s.Fields[:j], f) {
					return fmt.Errorf("sdk: plugin %q: run %q: suggests schema %q lists field %q twice", m.Name, r.Name, s.Schema, f)
				}
			}
		}
	}
	return nil
}
