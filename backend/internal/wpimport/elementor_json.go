package wpimport

import (
	"errors"
	"strings"

	"hatamoto.dev/core/internal/jsonx"
)

const (
	elementorDataKey      = "_elementor_data"
	elementorEditModeKey  = "_elementor_edit_mode"
	maxElementorDataBytes = 8 << 20 // one page's _elementor_data
	maxElementorDepth     = 64      // JSON nesting (objects+arrays), checked on bytes before decoding
	maxElementorElements  = 5000    // elements (sections, columns, containers, widgets) per page
)

// elElement is one node of an Elementor page tree.
type elElement struct {
	ID         string
	ElType     string // section | column | container | widget
	WidgetType string
	IsInner    bool
	Settings   map[string]any // [] in JSON when empty: both are read
	Elements   []elElement
}

// elWire is the decoded JSON shape; settings may be an object or [].
type elWire struct {
	ID         string   `json:"id"`
	ElType     string   `json:"elType"`
	WidgetType string   `json:"widgetType"`
	IsInner    any      `json:"isInner"` // a flag, but stored as "1", "" or null on some sites
	Settings   any      `json:"settings"`
	Styles     any      `json:"styles"`
	Elements   []elWire `json:"elements"`
}

var errElementorShape = errors.New("elementor data: unexpected shape")

// parseElementorData reads _elementor_data. An error (not JSON, too big, too
// deep, too many elements) means "use the HTML route"; "" and "[]" give nil.
func parseElementorData(raw string) ([]elElement, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil, nil
	}
	if len(raw) > maxElementorDataBytes {
		return nil, errors.New("elementor data: too large")
	}
	b := []byte(raw)
	if jsonDepth(b) > maxElementorDepth {
		return nil, errors.New("elementor data: nested too deep")
	}
	var wire []elWire
	if err := jsonx.Unmarshal(b, &wire, jsonx.StoredLoose); err != nil {
		return nil, err
	}
	count := 0
	return convertElWire(wire, &count)
}

func convertElWire(in []elWire, count *int) ([]elElement, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]elElement, 0, len(in))
	for _, w := range in {
		*count++
		if *count > maxElementorElements {
			return nil, errors.New("elementor data: too many elements")
		}
		e := elElement{ID: w.ID, ElType: w.ElType, WidgetType: w.WidgetType, IsInner: elFlag(w.IsInner)}
		switch s := w.Settings.(type) {
		case nil:
		case map[string]any:
			e.Settings = s
			if elAtomicType(w.ElType) || elAtomicType(w.WidgetType) {
				e.Settings, _ = elUnwrap(s, 0).(map[string]any)
			}
		case []any:
			if len(s) != 0 {
				return nil, errElementorShape
			}
		default:
			return nil, errElementorShape
		}
		if elAtomicType(w.ElType) { // a box of Elementor 4, read as a container
			e.Settings = elAtomicBox(w.ElType, w.Styles)
			e.ElType = "container"
		}
		kids, err := convertElWire(w.Elements, count)
		if err != nil {
			return nil, err
		}
		e.Elements = kids
		out = append(out, e)
	}
	return out, nil
}

// elFlag reads a flag of any JSON type. One odd value must not cost the page:
// the layout was given up, and the page came out empty.
func elFlag(v any) bool {
	switch f := v.(type) {
	case bool:
		return f
	case string:
		return f == "1" || f == "true" || f == "yes"
	case float64:
		return f != 0
	}
	return false
}

// jsonDepth is the bracket depth of b outside strings. It stops counting past
// maxElementorDepth so hostile input costs at most one pass.
func jsonDepth(b []byte) int {
	depth, max := 0, 0
	inStr, esc := false, false
	for _, c := range b {
		if inStr {
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{', '[':
			depth++
			if depth > max {
				max = depth
			}
			if max > maxElementorDepth {
				return max
			}
		case '}', ']':
			depth--
		}
	}
	return max
}

// builtWithElementor mirrors Elementor's own check: _elementor_data counts only
// while _elementor_edit_mode is "builder" (switching back to the WordPress
// editor removes the mode and leaves the data behind).
func builtWithElementor(meta map[string]string) bool {
	return meta[elementorEditModeKey] == "builder"
}
