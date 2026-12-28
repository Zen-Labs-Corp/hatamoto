package i18n

import (
	"fmt"
	"math"
)

// TemplateText is the body of a template "tr" func: {{tr . "id"}},
// {{tr . "id" "label" .Name}}, {{tr . "id" 3}} (a leading integer is the
// count). The result is plain text: html/template escapes it where printed.
func TemplateText(l Localizer, id string, args ...any) string {
	if len(args) > 0 {
		if n, ok := tmplCount(args[0]); ok {
			return l.Plural(id, n, tmplArgs(args[1:])...)
		}
	}
	return l.T(id, tmplArgs(args)...)
}

func tmplCount(a any) (int, bool) {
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

// tmplArgs reads name, value pairs. An odd trailing arg or a non-string name
// is ignored; a non-string value is printed with fmt.Sprint.
func tmplArgs(args []any) []Arg {
	if len(args) < 2 {
		return nil
	}
	out := make([]Arg, 0, len(args)/2)
	for i := 0; i+1 < len(args); i += 2 {
		name, ok := args[i].(string)
		if !ok {
			continue
		}
		val, ok := args[i+1].(string)
		if !ok {
			val = fmt.Sprint(args[i+1])
		}
		out = append(out, A(name, val))
	}
	return out
}
