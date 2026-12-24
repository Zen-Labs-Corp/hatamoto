package menu

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ItemError is a mistake in an item list; its text is safe to show a client.
type ItemError struct{ msg string }

func (e *ItemError) Error() string { return e.msg }

func itemErr(format string, a ...any) error { return &ItemError{fmt.Sprintf(format, a...)} }

// ItemInput is one item of a whole-list replace (MCP menus_update, REST
// PUT /menus/{id}/items).
type ItemInput struct {
	Key          string `json:"key,omitempty" jsonschema:"optional id for the item, needed only when another item names it in parent_key"`
	ParentKey    string `json:"parent_key,omitempty" jsonschema:"key of a parent listed EARLIER in items"`
	Label        string `json:"label"`
	LinkType     string `json:"link_type" jsonschema:"entity, external, archive, custom or none (plain text, no link)"`
	EntityID     string `json:"entity_id,omitempty" jsonschema:"for link_type entity; an item without a target renders as plain text"`
	URL          string `json:"url,omitempty" jsonschema:"for external and custom links"`
	SchemaSlug   string `json:"schema_slug,omitempty" jsonschema:"for archive links"`
	OpenInNewTab bool   `json:"open_in_new_tab,omitzero"`
	CSSClasses   string `json:"css_classes,omitempty" jsonschema:"space separated CSS classes for the item, at most 10"`
	// Attrs holds preset ids the theme declares (style, color, badge, icon),
	// show_on (all, desktop or mobile) and the HTML id, title, aria_label and rel.
	Attrs *MenuItemAttrs `json:"attrs,omitempty"`
}

// PlanItems validates the whole list before the menu is touched. A nil
// list stays nil (items are left alone). The warnings name items that are
// accepted but render as plain text because they have no target; the slice is
// never nil.
func PlanItems(items []ItemInput) ([]ReplaceItem, []string, error) {
	warnings := []string{}
	if items == nil {
		return nil, warnings, nil
	}
	index := map[string]int{}
	out := make([]ReplaceItem, 0, len(items))
	for i, it := range items {
		p := ReplaceItem{Label: it.Label, LinkType: it.LinkType, OpenInNewTab: it.OpenInNewTab, Parent: -1}
		if strings.TrimSpace(it.Label) == "" {
			return nil, nil, itemErr("items[%d]: label is required", i)
		}
		if utf8.RuneCountInString(it.Label) > maxLabelLen {
			return nil, nil, itemErr("items[%d]: label must be at most %d characters", i, maxLabelLen)
		}
		if utf8.RuneCountInString(it.URL) > maxItemURLLen {
			return nil, nil, itemErr("items[%d]: url must be at most %d characters", i, maxItemURLLen)
		}
		if utf8.RuneCountInString(it.SchemaSlug) > MaxSlugLen {
			return nil, nil, itemErr("items[%d]: schema_slug must be at most %d characters", i, MaxSlugLen)
		}
		if !ValidLinkType(it.LinkType) {
			return nil, nil, itemErr("items[%d]: link_type must be entity, external, archive, custom or none", i)
		}
		if it.EntityID != "" {
			id, err := uuid.Parse(it.EntityID)
			if err != nil {
				return nil, nil, itemErr("items[%d].entity_id must be a UUID", i)
			}
			p.EntityID = &id
		}
		if it.LinkType == LinkTypeExternal && it.URL == "" {
			return nil, nil, itemErr("items[%d]: external links need url", i)
		}
		if itemMissingTarget(it) {
			warnings = append(warnings, fmt.Sprintf("items[%d] %q: no target, it renders as plain text", i, it.Label))
		}
		if it.Attrs != nil {
			if err := it.Attrs.Validate(); err != nil {
				return nil, nil, itemErr("items[%d]: %v", i, err)
			}
			p.Attrs = it.Attrs.Normalize()
		}
		if it.CSSClasses != "" {
			classes, err := ValidateCSSClasses(it.CSSClasses)
			if err != nil {
				return nil, nil, itemErr("items[%d]: %v", i, err)
			}
			p.CSSClasses = &classes
		}
		if it.URL != "" {
			p.URL = &it.URL
		}
		if it.SchemaSlug != "" {
			p.SchemaSlug = &it.SchemaSlug
		}
		if it.ParentKey != "" {
			parent, ok := index[it.ParentKey]
			if !ok {
				return nil, nil, itemErr("items[%d]: parent_key %q must be the key of an earlier item", i, it.ParentKey)
			}
			p.Parent = parent
		}
		if it.Key != "" {
			index[it.Key] = i
		}
		out = append(out, p)
	}
	return out, warnings, nil
}

// itemMissingTarget reports a link type that needs a target the item lacks.
// External links without a url are rejected earlier; "none" is never flagged.
func itemMissingTarget(it ItemInput) bool {
	switch it.LinkType {
	case LinkTypeEntity:
		return it.EntityID == ""
	case LinkTypeArchive:
		return it.SchemaSlug == "" && it.URL == ""
	case LinkTypeCustom:
		return it.URL == ""
	}
	return false
}
