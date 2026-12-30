package render

import (
	"strings"

	"hatamoto.dev/core/internal/entity"
)

// factCanvasPlaceholder is what the canvas shows for a Fact block with no value,
// so the editor can still select it; the public page shows nothing.
const factCanvasPlaceholder = "Fact (no value)"

func init() {
	// fact shows one field of an entry as "label: value"; a missing, unpublished or
	// empty target renders nothing publicly.
	registerWidget("fact", func(w *widgetCtx) (any, error) {
		label := str(w.P, "label")
		val := ""
		entry, field := str(w.P, "entry"), str(w.P, "field")
		if entity.ValidFactEntry(entry) && entity.ValidFactField(field) {
			if raw, ok := factRaw(w.View, strings.ToLower(entry), field); ok {
				val = formatFact(w.View, raw, str(w.P, "format"))
			}
		}
		if val == "" {
			if !w.Canvas {
				return nil, errWidgetEmpty
			}
			val = factCanvasPlaceholder
		}
		return struct{ Label, Value string }{label, val}, nil
	})
}
