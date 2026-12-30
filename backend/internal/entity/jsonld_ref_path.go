package entity

import (
	"sort"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

// refPathSchema parses the root properties of ent's schema; nil when there are none.
func refPathSchema(ent *Entity) map[string]*SchemaProperty {
	if ent == nil || ent.Schema == nil {
		return nil
	}
	var def SchemaDefinition
	if err := jsonx.Unmarshal(ent.Schema.Schema, &def, jsonx.StoredLoose); err != nil {
		return nil
	}
	return def.Properties
}

// refPathAttrs decodes the attributes of ent; nil when they do not parse.
func refPathAttrs(ent *Entity) map[string]any {
	var attrs map[string]any
	if err := jsonx.Unmarshal(ent.Attributes, &attrs, jsonx.StoredLoose); err != nil {
		return nil
	}
	return attrs
}

// refPathValue reports whether prop is a top-level reference-path property and, if so, the entry id it holds.
func refPathValue(prop *SchemaProperty, attrs map[string]any, key string) (string, bool) {
	if prop == nil || prop.schemaOrgFromPath() == "" || prop.entitySchemaSlug() == "" || prop.SchemaOrgProperty == "" || prop.Type == "array" {
		return "", false
	}
	id, ok := attrs[key].(string)
	return id, ok && ValidFactEntry(id)
}

// RefPathIDs lists the entry ids named by top-level x-schema-org-from properties of ent (single string values only).
func RefPathIDs(ent *Entity) []string {
	props := refPathSchema(ent)
	if len(props) == 0 {
		return nil
	}
	attrs := refPathAttrs(ent)
	seen := map[string]bool{}
	var out []string
	for key, prop := range props {
		if id, ok := refPathValue(prop, attrs, key); ok && !seen[strings.ToLower(id)] {
			seen[strings.ToLower(id)] = true
			out = append(out, strings.ToLower(id))
		}
	}
	sort.Strings(out)
	return out
}

// ApplyReferencePaths fills doc from targets (id -> published entity): for each top-level property with
// SchemaOrgFrom + EntitySchema + SchemaOrgProperty and a string value, read the target's attribute at the path;
// scalar -> mapScalarProperty; object -> mapObjectProperty with the target schema's SchemaProperty at that path;
// a target property with x-entity-schema -> skipped (two hops); a missing, access-gated or
// other-type target -> nothing.
func ApplyReferencePaths(doc map[string]any, ent *Entity, targets map[string]*Entity) {
	props := refPathSchema(ent)
	if len(props) == 0 || len(targets) == 0 {
		return
	}
	attrs := refPathAttrs(ent)
	loc := currentURLSnapshot().Location()
	for key, prop := range props {
		id, ok := refPathValue(prop, attrs, key)
		if !ok {
			continue
		}
		target := targets[strings.ToLower(id)]
		// Only a public entry of the annotated type: a gated or foreign-type
		// target reads as missing, like a fact does.
		if !PublicTarget(target) || target.Schema.Slug != prop.entitySchemaSlug() {
			continue
		}
		val, tprop, ok := targetValue(target, prop.schemaOrgFromPath())
		if !ok {
			continue
		}
		if _, isObj := val.(map[string]any); isObj {
			if tprop != nil {
				mapObjectProperty(doc, prop.SchemaOrgProperty, val, tprop, loc)
			}
			continue
		}
		if tprop == nil {
			tprop = &SchemaProperty{}
		}
		mapScalarProperty(doc, prop.SchemaOrgProperty, val, tprop)
	}
}

// targetValue reads the attribute of target at the dotted path with its schema property; ok is false
// when the value is absent or the path crosses an entry reference (a second hop).
func targetValue(target *Entity, path string) (any, *SchemaProperty, bool) {
	var cur any = refPathAttrs(target)
	props := refPathSchema(target)
	var prop *SchemaProperty
	for _, seg := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, nil, false
		}
		cur = m[seg]
		prop = props[seg]
		if prop != nil {
			if prop.entitySchemaSlug() != "" {
				return nil, nil, false
			}
			props = prop.Properties
		} else {
			props = nil
		}
	}
	if cur == nil {
		return nil, nil, false
	}
	return cur, prop, true
}
