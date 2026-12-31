package admin

import (
	"context"

	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
)

// entryListType is the built-in section that lists entries of a content type
// (contract: section entry_list). Its form offers the content types and the
// attributes of the chosen type as selects.
const entryListType = "entry_list"

// entryListSchemas lists the content types an entry_list can show: every
// schema except the built-in block and theme part types. nil when the entity
// service is not wired or fails (the fields stay text inputs).
func (a *Admin) entryListSchemas(ctx context.Context) []*entity.EntitySchema {
	if a.deps.Content.Entities == nil {
		return nil
	}
	list, err := a.deps.Content.Entities.ListSchemas(ctx)
	if err != nil {
		return nil
	}
	out := make([]*entity.EntitySchema, 0, len(list))
	for _, sc := range list {
		if !entity.IsReuseSchema(sc) {
			out = append(out, sc)
		}
	}
	return out
}

// componentChoices are the select options of a section form; only entry_list
// has any: "schema" <- content types (value slug, label name), "filterAttr" <-
// schemaform.FilterAttrs of the stored type (value key, label label). nil for
// every other type.
func (a *Admin) componentChoices(ctx context.Context, def ThemeSection, content map[string]any) map[string][]schemaform.Choice {
	if def.Type != entryListType {
		return nil
	}
	list := a.entryListSchemas(ctx)
	if len(list) == 0 {
		return nil
	}
	choices := map[string][]schemaform.Choice{}
	stored, _ := content["schema"].(string)
	for _, sc := range list {
		choices["schema"] = append(choices["schema"], schemaform.Choice{Value: sc.Slug, Label: sc.Name})
		if sc.Slug != stored {
			continue
		}
		for _, at := range schemaform.FilterAttrs(sc.Schema) {
			choices["filterAttr"] = append(choices["filterAttr"], schemaform.Choice{Value: at.Key, Label: at.Label})
		}
	}
	return choices
}

// Admin text of the builder's entry list replies.
var (
	msgBuilderMenuOrderType   = i18n.AM("admin.builder.menu_order_type", "Menu order needs a content type that can be reordered. Choose a content type or another order.")
	msgBuilderPickContentType = i18n.AM("admin.builder.pick_content_type", "Select a content type")
	msgBuilderAnyAttribute    = i18n.AM("admin.builder.any_attribute", "Any attribute")
)

// componentUI are the placeholders of the entry_list selects: the empty option
// of "filterAttr" is how the filter is cleared, so it says so. nil for every
// other type.
func componentUI(l i18n.Localizer, def ThemeSection) map[string]schemaform.UIHint {
	if def.Type != entryListType {
		return nil
	}
	return map[string]schemaform.UIHint{
		"schema":     {Placeholder: l.T(msgBuilderPickContentType)},
		"filterAttr": {Placeholder: l.T(msgBuilderAnyAttribute)},
	}
}

// entryListOrderErr is the refusal of order "menu_order" for a content type
// that cannot be reordered (unknown, unset, or a built-in block or theme
// part). "" when the order is fine or the types cannot be listed (render then
// falls back to newest).
func (a *Admin) entryListOrderErr(ctx context.Context, content map[string]any) string {
	if o, _ := content["order"].(string); o != "menu_order" {
		return ""
	}
	if a.deps.Content.Entities == nil {
		return ""
	}
	list, err := a.deps.Content.Entities.ListSchemas(ctx)
	if err != nil {
		return ""
	}
	slug, _ := content["schema"].(string)
	for _, sc := range list {
		if sc.Slug == slug && !entity.IsReuseSchema(sc) {
			return ""
		}
	}
	return a.ctxLocalizer(ctx).T(msgBuilderMenuOrderType)
}

// entryListTypeChanged reports whether an entry_list's content type differs
// between prev and content.
func entryListTypeChanged(def ThemeSection, prev, content map[string]any) bool {
	if def.Type != entryListType {
		return false
	}
	was, _ := prev["schema"].(string)
	now, _ := content["schema"].(string)
	return was != now
}
