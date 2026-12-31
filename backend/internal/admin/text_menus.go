package admin

import "hatamoto.dev/core/internal/i18n"

// Admin text used only by the menu templates: no Go carrier, so these blank
// declarations keep the catalog extractor seeing the ids.
var (
	_ = i18n.AM("admin.menus.create_menu", "Create menu")
	_ = i18n.AM("admin.menus.location_help", "Where your theme shows this menu. Themes can add their own locations.")
	_ = i18n.AM("admin.menus.edit_menu", "Edit menu")
	_ = i18n.AM("admin.menus.items", "Items")
	_ = i18n.AM("admin.menus.items_help", "Reorder with the buttons or by dragging. Indent an item to make it a sub-item of the one above. Nothing changes on your site until you save the menu.")
	_ = i18n.AM("admin.menus.no_items", "This menu has no items")
	_ = i18n.AM("admin.menus.no_items_body", "Add the first item below.")
	_ = i18n.AM("admin.menus.new_item_links_to", "New item links to")
	_ = i18n.AM("admin.menus.add_item", "Add item")
	_ = i18n.AM("admin.menus.move_to", "Move to")
	_ = i18n.AM("admin.menus.choose_where", "Choose where")
	_ = i18n.AM("admin.menus.top_level", "Top level")
	_ = i18n.AM("admin.menus.moveto_help", "Choose a place here, then use Move to in the actions menu of the item to move. Its sub-items go with it.")
	_ = i18n.AM("admin.menus.undo", "Undo")
	_ = i18n.AM("admin.menus.redo", "Redo")
	_ = i18n.AM("admin.menus.discard", "Discard changes")
)
