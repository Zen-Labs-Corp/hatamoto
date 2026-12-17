package schemaimpact

import (
	"context"
	"encoding/json/jsontext"
	"io/fs"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/plugmanifest"
	"hatamoto.dev/sdk"
)

// PluginUse is an installed plugin that depends on a content type.
type PluginUse struct {
	Name string `json:"name"`
	// Via is "uses_types" (the manifest declares the type and a fingerprint)
	// or "entity_schema" (the plugin writes the type).
	Via string `json:"via"`
	// Declared is the fingerprint the plugin was built against (uses_types).
	Declared       string `json:"declared,omitempty"`
	MatchesCurrent bool   `json:"matches_current,omitempty"`
	// Fields are the entity_fields the change touches (entity_schema).
	Fields []string `json:"fields,omitempty"`
}

// TemplateUse is a template line that reads a field of the type.
type TemplateUse struct {
	Package string `json:"package"`
	Kind    string `json:"kind"`
	Active  bool   `json:"active"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Field   string `json:"field"`
	// Certain is false for a reference in a layout that is not tied to the
	// type: the template may be reading another type's field of that name.
	Certain bool `json:"certain"`
}

// Report is what a content type's current or proposed shape touches.
type Report struct {
	Type        string               `json:"type"`
	Fingerprint string               `json:"fingerprint"`
	Proposed    string               `json:"proposed,omitempty"`
	Confirm     string               `json:"confirm,omitempty"`
	Breaking    bool                 `json:"breaking"`
	Changes     []entity.FieldChange `json:"changes"`
	Plugins     []PluginUse          `json:"plugins"`
	Templates   []TemplateUse        `json:"templates"`
	// Unchecked names the packages whose templates could not be scanned, so
	// an empty Templates list does not mean nothing uses the type.
	Unchecked []string `json:"unchecked,omitempty"`
}

// Package is one installed package as the analyzer sees it. Refs is filled
// from Open by the Analyzer; Build only reads it.
type Package struct {
	Kind     string // "theme" or "plugin"
	Name     string
	SHA      string
	Active   bool
	Manifest jsontext.Value
	Open     func(context.Context) (fs.FS, error)
	Refs     []Ref
	// Unchecked is set when the package could not be opened or scanned.
	Unchecked bool
}

// Build computes the report for a type. proposed is the schema about to be
// saved; without it the report lists current dependents only. renames maps old
// field names to new ones. Build does no I/O.
func Build(cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string, pkgs []Package) (*Report, error) {
	fp, err := entity.SchemaFingerprint(cur.Slug, cur.Schema)
	if err != nil {
		return nil, err
	}
	rep := &Report{Type: cur.Slug, Fingerprint: fp, Changes: []entity.FieldChange{}, Plugins: []PluginUse{}, Templates: []TemplateUse{}}
	changed := map[string]bool{}  // fields a template could still read that changed
	breaking := map[string]bool{} // subset that breaks
	var required []string         // fields that are newly required
	if len(proposed) > 0 {
		rep.Changes, err = entity.DiffSchemas(cur.Schema, proposed, renames)
		if err != nil {
			return nil, err
		}
		if rep.Proposed, err = entity.SchemaFingerprint(cur.Slug, proposed); err != nil {
			return nil, err
		}
		if rep.Confirm, err = entity.ConfirmToken(cur.Schema, proposed); err != nil {
			return nil, err
		}
		rep.Breaking = entity.BreakingChanges(rep.Changes)
		for _, c := range rep.Changes {
			if c.Kind == entity.ChangeAddedRequired || c.Kind == entity.ChangeRequired {
				required = append(required, c.Field)
			}
			if c.Kind == entity.ChangeAdded || c.Kind == entity.ChangeAddedRequired {
				continue
			}
			changed[c.Field] = true
			if c.Breaking {
				breaking[c.Field] = true
			}
		}
	}
	current := fp[strings.IndexByte(fp, '@')+1:]
	for _, p := range pkgs {
		if p.Unchecked {
			rep.Unchecked = append(rep.Unchecked, p.Name)
		}
		if p.Kind == "plugin" {
			rep.Plugins = append(rep.Plugins, pluginUses(p, cur.Slug, current, len(proposed) > 0, breaking, required)...)
		}
		for _, r := range p.Refs {
			certain := r.Certain && r.Schema == cur.Slug
			show := false
			switch {
			case len(proposed) == 0:
				show = certain
			case certain:
				show = changed[r.Field]
			case !r.Certain:
				show = breaking[r.Field]
			}
			if show {
				rep.Templates = append(rep.Templates, TemplateUse{Package: p.Name, Kind: p.Kind, Active: p.Active, File: r.File, Line: r.Line, Field: r.Field, Certain: certain})
			}
		}
	}
	slices.SortFunc(rep.Templates, func(a, b TemplateUse) int {
		switch {
		case a.Certain != b.Certain:
			if a.Certain {
				return -1
			}
			return 1
		case a.Package != b.Package:
			return strings.Compare(a.Package, b.Package)
		case a.File != b.File:
			return strings.Compare(a.File, b.File)
		case a.Line != b.Line:
			return a.Line - b.Line
		}
		return strings.Compare(a.Field, b.Field)
	})
	slices.SortFunc(rep.Plugins, func(a, b PluginUse) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Via, b.Via)
	})
	return rep, nil
}

func pluginUses(p Package, slug, current string, hasProposal bool, breaking map[string]bool, required []string) []PluginUse {
	var m sdk.Manifest
	if err := plugmanifest.Decode(p.Manifest, &m); err != nil {
		return nil
	}
	var out []PluginUse
	for _, u := range m.UsesTypes {
		if u.Type == slug {
			out = append(out, PluginUse{Name: p.Name, Via: "uses_types", Declared: u.Fingerprint, MatchesCurrent: u.Fingerprint == current})
		}
	}
	if m.EntitySchema == slug {
		fields := slices.Clone(m.EntityFields)
		if hasProposal {
			fields = slices.DeleteFunc(fields, func(f string) bool { return !breaking[f] })
		}
		// The plugin writes only its entity_fields, so a field that becomes
		// required and is not among them fails every entity it creates.
		for _, f := range required {
			if !slices.Contains(m.EntityFields, f) {
				fields = append(fields, f+" (now required)")
			}
		}
		if !hasProposal || len(fields) > 0 {
			out = append(out, PluginUse{Name: p.Name, Via: "entity_schema", Fields: fields})
		}
	}
	return out
}
