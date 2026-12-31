package render

import (
	"html"
	"log/slog"
	"strconv"
	"strings"

	nethtml "golang.org/x/net/html"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	xnumber "golang.org/x/text/number"

	"hatamoto.dev/core/internal/entity"
)

// factDateLayout is the layout of a Fact block with format "date".
const factDateLayout = "2 January 2006"

// factState is the per-render memo of fact targets: the attributes each asked
// entry resolved to and the warnings already logged. It lives on the root view
// of a render and is allocated at the first fact.
type factState struct {
	// attrs maps an entry id to its attributes; absent for a target that resolved to nothing.
	attrs map[string]map[string]any
	// asked maps an entry id asked of the resolver to whether the lookup succeeded.
	asked map[string]bool
	// warned holds the warning keys already logged (entry, or entry|field).
	warned map[string]bool
}

// setFactRoot wires v as the root of its render's fact state: the resolver is
// the engine's data source when it implements FactResolver. It must run before
// the view is copied into the page data, so every copy shares the root.
func (e *Engine) setFactRoot(v *PageView) {
	v.factRoot, v.factLog = v, e.log
	v.factSrc, _ = e.opts.Data.(FactResolver)
	v.facts = nil
}

// factStateOf returns the render's state on the root view, allocating it on first use.
func factStateOf(v *PageView) (*factState, *PageView) {
	root := v.factRoot
	if root == nil {
		root = v
	}
	if root.facts == nil {
		root.facts = &factState{attrs: map[string]map[string]any{}, asked: map[string]bool{}, warned: map[string]bool{}}
	}
	return root.facts, root
}

// lookup resolves the ids not asked yet in one FactEntries call. A failed
// lookup leaves them all absent for the rest of the render.
func (st *factState) lookup(v, root *PageView, ids []string) {
	var fresh []string
	for _, id := range ids {
		if _, seen := st.asked[id]; !seen {
			st.asked[id] = root.factSrc != nil
			fresh = append(fresh, id)
		}
	}
	if len(fresh) == 0 || root.factSrc == nil {
		return
	}
	got, ok := root.factSrc.FactEntries(fresh, v.Locale)
	for _, id := range fresh {
		st.asked[id] = ok
	}
	if !ok {
		return
	}
	for id, a := range got {
		st.attrs[id] = a
	}
}

// warn logs msg once per key per render; a view without a logger logs nothing.
func (st *factState) warn(root, v *PageView, key, entry, field string) {
	if st.warned[key] {
		return
	}
	st.warned[key] = true
	if root.factLog != nil {
		root.factLog.Warn("render: fact target missing", slog.String("entry", logSafe(entry)), slog.String("field", logSafe(field)), slog.String("path", logSafe(v.Path)))
	}
}

// logSafe makes a stored or request-derived value fit for one log line: line
// breaks are removed (no forged entries), other control characters are
// escaped by quoting, and the length is capped.
func logSafe(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\n", " "), "\r", " ")
	if len(s) > 200 {
		s = strings.ToValidUTF8(s[:200], "") + "..."
	}
	return strconv.Quote(s)
}

// factRaw returns the scalar attribute value at entry.field and ok=false on a
// miss, warning once per key per render. A target that failed to load (the
// resolver reported an error) or a render without a resolver misses silently;
// an empty string is a hit.
func factRaw(v *PageView, entry, field string) (any, bool) {
	if v == nil {
		return nil, false
	}
	st, root := factStateOf(v)
	st.lookup(v, root, []string{entry})
	attrs, found := st.attrs[entry]
	if !found {
		if st.asked[entry] {
			st.warn(root, v, entry, entry, field)
		}
		return nil, false
	}
	var cur any = attrs
	for seg := range strings.SplitSeq(field, ".") {
		m, isMap := cur.(map[string]any)
		if !isMap {
			cur = nil
			break
		}
		cur = m[seg]
	}
	switch cur.(type) {
	case string, bool, float64, int, int64:
		return cur, true
	}
	st.warn(root, v, entry+"|"+field, entry, field)
	return nil, false
}

// factText is a scalar as text with attrPath semantics.
func factText(raw any) string { return attrPath(map[string]any{"v": raw}, "v") }

// factValue is factRaw as text, as a rich-text fact span shows it.
func factValue(v *PageView, entry, field string) (string, bool) {
	raw, ok := factRaw(v, entry, field)
	if !ok {
		return "", false
	}
	return factText(raw), true
}

// formatFact formats a raw attribute value for the Fact block: "text" (the
// default), "number" (grouped and separated for the page locale; a value that
// is not a number stays text) or "date" (a calendar date, English month names).
func formatFact(v *PageView, raw any, format string) string {
	txt := factText(raw)
	switch format {
	case "number":
		var f float64
		var plain string // the number as plain decimal text, which sets the fraction digits
		switch x := raw.(type) {
		case float64:
			f = x
		case int:
			f = float64(x)
		case int64:
			f = float64(x)
		case string:
			p, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
			if err != nil {
				return txt
			}
			f = p
			if t := strings.TrimSpace(x); !strings.ContainsAny(t, "eE") {
				plain = t
			}
		default:
			return txt
		}
		tag := language.English
		if v != nil && v.Locale != "" {
			if t, err := language.Parse(v.Locale); err == nil {
				tag = t
			}
		}
		if plain == "" {
			plain = strconv.FormatFloat(f, 'f', -1, 64)
		}
		frac := 0
		if _, after, found := strings.Cut(plain, "."); found {
			frac = len(after)
		}
		return message.NewPrinter(tag).Sprint(xnumber.Decimal(f, xnumber.MinFractionDigits(frac), xnumber.MaxFractionDigits(frac)))
	case "date":
		if d := formatDate(txt, factDateLayout); d != "" {
			return d
		}
	}
	return txt
}

// expandFacts replaces each fact span of sanitised rich text with its escaped
// current value, or removes it when there is none. Text without a fact span is
// returned as is (no allocation, no lookup). A nil view (no page data) and the
// canvas keep the stored spans: the canvas compares output to the stored text.
func expandFacts(s string, v *PageView) string {
	if v == nil || v.Canvas || !strings.Contains(s, entity.FactEntryAttr) {
		return s
	}
	spans := entity.FactSpans(s)
	if len(spans) == 0 {
		return s
	}
	st, root := factStateOf(v)
	ids := make([]string, len(spans))
	for i, r := range spans {
		ids[i] = r.Entry
	}
	st.lookup(v, root, ids)

	var b strings.Builder
	b.Grow(len(s))
	z := nethtml.NewTokenizer(strings.NewReader(s))
	for {
		tt := z.Next()
		if tt == nethtml.ErrorToken {
			return b.String()
		}
		raw := z.Raw()
		if tt == nethtml.StartTagToken || tt == nethtml.SelfClosingTagToken {
			if ref, ok := factSpanOf(z); ok {
				if val, found := factValue(v, ref.Entry, ref.Field); found && val != "" {
					b.WriteString(`<span class="` + entity.FactClass + `">`)
					b.WriteString(html.EscapeString(val))
					b.WriteString(`</span>`)
				}
				if tt == nethtml.StartTagToken {
					b.Write(skipSpan(z))
				}
				continue
			}
		}
		b.Write(raw)
	}
}

// factSpanOf reports whether the tag the tokenizer is on is a valid fact span.
func factSpanOf(z *nethtml.Tokenizer) (entity.FactRef, bool) {
	name, hasAttr := z.TagName()
	if !hasAttr || string(name) != "span" {
		return entity.FactRef{}, false
	}
	var entry, field string
	for {
		k, val, more := z.TagAttr()
		switch string(k) {
		case entity.FactEntryAttr:
			entry = string(val)
		case entity.FactFieldAttr:
			field = string(val)
		}
		if !more {
			break
		}
	}
	if !entity.ValidFactEntry(entry) || !entity.ValidFactField(field) {
		return entity.FactRef{}, false
	}
	return entity.FactRef{Entry: strings.ToLower(entry), Field: field}, true
}

// skipSpan consumes the span just opened. An unmatched end tag belongs to an
// enclosing element: return it to the caller so an unclosed fact cannot eat
// the rest of the field. Track nested markup so its end tags stay inside.
func skipSpan(z *nethtml.Tokenizer) []byte {
	stack := []string{"span"}
	for len(stack) > 0 {
		switch z.Next() {
		case nethtml.ErrorToken:
			return nil
		case nethtml.StartTagToken:
			if name, _ := z.TagName(); !voidElements[string(name)] {
				stack = append(stack, string(name))
			}
		case nethtml.EndTagToken:
			name, _ := z.TagName()
			i := len(stack) - 1
			for i >= 0 && stack[i] != string(name) {
				i--
			}
			if i < 0 {
				return z.Raw()
			}
			stack = stack[:i]
		}
	}
	return nil
}
