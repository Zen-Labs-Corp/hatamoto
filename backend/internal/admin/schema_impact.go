package admin

import (
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"strings"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/schemaimpact"
)

// impactView is what the type editor shows about a schema: its fingerprint
// and what installed plugins and templates use it.
type impactView struct {
	Fingerprint string
	Breaking    bool
	// Token is the value of the confirm checkbox: the hash of the proposed
	// schema, so a confirmation applies to that exact change only.
	Token   string
	Table   ui.Table
	Changes []string
	// Dependents is the table's rows as plain lines for the refusal callout.
	Dependents []string
	// Unchecked names the packages that could not be scanned.
	Unchecked []string
}

// fieldRenames maps stored names to the new names of rows the person renamed.
// A row keeps the name it was loaded with in Orig, so removing a row and
// adding another one never reads as a rename.
func fieldRenames(rows []schemaField) map[string]string {
	var out map[string]string
	for _, r := range rows {
		if r.Orig != "" && r.Name != "" && r.Orig != r.Name {
			if out == nil {
				out = map[string]string{}
			}
			out[r.Orig] = r.Name
		}
	}
	return out
}

// schemaImpact runs the impact hook. A missing hook or an error gives a report
// from the diff alone: the save gate must not depend on the package scan.
func (a *Admin) schemaImpact(r *http.Request, cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string) *schemaimpact.Report {
	if hook := a.deps.Content.SchemaImpact; hook != nil {
		rep, err := hook(r.Context(), cur, proposed, renames)
		if err == nil {
			return rep
		}
		a.logger().Warn("schema impact failed", "type", cur.Slug, "err", err)
	}
	rep := &schemaimpact.Report{Type: cur.Slug, Changes: []entity.FieldChange{}, Unchecked: []string{"all packages"}}
	rep.Fingerprint, _ = entity.SchemaFingerprint(cur.Slug, cur.Schema)
	if len(proposed) > 0 {
		var err error
		if rep.Changes, err = entity.DiffSchemas(cur.Schema, proposed, renames); err != nil {
			return rep
		}
		rep.Breaking = entity.BreakingChanges(rep.Changes)
		rep.Proposed, _ = entity.SchemaFingerprint(cur.Slug, proposed)
		rep.Confirm, _ = entity.ConfirmToken(cur.Schema, proposed)
	}
	return rep
}

// impactView turns a report into the editor's table. With no proposed schema
// it is the "Used by" card of the type as stored.
func (a *Admin) impactView(r *http.Request, cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string) *impactView {
	rep := a.schemaImpact(r, cur, proposed, renames)
	v := &impactView{Fingerprint: rep.Fingerprint, Breaking: rep.Breaking, Token: rep.Confirm, Unchecked: rep.Unchecked}
	caption := "Installed dependents"
	if len(proposed) > 0 {
		caption = "What this change can break"
	}
	v.Table = ui.Table{
		ID: "schema-impact", Caption: caption, Wrap: true,
		Columns: []ui.Col{{Key: "source", Label: "Source"}, {Key: "where", Label: "Where"}, {Key: "field", Label: "Field"}, {Key: "certainty", Label: "Match"}},
		Empty:   ui.Empty{Title: "Nothing installed uses this type", Compact: true, Regular: true},
	}
	if len(rep.Unchecked) > 0 {
		v.Table.Empty.Title = "No dependents found in what could be checked"
	}
	for _, c := range rep.Changes {
		v.Changes = append(v.Changes, changeLine(c))
	}
	for _, p := range rep.Plugins {
		where, field := "manifest", strings.Join(p.Fields, ", ")
		match := "uses"
		if p.Via == "uses_types" {
			field = "built against " + rep.Type + "@" + p.Declared
			if !p.MatchesCurrent {
				match = "out of date"
			}
		}
		v.Table.Rows = append(v.Table.Rows, ui.Row{ID: fmt.Sprintf("impact-%d", len(v.Table.Rows)), Label: p.Name, Cells: []ui.Cell{{Text: "Plugin " + p.Name}, {Text: where, Mono: true}, {Text: field}, {Text: match}}})
		v.Dependents = append(v.Dependents, fmt.Sprintf("Plugin %s: %s, %s (%s)", p.Name, where, field, match))
	}
	for _, t := range rep.Templates {
		src := "Theme " + t.Package
		if t.Kind == "plugin" {
			src = "Plugin " + t.Package
		}
		cell := ui.Cell{Text: src}
		if t.Active {
			cell.Tag = &ui.Badge{Label: "live", Kind: "live"}
		}
		match := "may use"
		if t.Certain {
			match = "uses"
		}
		v.Table.Rows = append(v.Table.Rows, ui.Row{ID: fmt.Sprintf("impact-%d", len(v.Table.Rows)), Label: t.Package + " " + t.File, Cells: []ui.Cell{cell, {Text: fmt.Sprintf("%s:%d", t.File, t.Line), Mono: true}, {Text: t.Field}, {Text: match}}})
		v.Dependents = append(v.Dependents, fmt.Sprintf("%s: %s:%d, %s (%s)", src, t.File, t.Line, t.Field, match))
	}
	return v
}

// Headline words the refusal callout's title from what was found.
func (v *impactView) Headline() string {
	switch len(v.Dependents) {
	case 0:
		return "This change is not backward compatible"
	case 1:
		return "This change breaks 1 installed item"
	}
	return fmt.Sprintf("This change breaks %d installed items", len(v.Dependents))
}

// NoDependents is the callout's line when nothing was found.
func (v *impactView) NoDependents() string {
	if len(v.Unchecked) > 0 {
		return "No installed items were found in what could be checked."
	}
	return "Nothing installed uses this type, so installed themes and plugins are safe. Existing entries keep their old data, and apps that read this type may rely on it."
}

// changeLine words one field change.
func changeLine(c entity.FieldChange) string {
	switch c.Kind {
	case entity.ChangeRemoved:
		return "Removed " + c.Field
	case entity.ChangeRenamed:
		return "Renamed " + c.Field + " to " + c.To
	case entity.ChangeRetyped:
		return fmt.Sprintf("Changed the type of %s from %s to %s", c.Field, c.FromType, c.ToType)
	case entity.ChangeRequired:
		return c.Field + " is now required"
	case entity.ChangeAddedRequired:
		return "Added " + c.Field + " as required"
	case entity.ChangeAdded:
		return "Added " + c.Field
	case entity.ChangeOptional:
		return c.Field + " is now optional"
	}
	return "Changed the options of " + c.Field
}

type gateResult int

const (
	gatePassed    gateResult = iota // not breaking, or a new type
	gateConfirmed                   // breaking and the person confirmed it
	gateRefused                     // breaking and not confirmed: the form was rendered again
)

// breakingGate holds back a save that removes, renames or retypes a field, or
// makes one required, until the confirm box carries the token of this exact
// schema. When it refuses it has rendered the form.
func (a *Admin) breakingGate(w http.ResponseWriter, r *http.Request, f *schemaForm, existing *entity.EntitySchema, schema jsontext.Value, useJSON bool) gateResult {
	if existing == nil {
		return gatePassed
	}
	var renames map[string]string
	if !useJSON {
		renames = fieldRenames(f.Fields)
	}
	changes, err := entity.DiffSchemas(existing.Schema, schema, renames)
	if err != nil || !entity.BreakingChanges(changes) {
		return gatePassed // an invalid schema is reported by the write
	}
	token, err := entity.ConfirmToken(existing.Schema, schema)
	if err != nil {
		return gatePassed
	}
	if r.PostFormValue("confirm_breaking") == token {
		return gateConfirmed
	}
	f.Impact = a.impactView(r, existing, schema, renames)
	f.Errors["confirm_breaking"] = "Tick the box to save"
	a.renderSchemaForm(w, r, http.StatusUnprocessableEntity, f)
	return gateRefused
}
