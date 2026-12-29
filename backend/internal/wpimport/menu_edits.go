package wpimport

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
)

// menuPrint is the fingerprint of what an owner can change in a menu: its name
// and its items with their order and nesting. Its location is left out, as
// placing a menu is not an edit of it.
func menuPrint(m *menu.Menu) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q", m.Name)
	var walk func(items []*menu.MenuItem, depth int)
	walk = func(items []*menu.MenuItem, depth int) {
		for _, it := range items {
			str := func(s *string) string {
				if s == nil {
					return ""
				}
				return *s
			}
			entity := ""
			if it.EntityID != nil {
				entity = it.EntityID.String()
			}
			attrs, _ := jsonx.Marshal(it.Attrs)
			fmt.Fprintf(h, "\n%d %q %q %q %q %q %t %q %s", depth, it.Label, it.LinkType, entity, str(it.URL), str(it.SchemaSlug), it.OpenInNewTab, str(it.CSSClasses), attrs)
			walk(it.Children, depth+1)
		}
	}
	walk(m.Items, 0)
	return hex.EncodeToString(h.Sum(nil))
}

func countMenuItems(items []*menu.MenuItem) int {
	n := len(items)
	for _, it := range items {
		n += countMenuItems(it.Children)
	}
	return n
}
