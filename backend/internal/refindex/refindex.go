// Package refindex keeps hatamoto_entry_refs: where each entry is used (reference
// attributes, menu items, theme settings fields). Leaf package: it must not import
// internal/entity, internal/menu or internal/packages, because they call it.
package refindex

// User kinds stored in hatamoto_entry_refs.user_kind.
const (
	KindEntity       = "entity"
	KindMenuItem     = "menu_item"
	KindThemeSetting = "theme_setting"
	// KindBuilderBlock is reserved: no source writes it yet.
	KindBuilderBlock = "builder_block"
	// KindEmbed marks the entry embeds (facts) of an entity; SyncEntitiesTx writes them from the extractor entity registers.
	KindEmbed = "embed"
)

// MaxRefsPerUser caps the references taken from one using entity, so a runaway
// attribute cannot fill the table.
const MaxRefsPerUser = 1000

// Ref is one reference value found in a user's attributes.
type Ref struct {
	// Path is where it sits: "related", "footer.fact", "ctas[1].page".
	Path string
	// Value is the raw reference: an entity id or a slug.
	Value string
}
