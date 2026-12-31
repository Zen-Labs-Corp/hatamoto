package admin

import (
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"strings"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/schemaimpact"
)

var (
	msgSchemasCaptionDependents   = i18n.AM("admin.schemas.caption_dependents", "Installed dependents")
	msgSchemasCaptionBreaks       = i18n.AM("admin.schemas.caption_breaks", "What this change can break")
	msgSchemasColSource           = i18n.AM("admin.schemas.col_source", "Source")
	msgSchemasColWhere            = i18n.AM("admin.schemas.col_where", "Where")
	msgSchemasColField            = i18n.AM("admin.schemas.col_field", "Field")
	msgSchemasColMatch            = i18n.AM("admin.schemas.col_match", "Match")
	msgSchemasNothingUses         = i18n.AM("admin.schemas.nothing_uses", "Nothing installed uses this type")
	msgSchemasNoneFound           = i18n.AM("admin.schemas.none_found", "No dependents found in what could be checked")
	msgSchemasAllPackages         = i18n.AM("admin.schemas.all_packages", "all packages")
	msgSchemasBuiltAgainst        = i18n.AM("admin.schemas.built_against", "built against {type}@{version}")
	msgSchemasWhereManifest       = i18n.AM("admin.schemas.where_manifest", "manifest")
	msgSchemasMatchUses           = i18n.AM("admin.schemas.match_uses", "uses")
	msgSchemasMatchOutdated       = i18n.AM("admin.schemas.match_outdated", "out of date")
	msgSchemasMatchMay            = i18n.AM("admin.schemas.match_may", "may use")
	msgSchemasSrcPlugin           = i18n.AM("admin.schemas.src_plugin", "Plugin {name}")
	msgSchemasSrcTheme            = i18n.AM("admin.schemas.src_theme", "Theme {name}")
	msgSchemasBadgeLive           = i18n.AM("admin.schemas.badge_live", "live")
	msgSchemasHeadlineCompat      = i18n.AM("admin.schemas.headline_compat", "This change is not backward compatible")
	msgSchemasNoneInChecked       = i18n.AM("admin.schemas.none_in_checked", "No installed items were found in what could be checked.")
	msgSchemasNothingSafe         = i18n.AM("admin.schemas.nothing_safe", "Nothing installed uses this type, so installed themes and plugins are safe. Existing entries keep their old data, and apps that read this type may rely on it.")
	msgSchemasChangeRemoved       = i18n.AM("admin.schemas.change_removed", "Removed {field}")
	msgSchemasChangeRenamed       = i18n.AM("admin.schemas.change_renamed", "Renamed {field} to {to}")
	msgSchemasChangeRetyped       = i18n.AM("admin.schemas.change_retyped", "Changed the type of {field} from {from} to {to}")
	msgSchemasChangeRequired      = i18n.AM("admin.schemas.change_required", "{field} is now required")
	msgSchemasChangeAddedRequired = i18n.AM("admin.schemas.change_added_required", "Added {field} as required")
	msgSchemasChangeAdded         = i18n.AM("admin.schemas.change_added", "Added {field}")
	msgSchemasChangeOptional      = i18n.AM("admin.schemas.change_optional", "{field} is now optional")
	msgSchemasChangeOptions       = i18n.AM("admin.schemas.change_options", "Changed the options of {field}")
	msgSchemasTickBox             = i18n.AM("admin.schemas.tick_box", "Tick the box to save")
	msgSchemasHeadlineBreaks      = i18n.AP("admin.schemas.headline_breaks", "This change breaks {n} installed items", "one", "This change breaks {n} installed item")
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
	// l is the language of Headline and NoDependents; the zero value reads English.
	l i18n.Localizer
}

func (v *impactView) loc() i18n.Localizer {
	if v.l.IsZero() {
		return adminEnglish()
	}
	return v.l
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
	rep := &schemaimpact.Report{Type: cur.Slug, Changes: []entity.FieldChange{}, Unchecked: []string{a.T(r, msgSchemasAllPackages)}}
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
func (a *Admin) impactView(r *http.Request, l i18n.Localizer, cur *entity.EntitySchema, proposed jsontext.Value, renames map[string]string) *impactView {
	rep := a.schemaImpact(r, cur, proposed, renames)
	v := &impactView{Fingerprint: rep.Fingerprint, Breaking: rep.Breaking, Token: rep.Confirm, Unchecked: rep.Unchecked, l: l}
	caption := l.T(msgSchemasCaptionDependents)
	if len(proposed) > 0 {
		caption = l.T(msgSchemasCaptionBreaks)
	}
	v.Table = ui.Table{
		ID: "schema-impact", Caption: caption, Wrap: true,
		Columns: []ui.Col{{Key: "source", Label: l.T(msgSchemasColSource)}, {Key: "where", Label: l.T(msgSchemasColWhere)}, {Key: "field", Label: l.T(msgSchemasColField)}, {Key: "certainty", Label: l.T(msgSchemasColMatch)}},
		Empty:   ui.Empty{Title: l.T(msgSchemasNothingUses), Compact: true, Regular: true},
	}
	if len(rep.Unchecked) > 0 {
		v.Table.Empty.Title = l.T(msgSchemasNoneFound)
	}
	for _, c := range rep.Changes {
		v.Changes = append(v.Changes, changeLine(l, c))
	}
	for _, p := range rep.Plugins {
		where, field := l.T(msgSchemasWhereManifest), strings.Join(p.Fields, ", ")
		match := l.T(msgSchemasMatchUses)
		if p.Via == "uses_types" {
			field = l.T(msgSchemasBuiltAgainst, i18n.A("type", rep.Type), i18n.A("version", p.Declared))
			if !p.MatchesCurrent {
				match = l.T(msgSchemasMatchOutdated)
			}
		}
		src := l.T(msgSchemasSrcPlugin, i18n.A("name", p.Name))
		v.Table.Rows = append(v.Table.Rows, ui.Row{ID: fmt.Sprintf("impact-%d", len(v.Table.Rows)), Label: p.Name, Cells: []ui.Cell{{Text: src}, {Text: where, Mono: true}, {Text: field}, {Text: match}}})
		v.Dependents = append(v.Dependents, fmt.Sprintf("%s: %s, %s (%s)", src, where, field, match))
	}
	for _, t := range rep.Templates {
		src := l.T(msgSchemasSrcTheme, i18n.A("name", t.Package))
		if t.Kind == "plugin" {
			src = l.T(msgSchemasSrcPlugin, i18n.A("name", t.Package))
		}
		cell := ui.Cell{Text: src}
		if t.Active {
			cell.Tag = &ui.Badge{Label: l.T(msgSchemasBadgeLive), Kind: "live"}
		}
		match := l.T(msgSchemasMatchMay)
		if t.Certain {
			match = l.T(msgSchemasMatchUses)
		}
		v.Table.Rows = append(v.Table.Rows, ui.Row{ID: fmt.Sprintf("impact-%d", len(v.Table.Rows)), Label: t.Package + " " + t.File, Cells: []ui.Cell{cell, {Text: fmt.Sprintf("%s:%d", t.File, t.Line), Mono: true}, {Text: t.Field}, {Text: match}}})
		v.Dependents = append(v.Dependents, fmt.Sprintf("%s: %s:%d, %s (%s)", src, t.File, t.Line, t.Field, match))
	}
	return v
}

// Headline words the refusal callout's title from what was found.
func (v *impactView) Headline() string {
	n := len(v.Dependents)
	if n == 0 {
		return v.loc().T(msgSchemasHeadlineCompat)
	}
	return v.loc().Plural(msgSchemasHeadlineBreaks, n)
}

// NoDependents is the callout's line when nothing was found.
func (v *impactView) NoDependents() string {
	if len(v.Unchecked) > 0 {
		return v.loc().T(msgSchemasNoneInChecked)
	}
	return v.loc().T(msgSchemasNothingSafe)
}

// changeLine words one field change.
func changeLine(l i18n.Localizer, c entity.FieldChange) string {
	field := i18n.A("field", c.Field)
	switch c.Kind {
	case entity.ChangeRemoved:
		return l.T(msgSchemasChangeRemoved, field)
	case entity.ChangeRenamed:
		return l.T(msgSchemasChangeRenamed, field, i18n.A("to", c.To))
	case entity.ChangeRetyped:
		return l.T(msgSchemasChangeRetyped, field, i18n.A("from", c.FromType), i18n.A("to", c.ToType))
	case entity.ChangeRequired:
		return l.T(msgSchemasChangeRequired, field)
	case entity.ChangeAddedRequired:
		return l.T(msgSchemasChangeAddedRequired, field)
	case entity.ChangeAdded:
		return l.T(msgSchemasChangeAdded, field)
	case entity.ChangeOptional:
		return l.T(msgSchemasChangeOptional, field)
	}
	return l.T(msgSchemasChangeOptions, field)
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
	l := a.requestLocalizer(r)
	f.Impact = a.impactView(r, l, existing, schema, renames)
	f.Errors["confirm_breaking"] = l.T(msgSchemasTickBox)
	a.renderSchemaForm(w, r, http.StatusUnprocessableEntity, f)
	return gateRefused
}
