package render

import (
	"fmt"
	"math"

	"hatamoto.dev/core/internal/i18n"
)

// englishLocalizer prints the English catalog text: views that never got a
// localizer (tests, pages outside the server's view path) fall back to it.
var englishLocalizer = i18n.NewResolver(i18n.Public(), nil).For("")

// trFunc is the "tr" template func: {{tr . "core.x"}}, {{tr . "core.x" "label" .Name}},
// {{tr . "core.items" 3}} (a leading integer is the count). The result is plain
// text: html/template escapes it where it is printed.
func trFunc(v any, id string, args ...any) string {
	l := localizerOf(v)
	if len(args) > 0 {
		if n, ok := trCount(args[0]); ok {
			return l.Plural(id, n, trArgs(args[1:])...)
		}
	}
	return l.T(id, trArgs(args)...)
}

// trDataFunc is the "trData" template func for script strings: the owner or
// pack text of id for the page locale with placeholders left for the script,
// or "" when the English text applies (the script keeps its English default,
// so English pages carry no attribute).
func trDataFunc(v any, id string) string {
	text, _ := localizerOf(v).Text(id)
	return text
}

func trCount(a any) (int, bool) {
	switch n := a.(type) {
	case int:
		return n, true
	case int8:
		return int(n), true
	case int16:
		return int(n), true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case uint:
		return int(n), true
	case uint8:
		return int(n), true
	case uint16:
		return int(n), true
	case uint32:
		return int(n), true
	case uint64:
		return int(n), true
	case float32:
		return wholeCount(float64(n))
	case float64:
		return wholeCount(n)
	}
	return 0, false
}

func wholeCount(f float64) (int, bool) {
	if f != math.Trunc(f) || f < math.MinInt32 || f > math.MaxInt32 {
		return 0, false
	}
	return int(f), true
}

// trArgs reads name, value pairs. An odd trailing arg or a non-string name is
// ignored, like the "t" func.
func trArgs(args []any) []i18n.Arg {
	if len(args) < 2 {
		return nil
	}
	out := make([]i18n.Arg, 0, len(args)/2)
	for i := 0; i+1 < len(args); i += 2 {
		name, ok := args[i].(string)
		if !ok {
			continue
		}
		val, ok := args[i+1].(string)
		if !ok {
			val = fmt.Sprint(args[i+1])
		}
		out = append(out, i18n.A(name, val))
	}
	return out
}

// localizerOf reads the page localizer from a layout dot, a section dot, a
// sectionPage or a dict with a "Localizer" entry.
func localizerOf(v any) i18n.Localizer {
	var l i18n.Localizer
	switch p := v.(type) {
	case *pageData:
		if p != nil {
			l = p.Localizer
		}
	case pageData:
		l = p.Localizer
	case *PageView:
		if p != nil {
			l = p.Localizer
		}
	case PageView:
		l = p.Localizer
	case *preparedSection:
		if p != nil {
			l = p.Page.Localizer
		}
	case preparedSection:
		l = p.Page.Localizer
	case *sectionPage:
		if p != nil {
			l = p.Localizer
		}
	case sectionPage:
		l = p.Localizer
	case map[string]any:
		l, _ = p["Localizer"].(i18n.Localizer)
	}
	if l.IsZero() {
		return englishLocalizer
	}
	return l
}
