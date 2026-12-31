package admin

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/urlpattern"
)

var (
	msgSchemasTitle              = i18n.AM("admin.schemas.title", "Entity types")
	msgSchemasUnavailable        = i18n.AM("admin.schemas.unavailable", "Entity types is not available on this server.")
	msgSchemasListLoad           = i18n.AM("admin.schemas.list_load", "The entity types could not be loaded.")
	msgSchemasColEntities        = i18n.AM("admin.schemas.col_entities", "Entities")
	msgSchemasEmpty              = i18n.AM("admin.schemas.empty", "No entity types yet")
	msgSchemasEmptyBody          = i18n.AM("admin.schemas.empty_body", "An entity type describes the fields of a kind of content.")
	msgSchemasNewType            = i18n.AM("admin.schemas.new_type", "New entity type")
	msgSchemasBuiltinBadge       = i18n.AM("admin.schemas.builtin_badge", "Built in")
	msgSchemasDeleteType         = i18n.AM("admin.schemas.delete_type", "Delete entity type")
	msgSchemasDeleteConfirmNamed = i18n.AM("admin.schemas.delete_confirm_named", "“{name}” will be deleted. This only works while no entities use it.")
	msgSchemasNotFound           = i18n.AM("admin.schemas.not_found", "Entity type not found")
	msgSchemasNotFoundBody       = i18n.AM("admin.schemas.not_found_body", "That entity type does not exist or was deleted.")
	msgSchemasBack               = i18n.AM("admin.schemas.back", "Back to entity types")
	msgSchemasLoad               = i18n.AM("admin.schemas.load", "The entity type could not be loaded.")
	msgSchemasSaveFail           = i18n.AM("admin.schemas.save_fail", "The entity type could not be saved.")
	msgSchemasDeleteFail         = i18n.AM("admin.schemas.delete_fail", "The entity type could not be deleted.")
	msgSchemasBuiltinNoChange    = i18n.AM("admin.schemas.builtin_no_change", "Built-in entity types cannot be changed.")
	msgSchemasBuiltinNoDelete    = i18n.AM("admin.schemas.builtin_no_delete", "Built-in entity types cannot be deleted.")
	msgSchemasNameEmpty          = i18n.AM("admin.schemas.name_empty", "Enter a name")
	msgSchemasNameLong           = i18n.AM("admin.schemas.name_long", "Use at most 255 characters")
	msgSchemasErrJSON            = i18n.AM("admin.schemas.err_json", "This is not valid JSON")
	msgSchemasErrFields          = i18n.AM("admin.schemas.err_fields", "Fix the fields marked below")
	msgSchemasCreated            = i18n.AM("admin.schemas.created", "Entity type created.")
	msgSchemasSaved              = i18n.AM("admin.schemas.saved", "Entity type saved.")
	msgSchemasDeleted            = i18n.AM("admin.schemas.deleted", "Entity type deleted.")
	msgSchemasInUse              = i18n.AM("admin.schemas.in_use", "This entity type is still used by entities. Delete or move them first.")
	msgSchemasDeleteTitle        = i18n.AM("admin.schemas.delete_title", "Delete “{name}”?")
	msgSchemasDeleteMsg          = i18n.AM("admin.schemas.delete_msg", "The entity type is deleted. This only works while no entities use it.")
	msgSchemasKindText           = i18n.AM("admin.schemas.kind_text", "Text (one line)")
	msgSchemasKindTextarea       = i18n.AM("admin.schemas.kind_textarea", "Text (several lines)")
	msgSchemasKindRichtext       = i18n.AM("admin.schemas.kind_richtext", "Rich text")
	msgSchemasKindHTML           = i18n.AM("admin.schemas.kind_html", "HTML")
	msgSchemasKindNumber         = i18n.AM("admin.schemas.kind_number", "Number")
	msgSchemasKindInteger        = i18n.AM("admin.schemas.kind_integer", "Whole number")
	msgSchemasKindBoolean        = i18n.AM("admin.schemas.kind_boolean", "Yes / no")
	msgSchemasKindSelect         = i18n.AM("admin.schemas.kind_select", "Choice from a list")
	msgSchemasKindImage          = i18n.AM("admin.schemas.kind_image", "Image")
	msgSchemasKindURL            = i18n.AM("admin.schemas.kind_url", "Web address")
	msgSchemasKindTags           = i18n.AM("admin.schemas.kind_tags", "Tags (list of words)")
	msgSchemasKindReference      = i18n.AM("admin.schemas.kind_reference", "Link to other entities")
	msgSchemasKindRepeater       = i18n.AM("admin.schemas.kind_repeater", "Repeating group (list)")
	msgSchemasItemText           = i18n.AM("admin.schemas.item_text", "Text")
	msgSchemasKindCustomName     = i18n.AM("admin.schemas.kind_custom_name", "Custom")
	msgSchemasErrKind            = i18n.AM("admin.schemas.err_kind", "Choose a field kind")
	msgSchemasErrChoices         = i18n.AM("admin.schemas.err_choices", "Add at least one choice, one per line")
	msgSchemasErrRef             = i18n.AM("admin.schemas.err_ref", "Choose which entity type this links to")
	msgSchemasErrItem            = i18n.AM("admin.schemas.err_item", "Choose what each item holds")
	msgSchemasErrFieldName       = i18n.AM("admin.schemas.err_field_name", "Use letters, digits and underscores, starting with a letter")
	msgSchemasErrFieldDup        = i18n.AM("admin.schemas.err_field_dup", "Two fields cannot share a name")
	msgSchemasFeedAt             = i18n.AM("admin.schemas.feed_at", "Served at {path}/feed.xml and {path}/atom.xml.")
	msgSchemasFeedUnset          = i18n.AM("admin.schemas.feed_unset", "Set an archive address first. The feed is served at that address plus /feed.xml and /atom.xml.")
	msgSchemasErrArchiveSlash    = i18n.AM("admin.schemas.err_archive_slash", "Start with a slash, for example /blog")
	msgSchemasErrSchemaOrg       = i18n.AM("admin.schemas.err_schema_org", "Choose one of the listed types")
	msgSchemasErrEditor          = i18n.AM("admin.schemas.err_editor", "Choose Form or Post editor")
	msgSchemasFeedNeedsArchive   = i18n.AM("admin.schemas.feed_needs_archive", "Set an archive address before turning on the feed.")
	msgSchemasFeedNotRoot        = i18n.AM("admin.schemas.feed_not_root", "Use an archive address other than / for the feed.")
	msgSchemasFeedBool           = i18n.AM("admin.schemas.feed_bool", "Turn the feed on or off.")
	// Schema settings errors, by entity.SettingsError.Code.
	msgSchemasSetTooLong      = i18n.AP("admin.schemas.set_too_long", "Settings.{key} must be at most {n} characters.", "one", "Settings.{key} must be at most {n} character.")
	msgSchemasSetEditorPerson = i18n.AM("admin.schemas.set_editor_person", "Settings.editor {editor} cannot be used for the person type, which has its own form.")
	msgSchemasSetEditorBody   = i18n.AM("admin.schemas.set_editor_content", "Settings.editor {editor} needs the schema to declare a string property named content.")
	msgSchemasSetAttrKey      = i18n.AM("admin.schemas.set_attr_key", "Settings.{key} is not a valid attribute key.")
	msgSchemasSetTermURL      = i18n.AM("admin.schemas.set_term_url", "Settings.term_set_url must start with '/' or be an http(s) URL.")
	msgSchemasSetNodeSwitch   = i18n.AM("admin.schemas.set_node_switch", "Settings.{key} must be empty, {on} or {off}.")
	msgSchemasFeedClashFeed   = i18n.AM("admin.schemas.feed_clash_feed", "The {name} feed already answers at {path}.")
	msgSchemasFeedClashArch   = i18n.AM("admin.schemas.feed_clash_archive", "The {name} archive already answers at {path}.")
	msgSchemasFeedClashEntry  = i18n.AM("admin.schemas.feed_clash_entry", "An entry or page already answers at {path}.")
	// URL pattern errors, by urlpattern.PatternError.Code. The {slug}-style
	// words are pattern tokens, which a translation keeps as they are.
	msgSchemasPatternStartSlash = i18n.AM("admin.schemas.pattern_start_slash", "Must start with '/'.")
	msgSchemasPatternNeedsToken = i18n.AM("admin.schemas.pattern_needs_token", "Must contain {slug} or {path}.")
	msgSchemasPatternEmptySeg   = i18n.AM("admin.schemas.pattern_empty_segment", "Empty segment.")
	msgSchemasPatternBadSeg     = i18n.AM("admin.schemas.pattern_bad_segment", "Segment {segment}: tokens must be a whole segment and one of {parent}, {slug}, {path}, {year}, {month}, {day}.")
	msgSchemasPatternDupToken   = i18n.AM("admin.schemas.pattern_dup_token", "Duplicate token {token}.")
	msgSchemasPatternTokenLast  = i18n.AM("admin.schemas.pattern_token_last", "{token} must be the last segment.")
	msgSchemasPatternSlugPath   = i18n.AM("admin.schemas.pattern_slug_or_path", "Use {slug} or {path}, not both.")
	msgSchemasPatternParentPath = i18n.AM("admin.schemas.pattern_parent_path", "{parent} is redundant with {path}.")
	msgSchemasExample           = i18n.AM("admin.schemas.example", "Example:")
	msgSchemasDefaultPrinted    = i18n.AM("admin.schemas.default_printed", "Default (printed)")
	msgSchemasDefaultNotPrinted = i18n.AM("admin.schemas.default_not_printed", "Default (not printed)")
	msgSchemasNodePrint         = i18n.AM("admin.schemas.node_print", "Print")
	msgSchemasNodeNoPrint       = i18n.AM("admin.schemas.node_no_print", "Do not print")
	msgSchemasAttrNone          = i18n.AM("admin.schemas.attr_none", "None")
	// Error-summary label only; admin.schemas.feed is the switch's sentence.
	msgSchemasFeedShort      = i18n.AM("admin.schemas.feed_short", "Feed")
	msgSchemasOtherSlugs     = i18n.AM("admin.schemas.other_slugs", "Other slugs")
	msgSchemasStructuredType = i18n.AM("admin.schemas.structured_type", "Structured data type")
	msgSchemasConfirmNeeded  = i18n.AM("admin.schemas.confirm_needed", "Confirm the breaking change")
	msgSchemasFieldNamed     = i18n.AM("admin.schemas.field_named", "Field {name}")
	msgSchemasEditTitle      = i18n.AM("admin.schemas.edit_title", "Edit entity type")
	msgSchemasDeleteConfirm  = i18n.AM("admin.schemas.delete_confirm", "This entity type will be deleted. This only works while no entities use it.")
	msgSchemasErrSlugTaken   = i18n.AM("admin.schemas.err_slug_taken", "Another entity type already uses that slug")
)

func (a *Admin) mountSchemas(authed *httpx.Group) {
	owner := authed.Group("", a.RequireCan(authz.ActionSchemaManage))
	owner.HandleFunc("GET /settings/types", a.handleSchemas)
	owner.HandleFunc("GET /settings/types/new", a.handleSchemaNew)
	owner.HandleFunc("POST /settings/types", a.handleSchemaCreate)
	owner.HandleFunc("GET /settings/types/preview-pattern", a.handlePatternPreview)
	owner.HandleFunc("GET /settings/types/{id}", a.handleSchemaEdit)
	owner.HandleFunc("POST /settings/types/{id}", a.handleSchemaSave)
	owner.HandleFunc("GET /settings/types/{id}/delete", a.handleSchemaDeleteConfirm)
	owner.HandleFunc("POST /settings/types/{id}/delete", a.handleSchemaDelete)
}

// ---- list -------------------------------------------------------------

type schemasData struct {
	Actions []ui.Button
	Table   ui.Table
}

func (a *Admin) handleSchemas(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	if c.Entities == nil {
		a.unavailableT(w, r, msgSchemasUnavailable)
		return
	}
	ctx := r.Context()
	list, err := c.Entities.ListSchemas(ctx)
	if err != nil {
		a.serverErrorT(w, r, msgSchemasListLoad, err)
		return
	}
	v := a.newViewT(w, r, msgSchemasTitle)
	l := v.localizer()
	t := ui.Table{
		ID: "schemas", Caption: l.T(msgSchemasTitle), BaseURL: a.adminPath + "/settings/types", CSRF: csrfToken(ctx),
		Columns: []ui.Col{{Key: "name", Label: l.T(msgCommonName)}, {Key: "slug", Label: l.T(msgSchemasSlug)}, {Key: "fields", Label: l.T(msgSchemasFields), Align: "right"}, {Key: "entities", Label: l.T(msgSchemasColEntities), Align: "right"}, {Key: "url", Label: l.T(msgSchemasURLPattern)}},
		Empty:   ui.Empty{Icon: "file-text", Title: l.T(msgSchemasEmpty), Body: l.T(msgSchemasEmptyBody), Actions: []ui.Button{{Label: l.T(msgSchemasNewType), Variant: "primary", Href: a.adminPath + "/settings/types/new"}}},
	}
	for _, s := range list {
		id := s.ID.String()
		count := 0
		if res, err := c.Entities.ListEntitiesWithOffset(ctx, &entity.ListEntitiesFilter{SchemaID: &s.ID}, &entity.OffsetPage{Page: 1, Limit: 1}); err == nil {
			count = res.Total
		}
		name := ui.Cell{Text: s.Name, Link: a.adminPath + "/settings/types/" + id}
		pattern, custom := l.T(msgCommonDefault), false
		if st, err := s.URLSettings(); err == nil && st.URLPattern != "" {
			pattern, custom = st.URLPattern, true
		}
		row := ui.Row{ID: id, Label: s.Name, Cells: []ui.Cell{name, {Text: s.Slug, Mono: true}, {Text: strconv.Itoa(len(fieldRows(s.Schema)))}, {Text: strconv.Itoa(count)}, {Text: pattern, Mono: custom}}}
		if s.IsBuiltin {
			row.Cells[1] = ui.Cell{Text: s.Slug, Mono: true, Tag: &ui.Badge{Label: l.T(msgSchemasBuiltinBadge), Kind: "neutral"}}
			row.Actions = []ui.Action{{Label: l.T(msgCommonView), Href: a.adminPath + "/settings/types/" + id}}
		} else {
			row.Actions = []ui.Action{{Label: l.T(msgCommonEdit), Href: a.adminPath + "/settings/types/" + id}, {Label: l.T(msgCommonDelete), Href: a.adminPath + "/settings/types/" + id + "/delete", Post: a.adminPath + "/settings/types/" + id + "/delete", Danger: true,
				ConfirmLabel: l.T(msgSchemasDeleteType), Confirm: l.T(msgSchemasDeleteConfirmNamed, i18n.A("name", s.Name))}}
		}
		t.Rows = append(t.Rows, row)
	}
	v.Data = schemasData{Actions: []ui.Button{{Label: l.T(msgSchemasNewType), Variant: "primary", Href: a.adminPath + "/settings/types/new", Icon: "plus"}}, Table: t}
	a.Render(w, r, http.StatusOK, "schemas/list", v)
}

// ---- field model --------------------------------------------------------

type schemaField struct {
	Key, Name, Kind, Title, Help, Options, Ref, Item, Raw string
	// Orig is the name the field had when the form was loaded ("" for a new
	// row); a different Name is a rename.
	Orig     string
	Required bool
	Err      string
	Open     bool
	// Core marks a field of the built-in person type: it keeps its name and kind.
	Core bool
}

// LockAttrs are the attributes of the field-name input.
func (f schemaField) LockAttrs() map[string]string {
	if f.Core {
		return map[string]string{"autocomplete": "off", "readonly": "readonly"}
	}
	return map[string]string{"autocomplete": "off"}
}

// kindDef is a field kind the editor offers; ID is the catalog id of its name.
type kindDef struct{ Value, ID string }

// kindChoice is a kindDef named in one language, as the selects list it.
type kindChoice struct{ Value, Label string }

// fieldKinds are the kinds the editor builds; "custom" is a property it keeps
// as it is.
var fieldKinds = []kindDef{
	{"text", msgSchemasKindText}, {"textarea", msgSchemasKindTextarea}, {"richtext", msgSchemasKindRichtext}, {"html", msgSchemasKindHTML},
	{"number", msgSchemasKindNumber}, {"integer", msgSchemasKindInteger}, {"boolean", msgSchemasKindBoolean}, {"select", msgSchemasKindSelect},
	{"image", msgSchemasKindImage}, {"url", msgSchemasKindURL}, {"tags", msgSchemasKindTags}, {"reference", msgSchemasKindReference}, {"repeater", msgSchemasKindRepeater},
}

// itemKinds are the kinds a repeater's items can have.
var itemKinds = []kindDef{{"textarea", msgSchemasItemText}, {"number", msgSchemasKindNumber}, {"boolean", msgSchemasKindBoolean}, {"image", msgSchemasKindImage}, {"url", msgSchemasKindURL}}

// kindChoices names list in l's language.
func kindChoices(l i18n.Localizer, list []kindDef) []kindChoice {
	out := make([]kindChoice, len(list))
	for i, k := range list {
		out[i] = kindChoice{Value: k.Value, Label: l.T(k.ID)}
	}
	return out
}

// KindName names a field's kind; a property the editor keeps as it is reads "Custom".
func (f *schemaForm) KindName(kind string) string {
	for _, k := range fieldKinds {
		if k.Value == kind {
			return f.loc().T(k.ID)
		}
	}
	return f.loc().T(msgSchemasKindCustomName)
}

func isKind(list []kindDef, v string) bool {
	return slices.ContainsFunc(list, func(k kindDef) bool { return k.Value == v })
}

// orderedProps decodes an object preserving key order.
func orderedProps(raw jsontext.Value) ([]string, map[string]jsontext.Value) {
	entries, err := jsonx.ObjectEntries(raw)
	if err != nil {
		return nil, nil
	}
	keys := make([]string, 0, len(entries))
	m := make(map[string]jsontext.Value, len(entries))
	for _, e := range entries {
		keys = append(keys, e.Key)
		m[e.Key] = e.Value
	}
	return keys, m
}

// classify maps a property to an editor kind.
func classify(p map[string]any) string {
	typ, _ := p["type"].(string)
	xhm, _ := p["x-hm-field"].(string)
	format, _ := p["format"].(string)
	media, _ := p["x-media"].(bool)
	switch typ {
	case "string":
		switch {
		case p["enum"] != nil:
			return "select"
		case media || xhm == "image":
			return "image"
		case xhm == "html":
			return "html"
		case xhm == "richtext" || format == "richtext":
			return "richtext"
		case format == "textarea" || xhm == "code" || xhm == "css":
			if xhm == "code" || xhm == "css" {
				return "custom"
			}
			return "textarea"
		case format == "uri" || xhm == "url":
			return "url"
		case xhm != "" && xhm != "plaintext":
			return "custom"
		}
		return "text"
	case "number":
		return "number"
	case "integer":
		return "integer"
	case "boolean":
		return "boolean"
	case "array":
		if _, ok := p["x-entity-schema"].(string); ok {
			return "reference"
		}
		items, _ := p["items"].(map[string]any)
		if it, _ := items["type"].(string); it == "string" && items["properties"] == nil && items["enum"] == nil && classify(items) == "text" {
			return "tags"
		}
		if items != nil {
			if k := classify(items); isKind(itemKinds, k) {
				return "repeater"
			}
		}
	}
	return "custom"
}

// fieldRows reads the properties of a schema into editor rows.
func fieldRows(schema jsontext.Value) []schemaField {
	keys, m := orderedProps(schema)
	var required []string
	if raw, ok := m["required"]; ok {
		_ = jsonx.Unmarshal(raw, &required, jsonx.Stored)
	}
	var out []schemaField
	if rawProps, ok := m["properties"]; ok {
		pk, pm := orderedProps(rawProps)
		var order []string
		if raw, ok := m["x-hm-order"]; ok {
			_ = jsonx.Unmarshal(raw, &order, jsonx.Stored)
		}
		pk = schemaform.SortNames(pk, order)
		for i, k := range pk {
			var p map[string]any
			_ = jsonx.Unmarshal(pm[k], &p, jsonx.Stored)
			f := schemaField{Key: "r" + strconv.Itoa(i), Name: k, Orig: k, Kind: classify(p), Raw: string(pm[k]), Required: slices.Contains(required, k)}
			f.Title, _ = p["title"].(string)
			f.Help, _ = p["description"].(string)
			if enum, ok := p["enum"].([]any); ok {
				var lines []string
				for _, e := range enum {
					lines = append(lines, fmt.Sprint(e))
				}
				f.Options = strings.Join(lines, "\n")
			}
			f.Ref, _ = p["x-entity-schema"].(string)
			if f.Kind == "repeater" {
				items, _ := p["items"].(map[string]any)
				f.Item = classify(items)
			}
			out = append(out, f)
		}
	}
	_ = keys
	return out
}

var fieldNameRx = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

func nextKey(rows []schemaField) string {
	n := 0
	for _, r := range rows {
		if strings.HasPrefix(r.Key, "r") {
			if i, err := strconv.Atoi(r.Key[1:]); err == nil && i >= n {
				n = i + 1
			}
		}
	}
	return "r" + strconv.Itoa(n)
}

// readFieldRows reads the posted field list, in posted (DOM) order.
func readFieldRows(r *http.Request) []schemaField {
	var rows []schemaField
	seen := map[string]bool{}
	for _, k := range r.PostForm["field"] {
		if seen[k] || !regexp.MustCompile(`^r[0-9]{1,4}$`).MatchString(k) {
			continue
		}
		seen[k] = true
		g := func(s string) string { return strings.TrimSpace(r.PostFormValue("f." + k + "." + s)) }
		rows = append(rows, schemaField{
			Key: k, Name: g("name"), Kind: g("kind"), Title: g("title"), Help: g("help"), Options: r.PostFormValue("f." + k + ".options"),
			Ref: g("ref"), Item: g("item"), Orig: g("orig"), Raw: r.PostFormValue("f." + k + ".raw"), Required: r.PostFormValue("f."+k+".required") == "true",
		})
	}
	return rows
}

// applySchemaFieldOp applies an add/up/down/remove button to rows.
func applySchemaFieldOp(rows []schemaField, op, addKind string) ([]schemaField, bool) {
	switch {
	case op == "add":
		if !isKind(fieldKinds, addKind) {
			addKind = "text"
		}
		return append(rows, schemaField{Key: nextKey(rows), Kind: addKind, Open: true}), true
	case strings.HasPrefix(op, "up:"), strings.HasPrefix(op, "down:"), strings.HasPrefix(op, "remove:"):
		verb, key, _ := strings.Cut(op, ":")
		i := slices.IndexFunc(rows, func(f schemaField) bool { return f.Key == key })
		if i < 0 {
			return rows, true
		}
		switch verb {
		case "up":
			rows[i].Open = true
			if i > 0 {
				rows[i-1], rows[i] = rows[i], rows[i-1]
			}
		case "down":
			rows[i].Open = true
			if i < len(rows)-1 {
				rows[i+1], rows[i] = rows[i], rows[i+1]
			}
		case "remove":
			rows = slices.Delete(rows, i, i+1)
		}
		return rows, true
	}
	return rows, false
}

// kindKeys are the keys that make up a field's kind (its type, format, choices
// and so on); constraintKeys only make sense for some types. When a field's
// kind changes both go; when it does not, nothing the editor did not edit is
// touched.
var (
	kindKeys       = []string{"type", "format", "enum", "items", "x-hm-field", "x-media", "x-entity-schema"}
	constraintKeys = []string{"default", "const", "minLength", "maxLength", "pattern", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf", "minItems", "maxItems", "uniqueItems"}
)

// decodeProperty reads a property keeping numbers exact.
func decodeProperty(raw string) map[string]any {
	base := map[string]any{}
	if raw == "" {
		return base
	}
	if err := jsonx.Unmarshal([]byte(raw), &base, jsonx.ExactNumbers); err != nil || base == nil {
		return map[string]any{}
	}
	return base
}

// optionLines lists an enum one choice per line, as the editor shows it.
func optionLines(p map[string]any) string {
	enum, _ := p["enum"].([]any)
	lines := make([]string, 0, len(enum))
	for _, e := range enum {
		if n, ok := e.(jsontext.Value); ok {
			lines = append(lines, string(n))
			continue
		}
		lines = append(lines, fmt.Sprint(e))
	}
	return strings.Join(lines, "\n")
}

// scalarInto sets the keys of a scalar kind on into.
func scalarInto(kind string, into map[string]any) {
	switch kind {
	case "text":
		into["type"] = "string"
	case "textarea":
		into["type"], into["format"] = "string", "textarea"
	case "richtext":
		into["type"], into["format"] = "string", "richtext"
	case "html":
		into["type"], into["x-hm-field"] = "string", "html"
	case "number":
		into["type"] = "number"
	case "integer":
		into["type"] = "integer"
	case "boolean":
		into["type"] = "boolean"
	case "image":
		into["type"], into["format"], into["x-media"] = "string", "uri", true
	case "url":
		into["type"], into["format"] = "string", "uri"
	}
}

// buildProperty merges the edits of one row into the property it had, so every
// keyword the editor does not show (format, items.*, maxLength, pattern, enum
// values, x-*) survives a save. Only a changed kind rewrites the type keys.
// The second result is the catalog id of the row error, "" when there is none.
func buildProperty(f schemaField) (jsontext.Value, string) {
	base := decodeProperty(f.Raw)
	origKind := ""
	if f.Raw != "" {
		origKind = classify(base)
	}
	marshal := func() (jsontext.Value, string) {
		setText(base, "title", f.Title)
		setText(base, "description", f.Help)
		b, _ := jsonx.Marshal(base)
		return b, ""
	}
	if f.Kind == "custom" {
		return marshal()
	}
	if !isKind(fieldKinds, f.Kind) {
		return nil, msgSchemasErrKind
	}
	changed := f.Kind != origKind
	if changed {
		for _, k := range kindKeys {
			delete(base, k)
		}
		for _, k := range constraintKeys {
			delete(base, k)
		}
	}
	switch f.Kind {
	case "select":
		if changed || f.Options != optionLines(base) {
			var opts []any
			seen := map[string]bool{}
			for _, line := range strings.Split(f.Options, "\n") {
				if o := strings.TrimSpace(line); o != "" && !seen[o] {
					seen[o] = true
					opts = append(opts, o)
				}
			}
			if len(opts) == 0 {
				return nil, msgSchemasErrChoices
			}
			base["type"], base["enum"] = "string", opts
		}
	case "tags":
		if changed {
			base["type"], base["items"] = "array", map[string]any{"type": "string"}
		}
	case "reference":
		if f.Ref == "" {
			return nil, msgSchemasErrRef
		}
		if changed {
			base["type"], base["items"] = "array", map[string]any{"type": "string"}
		}
		base["x-entity-schema"] = f.Ref
	case "repeater":
		if !isKind(itemKinds, f.Item) {
			return nil, msgSchemasErrItem
		}
		items, _ := base["items"].(map[string]any)
		if changed || items == nil || classify(items) != f.Item {
			item := map[string]any{}
			scalarInto(f.Item, item)
			base["type"], base["items"] = "array", item
		}
	default:
		if changed {
			scalarInto(f.Kind, base)
		}
	}
	return marshal()
}

func setText(m map[string]any, k, v string) {
	if v != "" {
		m[k] = v
	} else {
		delete(m, k)
	}
}

// buildSchema writes the rows over base (the schema being edited), keeping its
// other top-level keys. Row errors are set on the rows.
func buildSchema(l i18n.Localizer, base jsontext.Value, rows []schemaField) (jsontext.Value, bool) {
	ok := true
	seen := map[string]bool{}
	var props bytes.Buffer
	var required []string
	props.WriteByte('{')
	for i := range rows {
		f := &rows[i]
		f.Err = ""
		switch {
		case !fieldNameRx.MatchString(f.Name):
			f.Err = l.T(msgSchemasErrFieldName)
		case seen[f.Name]:
			f.Err = l.T(msgSchemasErrFieldDup)
		}
		var prop jsontext.Value
		if f.Err == "" {
			var msg string
			if prop, msg = buildProperty(*f); msg != "" {
				f.Err = l.T(msg)
			}
		}
		if f.Err != "" {
			f.Open, ok = true, false
			continue
		}
		seen[f.Name] = true
		if props.Len() > 1 {
			props.WriteByte(',')
		}
		kb, _ := jsonx.Marshal(f.Name)
		props.Write(kb)
		props.WriteByte(':')
		props.Write(prop)
		if f.Required {
			required = append(required, f.Name)
		}
	}
	props.WriteByte('}')
	if !ok {
		return nil, false
	}
	keys, m := orderedProps(base)
	if m == nil {
		keys, m = nil, map[string]jsontext.Value{}
	}
	m["type"] = jsontext.Value(`"object"`)
	m["properties"] = props.Bytes()
	names := make([]string, 0, len(rows))
	for _, f := range rows {
		names = append(names, f.Name)
	}
	m["x-hm-order"], _ = jsonx.Marshal(names)
	if len(required) > 0 {
		m["required"], _ = jsonx.Marshal(required)
	} else {
		delete(m, "required")
	}
	for _, k := range []string{"type", "properties", "required", "x-hm-order"} {
		if _, has := m[k]; has && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	var out bytes.Buffer
	out.WriteByte('{')
	first := true
	for _, k := range keys {
		v, has := m[k]
		if !has {
			continue
		}
		if !first {
			out.WriteByte(',')
		}
		first = false
		kb, _ := jsonx.Marshal(k)
		out.Write(kb)
		out.WriteByte(':')
		out.Write(v)
	}
	out.WriteByte('}')
	return out.Bytes(), true
}

// ---- settings ------------------------------------------------------------

type schemaSettingsForm struct {
	URLPattern, ArchivePath, SitemapGroup, Aliases, ArchiveTitle, ArchiveCrumbLabel, ArchiveDescription, SchemaOrgType, Editor string
	// Structured data: attribute names, the term set address and the two node switches ("", "on", "off").
	ModifiedFrom, AuthorFrom, TermSetURL, EmitWebPage, EmitBreadcrumb string
	SectionPages, LocaleNeutral, Feed                                 bool
}

// feedHelp is the feed checkbox hint: the two addresses of the stored archive.
func (s schemaSettingsForm) feedHelp(l i18n.Localizer) string {
	if a := strings.TrimRight(strings.TrimSpace(s.ArchivePath), "/"); a != "" {
		return l.T(msgSchemasFeedAt, i18n.A("path", a))
	}
	return l.T(msgSchemasFeedUnset)
}

func settingsFormFrom(raw jsontext.Value) schemaSettingsForm {
	var st entity.SchemaURLSettings
	_ = jsonx.Unmarshal(raw, &st, jsonx.Stored)
	f := schemaSettingsForm{
		URLPattern: st.URLPattern, ArchivePath: st.ArchivePath, SitemapGroup: st.SitemapGroup, Aliases: strings.Join(st.Aliases, ", "),
		ArchiveTitle: st.ArchiveTitle, ArchiveCrumbLabel: st.ArchiveCrumbLabel, ArchiveDescription: st.ArchiveDescription, SchemaOrgType: st.SchemaOrgType, Editor: string(st.Editor),
		ModifiedFrom: string(st.ModifiedFrom), AuthorFrom: string(st.AuthorFrom), TermSetURL: string(st.TermSetURL),
		EmitWebPage: string(st.EmitWebPage), EmitBreadcrumb: string(st.EmitBreadcrumb),
		SectionPages: st.SectionPages, LocaleNeutral: st.IsLocaleNeutral(), Feed: bool(st.Feed),
	}
	return f
}

func settingsFormFromPost(r *http.Request) schemaSettingsForm {
	g := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	return schemaSettingsForm{
		URLPattern: g("url_pattern"), ArchivePath: g("archive_path"), SitemapGroup: g("sitemap_group"), Aliases: g("aliases"),
		ArchiveTitle: g("archive_title"), ArchiveCrumbLabel: g("archive_crumb_label"), ArchiveDescription: g("archive_description"), SchemaOrgType: g("schema_org_type"), Editor: g("editor"),
		ModifiedFrom: g("modified_from"), AuthorFrom: g("author_from"), TermSetURL: g("term_set_url"),
		EmitWebPage: g("emit_webpage"), EmitBreadcrumb: g("emit_breadcrumb"),
		SectionPages: r.PostFormValue("section_pages") == "true", LocaleNeutral: r.PostFormValue("locale_neutral") == "true",
		Feed: r.PostFormValue("feed") == "true",
	}
}

// settingsJSON writes the form over the existing settings (keeping keys the
// form does not edit, such as overrides) and checks it.
func (s schemaSettingsForm) settingsJSON(l i18n.Localizer, base jsontext.Value) (jsontext.Value, map[string]string) {
	errs := map[string]string{}
	m := map[string]jsontext.Value{}
	if len(base) > 0 {
		_ = jsonx.Unmarshal(base, &m, jsonx.Stored)
		if m == nil {
			m = map[string]jsontext.Value{}
		}
	}
	setStr := func(k, v string) {
		if v == "" {
			delete(m, k)
		} else {
			m[k], _ = jsonx.Marshal(v)
		}
	}
	setStr("url_pattern", s.URLPattern)
	setStr("archive_path", s.ArchivePath)
	setStr("sitemap_group", s.SitemapGroup)
	setStr("archive_title", s.ArchiveTitle)
	setStr("archive_crumb_label", s.ArchiveCrumbLabel)
	setStr("archive_description", s.ArchiveDescription)
	setStr("schema_org_type", s.SchemaOrgType)
	setStr("editor", s.Editor)
	setStr("modified_from", s.ModifiedFrom)
	setStr("author_from", s.AuthorFrom)
	setStr("term_set_url", s.TermSetURL)
	setStr("emit_webpage", s.EmitWebPage)
	setStr("emit_breadcrumb", s.EmitBreadcrumb)
	var aliases []string
	for _, a := range strings.Split(s.Aliases, ",") {
		if a = strings.TrimSpace(a); a != "" {
			aliases = append(aliases, a)
		}
	}
	if len(aliases) > 0 {
		m["aliases"], _ = jsonx.Marshal(aliases)
	} else {
		delete(m, "aliases")
	}
	if s.SectionPages {
		m["section_pages"] = jsontext.Value("true")
	} else {
		delete(m, "section_pages")
	}
	if s.LocaleNeutral {
		m["locale_neutral"] = jsontext.Value("true")
	} else {
		delete(m, "locale_neutral")
	}
	if s.Feed {
		m["feed"] = jsontext.Value("true")
	} else {
		delete(m, "feed")
	}
	if s.URLPattern != "" {
		if _, err := urlpattern.Parse(s.URLPattern); err != nil {
			errs["url_pattern"] = patternMessage(l, err)
		}
	}
	if s.ArchivePath != "" && !strings.HasPrefix(s.ArchivePath, "/") {
		errs["archive_path"] = l.T(msgSchemasErrArchiveSlash)
	}
	if s.SchemaOrgType != "" && !entity.IsAllowedSchemaOrgType(s.SchemaOrgType) {
		errs["schema_org_type"] = l.T(msgSchemasErrSchemaOrg)
	}
	if s.Editor != "" && s.Editor != entity.EditorPost {
		errs["editor"] = l.T(msgSchemasErrEditor)
	}
	out, _ := jsonx.Marshal(m)
	if len(errs) == 0 {
		if err := entity.ValidateSchemaSettingsForWrite(out); err != nil {
			errs[settingsFormKey(err)] = settingsMessage(l, err)
		}
	}
	return out, errs
}

// settingsMessage is a schema settings error for people, worded in l's language
// from the error's Code. The feed errors are plain sentences instead of naming
// the stored setting. An error without a Code passes through in English.
func settingsMessage(l i18n.Localizer, err error) string {
	msg := strings.TrimPrefix(err.Error(), entity.ErrInvalidSchema.Error()+": ")
	var se *entity.SettingsError
	if !errors.As(err, &se) {
		return sentence(msg)
	}
	arg := func(k string) i18n.Arg { return i18n.A(k, se.Args[k]) }
	switch se.Code {
	case entity.SettingsTooLong:
		max, _ := strconv.Atoi(se.Args["max"])
		return l.Plural(msgSchemasSetTooLong, max, arg("key"))
	case entity.SettingsEditorPerson:
		return l.T(msgSchemasSetEditorPerson, arg("editor"))
	case entity.SettingsEditorContent:
		return l.T(msgSchemasSetEditorBody, arg("editor"))
	case entity.SettingsAttrKey:
		return l.T(msgSchemasSetAttrKey, arg("key"))
	case entity.SettingsTermSetURL:
		return l.T(msgSchemasSetTermURL)
	case entity.SettingsNodeSwitch:
		return l.T(msgSchemasSetNodeSwitch, arg("key"), arg("on"), arg("off"))
	case entity.SettingsFeedArchive:
		return l.T(msgSchemasFeedNeedsArchive)
	case entity.SettingsFeedRoot:
		return l.T(msgSchemasFeedNotRoot)
	case entity.SettingsFeedBool:
		return l.T(msgSchemasFeedBool)
	case entity.SettingsFeedClashFeed:
		return l.T(msgSchemasFeedClashFeed, arg("name"), arg("path"))
	case entity.SettingsFeedClashArchive:
		return l.T(msgSchemasFeedClashArch, arg("name"), arg("path"))
	case entity.SettingsFeedClashEntry:
		return l.T(msgSchemasFeedClashEntry, arg("path"))
	}
	if se.Field == "feed" {
		return sentence(strings.TrimPrefix(se.Msg, "settings.feed: "))
	}
	return sentence(msg)
}

// settingsFormKey is the form field a schema settings error belongs to. The
// settings the form has no field of their own for are shown at the pattern.
func settingsFormKey(err error) string {
	var se *entity.SettingsError
	if errors.As(err, &se) {
		switch se.Field {
		case "archive_title", "archive_crumb_label", "archive_description", "archive_path", "aliases", "schema_org_type", "editor", "feed",
			"modified_from", "author_from", "term_set_url", "emit_webpage", "emit_breadcrumb":
			return se.Field
		}
	}
	return "url_pattern"
}

// patternMessage is a pattern error for people, worded in l's language from the
// error's Code. Anything else (a Render error) passes through in English.
func patternMessage(l i18n.Localizer, err error) string {
	var pe *urlpattern.PatternError
	if errors.As(err, &pe) {
		switch pe.Code {
		case urlpattern.PatternStartSlash:
			return l.T(msgSchemasPatternStartSlash)
		case urlpattern.PatternNeedsToken:
			return l.T(msgSchemasPatternNeedsToken)
		case urlpattern.PatternEmptySegment:
			return l.T(msgSchemasPatternEmptySeg)
		case urlpattern.PatternBadSegment:
			return l.T(msgSchemasPatternBadSeg, i18n.A("segment", strconv.Quote(pe.Arg)))
		case urlpattern.PatternDuplicateToken:
			return l.T(msgSchemasPatternDupToken, i18n.A("token", pe.Arg))
		case urlpattern.PatternTokenNotLast:
			return l.T(msgSchemasPatternTokenLast, i18n.A("token", pe.Arg))
		case urlpattern.PatternSlugAndPath:
			return l.T(msgSchemasPatternSlugPath)
		case urlpattern.PatternParentWithPath:
			return l.T(msgSchemasPatternParentPath)
		}
	}
	msg := err.Error()
	if i := strings.Index(msg, `": `); i >= 0 {
		msg = msg[i+3:]
	}
	return sentence(msg)
}

// handlePatternPreview answers the live preview next to the pattern field.
func (a *Admin) handlePatternPreview(w http.ResponseWriter, r *http.Request) {
	l := a.requestLocalizer(r)
	pat := strings.TrimSpace(r.URL.Query().Get("url_pattern"))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if pat == "" {
		fmt.Fprint(w, `<span class="hm-muted">`+html.EscapeString(l.T(msgSchemasBuiltinAddress))+`</span>`)
		return
	}
	p, err := urlpattern.Parse(pat)
	if err != nil {
		fmt.Fprintf(w, `<span class="hm-field__error">%s</span>`, html.EscapeString(patternMessage(l, err)))
		return
	}
	now := time.Now().In(a.siteLocation(r.Context()))
	v := urlpattern.Vars{Slug: "example-page", Parent: "section", Path: "section/example-page", Year: now.Format("2006"), Month: now.Format("01"), Day: now.Format("02")}
	out, err := urlpattern.Render(p, v)
	if err != nil {
		fmt.Fprintf(w, `<span class="hm-field__error">%s</span>`, html.EscapeString(patternMessage(l, err)))
		return
	}
	fmt.Fprintf(w, `%s <code>%s</code>`, html.EscapeString(l.T(msgSchemasExample)), html.EscapeString(out))
}

// ---- editor ----------------------------------------------------------------

type schemaForm struct {
	New, Builtin     bool
	ReadOnly         bool // a built-in type a site cannot change at all
	ID               string
	Name, Slug, Desc string
	Fields           []schemaField
	Settings         schemaSettingsForm
	JSON             string
	JSONErr          string
	Errors           map[string]string
	Summary          []ui.FieldError
	Kinds, Items     []kindChoice
	Refs             []string
	RefNames         map[string]string // schema slug -> name
	SchemaOrgTypes   []string
	Entities         int
	Actions          []ui.Button
	AddKind          string
	FocusOp          string // the move button to focus again after a reorder
	// BuiltinPostEditor is a built-in post type: it always opens the post editor.
	BuiltinPostEditor bool
	Comments          *schemaCommentsPanel // nil: no comment service or the site switch is off
	// Impact is the notice of a breaking change that was not confirmed yet.
	Impact *impactView
	// UsedBy is the card listing what uses the type as stored (nil: hidden).
	UsedBy *impactView
	// l is the language of the words the template methods build; the zero
	// value reads English.
	l i18n.Localizer
}

func (f *schemaForm) loc() i18n.Localizer {
	if f.l.IsZero() {
		return adminEnglish()
	}
	return f.l
}

// FeedHelp is the feed checkbox hint in the page's language.
func (f *schemaForm) FeedHelp() string { return f.Settings.feedHelp(f.loc()) }

// WebPageOptions are the choices of the schema's WebPage node: the default
// (named for the type the schema has now), print, or do not print. A stored
// value is selected as it is, so an untouched save keeps it.
func (f *schemaForm) WebPageOptions() []ui.Option {
	// Only a WebPage-typed schema prints the node by default; the generic
	// "page" type is a WebPage while no structured data type is set.
	// Annotations or a plugin builder decide the document type, so the label
	// does not guess.
	if _, hasBuilder := entity.LookupJSONLDBuilder(f.Slug); hasBuilder || strings.Contains(f.JSON, "x-schema-org-type") {
		return nodeSwitchOptions(f.loc(), f.Settings.EmitWebPage, f.loc().T(msgCommonDefault))
	}
	printed := f.Settings.SchemaOrgType == "WebPage" || (f.Settings.SchemaOrgType == "" && f.Slug == "page")
	return nodeSwitchOptions(f.loc(), f.Settings.EmitWebPage, defaultLabel(f.loc(), printed))
}

// BreadcrumbOptions are the choices of the schema's BreadcrumbList node. The
// list is printed by default.
func (f *schemaForm) BreadcrumbOptions() []ui.Option {
	return nodeSwitchOptions(f.loc(), f.Settings.EmitBreadcrumb, defaultLabel(f.loc(), true))
}

func defaultLabel(l i18n.Localizer, printed bool) string {
	if printed {
		return l.T(msgSchemasDefaultPrinted)
	}
	return l.T(msgSchemasDefaultNotPrinted)
}

func nodeSwitchOptions(l i18n.Localizer, current, defaultLabel string) []ui.Option {
	return []ui.Option{
		{Value: "", Label: defaultLabel, Selected: current != string(entity.NodeSwitchOn) && current != string(entity.NodeSwitchOff)},
		{Value: string(entity.NodeSwitchOn), Label: l.T(msgSchemasNodePrint), Selected: current == string(entity.NodeSwitchOn)},
		{Value: string(entity.NodeSwitchOff), Label: l.T(msgSchemasNodeNoPrint), Selected: current == string(entity.NodeSwitchOff)},
	}
}

// ModifiedFromOptions lists the date and datetime attributes.
func (f *schemaForm) ModifiedFromOptions() []ui.Option {
	return f.attributeOptions(f.Settings.ModifiedFrom, func(fld schemaField) (string, bool) {
		format, _ := decodeProperty(fld.Raw)["format"].(string)
		return fld.Name, format == "date" || format == "date-time"
	})
}

// AuthorFromOptions lists the reference attributes, then the text ones (the
// string fallback).
func (f *schemaForm) AuthorFromOptions() []ui.Option {
	return f.attributeOptions(f.Settings.AuthorFrom, func(fld schemaField) (string, bool) {
		switch fld.Kind {
		case "reference":
			if fld.Ref == "" {
				return fld.Name, true
			}
			target := f.RefNames[fld.Ref]
			if target == "" {
				target = fld.Ref
			}
			return fld.Name + " (" + target + ")", true
		case "text":
			return fld.Name, true
		}
		return "", false
	})
}

// attributeOptions is the empty choice, then the fields label accepts. A saved
// name that is no longer offered stays selectable so a save keeps it.
func (f *schemaForm) attributeOptions(current string, label func(schemaField) (string, bool)) []ui.Option {
	opts := []ui.Option{{Value: "", Label: f.loc().T(msgSchemasAttrNone), Selected: current == ""}}
	found := current == ""
	for _, fld := range f.Fields {
		text, ok := label(fld)
		if fld.Name == "" || !ok {
			continue
		}
		found = found || fld.Name == current
		opts = append(opts, ui.Option{Value: fld.Name, Label: text, Selected: fld.Name == current})
	}
	if !found {
		opts = append(opts, ui.Option{Value: current, Label: current, Selected: true})
	}
	return opts
}

// LockAttrs are the attributes of the name input: a built-in type keeps its name.
func (f *schemaForm) LockAttrs() map[string]string {
	if f.Builtin && !f.ReadOnly {
		return map[string]string{"autocomplete": "off", "readonly": "readonly"}
	}
	return map[string]string{"autocomplete": "off"}
}

// LockOnly is LockAttrs for a control that has no autocomplete.
func (f *schemaForm) LockOnly() map[string]string {
	if f.Builtin && !f.ReadOnly {
		return map[string]string{"readonly": "readonly"}
	}
	return nil
}

// lockBuiltin sets Builtin, ReadOnly and the Core rows for a built-in schema.
func (f *schemaForm) lockBuiltin(s *entity.EntitySchema) {
	f.Builtin = s.IsBuiltin
	f.BuiltinPostEditor = postEditors[s.Slug]
	f.ReadOnly = s.IsBuiltin && s.Slug != entity.PersonSchemaSlug
	if !f.Builtin || f.ReadOnly {
		return
	}
	for i := range f.Fields {
		f.Fields[i].Core = slices.Contains(entity.PersonCoreFields, f.Fields[i].Name)
	}
}

func (a *Admin) renderSchemaForm(w http.ResponseWriter, r *http.Request, status int, f *schemaForm) {
	v := a.NewView(w, r, "")
	l := v.localizer()
	f.l = l
	f.Kinds, f.Items, f.SchemaOrgTypes = kindChoices(l, fieldKinds), kindChoices(l, itemKinds), entity.AllowedSchemaOrgTypes
	f.Comments = a.schemaCommentsPanel(r, f.ID, f.Builtin)
	if f.UsedBy == nil && f.Impact == nil && !f.New && a.deps.Content.SchemaImpact != nil {
		// A re-render after an error keeps the dependents on the page. The
		// impact table already covers them when a change was refused.
		if id, err := uuid.Parse(f.ID); err == nil {
			if cur, err := a.deps.Content.Entities.GetSchema(r.Context(), id); err == nil {
				f.UsedBy = a.impactView(r, l, cur, nil, nil)
			}
		}
	}
	if list, err := a.deps.Content.Entities.ListSchemas(r.Context()); err == nil {
		f.RefNames = map[string]string{}
		for _, s := range list {
			f.Refs = append(f.Refs, s.Slug)
			f.RefNames[s.Slug] = s.Name
		}
	}
	if b := a.historyButton(r.Context(), "models", f.ID); b != nil && !f.New {
		f.Actions = append(f.Actions, *b)
	}
	for _, k := range []struct{ id, label string }{{"name", msgCommonName}, {"slug", msgSchemasSlug}, {"url_pattern", msgSchemasURLPattern}, {"archive_path", msgSchemasArchivePath}, {"feed", msgSchemasFeedShort}, {"aliases", msgSchemasOtherSlugs}, {"schema_org_type", msgSchemasStructuredType}, {"modified_from", msgSchemasModifiedFrom}, {"author_from", msgSchemasAuthorFrom}, {"term_set_url", msgSchemasTermSetURL}, {"emit_webpage", msgSchemasWebPageNode}, {"emit_breadcrumb", msgSchemasBreadcrumbNode}, {"editor", msgSchemasEditor}, {"archive_title", msgSchemasArchiveTitle}, {"archive_crumb_label", msgSchemasCrumbLabel}, {"archive_description", msgSchemasArchiveDescription}, {"schema_json", msgSchemasJSONSchema}, {"confirm_breaking", ""}} {
		if m := f.Errors[k.id]; m != "" {
			label := ""
			if k.label != "" {
				label = l.T(k.label)
			}
			if k.id == "confirm_breaking" {
				m = l.T(msgSchemasConfirmNeeded)
			}
			f.Summary = append(f.Summary, ui.FieldError{ID: k.id, Label: label, Message: m})
		}
	}
	for _, fld := range f.Fields {
		if fld.Err != "" {
			named := l.T(msgSchemasFieldNamed, i18n.A("name", fld.Name))
			f.Summary = append(f.Summary, ui.FieldError{ID: "f-" + fld.Key + "-name", Label: named, Message: fld.Err})
		}
	}
	title := f.Name
	if f.New {
		title = l.T(msgSchemasNewType)
	} else if title == "" {
		title = l.T(msgSchemasEditTitle)
	}
	if !f.New && !f.Builtin {
		del := a.adminPath + "/settings/types/" + f.ID + "/delete"
		f.Actions = []ui.Button{{Label: l.T(msgCommonDelete), Variant: "danger-text", Href: del, Attrs: map[string]string{
			"data-hm-confirm": l.T(msgSchemasDeleteConfirm), "data-hm-confirm-label": l.T(msgSchemasDeleteType), "data-hm-post": del, "data-hm-danger": ""}}}
	}
	v.Title = title
	v.Data = f
	v.Width = "narrow"
	v.Crumbs = a.areaCrumbs("types", Crumb{Label: title})
	a.Render(w, r, status, "schemas/edit", v)
}

func (a *Admin) handleSchemaNew(w http.ResponseWriter, r *http.Request) {
	if a.deps.Content.Entities == nil {
		a.unavailableT(w, r, msgSchemasUnavailable)
		return
	}
	a.renderSchemaForm(w, r, http.StatusOK, &schemaForm{New: true, JSON: "{\n  \"type\": \"object\",\n  \"properties\": {}\n}"})
}

// schemaNotFound is the 404 page of an entity type.
func (a *Admin) schemaNotFound(w http.ResponseWriter, r *http.Request) {
	a.errorBackT(w, r, http.StatusNotFound, msgSchemasNotFound, msgSchemasNotFoundBody, a.adminPath+"/settings/types", msgSchemasBack)
}

func (a *Admin) loadSchema(w http.ResponseWriter, r *http.Request) (*entity.EntitySchema, bool) {
	c := a.deps.Content
	id, ok := uuidParam(r, "id")
	if !ok || c.Entities == nil {
		a.schemaNotFound(w, r)
		return nil, false
	}
	s, err := c.Entities.GetSchema(r.Context(), id)
	if err != nil {
		if errors.Is(err, entity.ErrSchemaNotFound) {
			a.schemaNotFound(w, r)
		} else {
			a.serverErrorT(w, r, msgSchemasLoad, err)
		}
		return nil, false
	}
	return s, true
}

func prettyJSON(raw jsontext.Value) string {
	b, err := jsonx.IndentValue(raw)
	if err != nil {
		return string(raw)
	}
	return string(b)
}

func (a *Admin) handleSchemaEdit(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadSchema(w, r)
	if !ok {
		return
	}
	desc := ""
	if s.Description != nil {
		desc = *s.Description
	}
	f := &schemaForm{ID: s.ID.String(), Name: s.Name, Slug: s.Slug, Desc: desc, Fields: fieldRows(s.Schema), Settings: settingsFormFrom(s.Settings), JSON: prettyJSON(s.Schema)}
	f.lockBuiltin(s)
	if res, err := a.deps.Content.Entities.ListEntitiesWithOffset(r.Context(), &entity.ListEntitiesFilter{SchemaID: &s.ID}, &entity.OffsetPage{Page: 1, Limit: 1}); err == nil {
		f.Entities = res.Total
	}
	a.renderSchemaForm(w, r, http.StatusOK, f)
}

// schemaFormErr maps a write error onto the form; false when it is not fixable there.
func schemaFormErr(l i18n.Localizer, f *schemaForm, err error) bool {
	switch {
	case errors.Is(err, entity.ErrSlugAlreadyExists):
		f.Errors["slug"] = l.T(msgSchemasErrSlugTaken)
	case errors.Is(err, entity.ErrInvalidSchema):
		msg := settingsMessage(l, err)
		var se *entity.SettingsError
		switch {
		case errors.As(err, &se):
			f.Errors[settingsFormKey(err)] = msg
		default:
			f.Errors["schema_json"] = msg
			f.JSONErr = msg
		}
	default:
		return false
	}
	return true
}

func (a *Admin) readSchemaForm(r *http.Request, existing *entity.EntitySchema) *schemaForm {
	_ = r.ParseForm()
	l := a.requestLocalizer(r)
	f := &schemaForm{
		New: existing == nil, Name: strings.TrimSpace(r.PostFormValue("name")), Slug: strings.TrimSpace(r.PostFormValue("slug")), Desc: strings.TrimSpace(r.PostFormValue("description")),
		Fields: readFieldRows(r), Settings: settingsFormFromPost(r), JSON: r.PostFormValue("schema_json"), Errors: map[string]string{}, AddKind: r.PostFormValue("add_kind"),
	}
	if existing != nil {
		f.ID, f.Slug = existing.ID.String(), existing.Slug
		if existing.IsBuiltin {
			f.Name, f.Desc = existing.Name, ""
			if existing.Description != nil {
				f.Desc = *existing.Description
			}
		}
		f.lockBuiltin(existing)
	}
	if f.Name == "" {
		f.Errors["name"] = l.T(msgSchemasNameEmpty)
	} else if len([]rune(f.Name)) > 255 {
		f.Errors["name"] = l.T(msgSchemasNameLong)
	}
	return f
}

func (a *Admin) handleSchemaCreate(w http.ResponseWriter, r *http.Request) {
	c := a.deps.Content
	if c.Entities == nil {
		a.unavailableT(w, r, msgSchemasUnavailable)
		return
	}
	f := a.readSchemaForm(r, nil)
	op := r.PostFormValue("op")
	if rows, structural := applySchemaFieldOp(f.Fields, op, f.AddKind); structural {
		f.Fields = rows
		f.Errors = map[string]string{}
		if strings.HasPrefix(op, "up:") || strings.HasPrefix(op, "down:") {
			f.FocusOp = op
		}
		a.renderSchemaForm(w, r, http.StatusOK, f)
		return
	}
	a.saveSchema(w, r, f, nil, op == "save_json")
}

func (a *Admin) handleSchemaSave(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadSchema(w, r)
	if !ok {
		return
	}
	if s.IsBuiltin && s.Slug != entity.PersonSchemaSlug {
		a.errorBackT(w, r, http.StatusForbidden, msgSchemasBuiltinTitle, msgSchemasBuiltinNoChange, a.adminPath+"/settings/types/"+s.ID.String(), msgCommonBack)
		return
	}
	f := a.readSchemaForm(r, s)
	op := r.PostFormValue("op")
	if rows, structural := applySchemaFieldOp(f.Fields, op, f.AddKind); structural {
		f.Fields = rows
		f.Errors = map[string]string{}
		if strings.HasPrefix(op, "up:") || strings.HasPrefix(op, "down:") {
			f.FocusOp = op
		}
		a.renderSchemaForm(w, r, http.StatusOK, f)
		return
	}
	a.saveSchema(w, r, f, s, op == "save_json")
}

// saveSchema creates or updates from the posted form: the field list, or the
// JSON when useJSON.
func (a *Admin) saveSchema(w http.ResponseWriter, r *http.Request, f *schemaForm, existing *entity.EntitySchema, useJSON bool) {
	c := a.deps.Content
	l := a.requestLocalizer(r)
	var baseSchema, baseSettings jsontext.Value
	if existing != nil {
		baseSchema, baseSettings = existing.Schema, existing.Settings
	}
	settings, serrs := f.Settings.settingsJSON(l, baseSettings)
	for k, v := range serrs {
		f.Errors[k] = v
	}
	var schema jsontext.Value
	if useJSON {
		schema = jsontext.Value(strings.TrimSpace(f.JSON))
		if !jsonx.Valid(schema) {
			f.Errors["schema_json"] = l.T(msgSchemasErrJSON)
			f.JSONErr = f.Errors["schema_json"]
		}
	} else {
		var ok bool
		if schema, ok = buildSchema(l, baseSchema, f.Fields); !ok {
			f.Errors["fields"] = l.T(msgSchemasErrFields)
		}
	}
	if len(f.Errors) > 0 {
		a.renderSchemaForm(w, r, http.StatusUnprocessableEntity, f)
		return
	}
	confirmed := a.breakingGate(w, r, f, existing, schema, useJSON)
	if confirmed == gateRefused {
		return
	}
	var desc *string
	if f.Desc != "" {
		desc = &f.Desc
	}
	var saved *entity.EntitySchema
	var err error
	if existing == nil {
		saved, err = c.Entities.CreateSchema(r.Context(), &entity.CreateSchemaInput{Name: f.Name, Slug: f.Slug, Description: desc, Schema: schema, Settings: settings})
	} else {
		d := f.Desc
		saved, err = c.Entities.UpdateSchema(r.Context(), existing.ID, &entity.UpdateSchemaInput{Name: &f.Name, Description: &d, Schema: &schema, Settings: &settings})
	}
	if err != nil {
		if errors.Is(err, entity.ErrCannotModifyBuiltin) && existing != nil && existing.Slug == entity.PersonSchemaSlug {
			msg := sentence(strings.TrimPrefix(err.Error(), entity.ErrCannotModifyBuiltin.Error()+": "))
			if useJSON {
				f.Errors["schema_json"], f.JSONErr = msg, msg
			} else {
				f.Errors["fields"] = msg
			}
			a.renderSchemaForm(w, r, http.StatusUnprocessableEntity, f)
			return
		}
		if errors.Is(err, entity.ErrCannotModifyBuiltin) {
			a.errorT(w, r, http.StatusForbidden, msgSchemasBuiltinTitle, msgSchemasBuiltinNoChange)
			return
		}
		if errors.Is(err, entity.ErrSchemaNotFound) {
			a.schemaNotFound(w, r)
			return
		}
		if schemaFormErr(l, f, err) {
			if useJSON {
				f.Fields = fieldRows(schema)
			}
			a.renderSchemaForm(w, r, http.StatusUnprocessableEntity, f)
			return
		}
		a.serverErrorT(w, r, msgSchemasSaveFail, err)
		return
	}
	if existing == nil {
		a.audit(r, AuditContentTypeCreated, saved.Slug, map[string]any{"name": saved.Name})
		a.flashT(w, r, "success", msgSchemasCreated)
	} else {
		detail := map[string]any{"name": saved.Name, "changed": schemaChanged(existing, saved)}
		if confirmed == gateConfirmed {
			detail["breaking"] = true
			detail["from"], _ = entity.SchemaFingerprint(existing.Slug, existing.Schema)
			detail["to"], _ = entity.SchemaFingerprint(saved.Slug, saved.Schema)
		}
		a.audit(r, AuditContentTypeUpdated, saved.Slug, detail)
		a.flashT(w, r, "success", msgSchemasSaved)
	}
	Redirect(w, r, a.adminPath+"/settings/types/"+saved.ID.String())
}

// schemaChanged names the parts of an entity type that differ after a save.
func schemaChanged(was, now *entity.EntitySchema) []string {
	wasDesc, nowDesc := "", ""
	if was.Description != nil {
		wasDesc = *was.Description
	}
	if now.Description != nil {
		nowDesc = *now.Description
	}
	out := []string{}
	for _, c := range []struct {
		name string
		same bool
	}{
		{"name", was.Name == now.Name}, {"description", wasDesc == nowDesc},
		{"schema", string(was.Schema) == string(now.Schema)}, {"settings", string(was.Settings) == string(now.Settings)},
	} {
		if !c.same {
			out = append(out, c.name)
		}
	}
	return out
}

func (a *Admin) handleSchemaDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadSchema(w, r)
	if !ok {
		return
	}
	id := s.ID.String()
	if s.IsBuiltin {
		a.errorBackT(w, r, http.StatusForbidden, msgSchemasBuiltinTitle, msgSchemasBuiltinNoDelete, a.adminPath+"/settings/types", msgSchemasBack)
		return
	}
	l := a.requestLocalizer(r)
	a.renderConfirm(w, r, confirmData{Title: l.T(msgSchemasDeleteTitle, i18n.A("name", s.Name)), Message: l.T(msgSchemasDeleteMsg),
		Post: a.adminPath + "/settings/types/" + id + "/delete", Label: l.T(msgSchemasDeleteType), Back: a.adminPath + "/settings/types/" + id, Danger: true})
}

func (a *Admin) handleSchemaDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := uuidParam(r, "id")
	if !ok || a.deps.Content.Entities == nil {
		a.schemaNotFound(w, r)
		return
	}
	// Read first so the audit row can name the type; a failed read only drops the name.
	prev, _ := a.deps.Content.Entities.GetSchema(r.Context(), id)
	err := a.deps.Content.Entities.DeleteSchema(r.Context(), id)
	switch {
	case err == nil:
		if prev != nil {
			a.audit(r, AuditContentTypeDeleted, prev.Slug, map[string]any{"name": prev.Name})
		} else {
			a.audit(r, AuditContentTypeDeleted, id.String(), nil)
		}
		a.flashT(w, r, "success", msgSchemasDeleted)
		Redirect(w, r, a.adminPath+"/settings/types")
	case errors.Is(err, entity.ErrSchemaNotFound):
		a.schemaNotFound(w, r)
	case errors.Is(err, entity.ErrCannotDeleteBuiltin):
		a.errorBackT(w, r, http.StatusForbidden, msgSchemasBuiltinTitle, msgSchemasBuiltinNoDelete, a.adminPath+"/settings/types", msgSchemasBack)
	case errors.Is(err, entity.ErrSchemaInUse):
		a.flashT(w, r, "error", msgSchemasInUse)
		Redirect(w, r, a.adminPath+"/settings/types/"+id.String())
	default:
		a.serverErrorT(w, r, msgSchemasDeleteFail, err)
	}
}

var _ = uuid.Nil
