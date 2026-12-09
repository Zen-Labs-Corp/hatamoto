package wpimport

import "strings"

// quadMenuLayout returns "column" or "widget" when the _menu_item_quadmenu
// meta marks a QuadMenu layout item, "" otherwise. The value is untrusted.
func quadMenuLayout(meta string) string {
	if meta == "" {
		return ""
	}
	kind := ""
	if strings.HasPrefix(meta, "a:") {
		if v, err := phpUnserialize(meta); err == nil {
			kind = phpText(v, "quadmenu")
		}
	}
	if kind == "" { // malformed array: match the serialised pair itself
		for _, k := range []string{"column", "widget"} {
			if strings.Contains(meta, `"quadmenu";s:6:"`+k+`"`) {
				kind = k
			}
		}
	}
	if kind == "column" || kind == "widget" {
		return kind
	}
	return ""
}
