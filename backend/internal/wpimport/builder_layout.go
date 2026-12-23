package wpimport

import (
	"math"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/jsonx"
)

// How a page layout was read.
const (
	RouteJSON = "json" // the builder's own data (Elementor _elementor_data in a WXR export)
	RouteHTML = "html" // rendered HTML only: the layout is approximated
)

// layoutMaxNodes leaves room under builder.MaxNodes (1000) for wrappers added late.
const layoutMaxNodes = 900

// layoutMaxRichText caps one richtext node (entity richtext max is 100000 after sanitising).
const layoutMaxRichText = 90000

// layoutIDMax caps the readable part of an id; builder.ValidID allows 64 and a
// "-N" repeat suffix needs the rest.
const layoutIDMax = 56

// layoutSpaceTolerancePx is how far a pixel value may sit from a space step and still snap.
const layoutSpaceTolerancePx = 2

// layoutMaxPx is the largest pixel value kept (4 integer digits).
const layoutMaxPx = 9999

// layoutEnv resolves what a layout refers to. The zero value (Scan) resolves nothing.
type layoutEnv struct {
	media    func(raw string) string         // remote URL -> "/media/..." or "" when not imported
	rewrite  func(html string) string        // link/media rewrite of an HTML fragment; nil = identity
	formSlug func(key string) (string, bool) // form id-map key ("elementor:12-ab3") -> imported form slug
	palette  map[string]string               // "#rrggbb" -> colour token (primary, text, accent, bg)
}

// layoutResult is one page converted to a builder layout.
type layoutResult struct {
	Builder string
	Route   string
	Doc     *builder.Doc // nil: the page keeps its HTML body only (Note says why)
	Mapped  int          // widgets turned into native nodes
	Dropped []string     // display names of widgets without a native node (text kept)
	Note    string
	// DeviceOnly counts the elements kept in Doc but hidden on some devices
	// (an Elementor desktop copy and phone copy of one banner).
	DeviceOnly int
}

// layoutIDs hands out deterministic, unique node ids (builder.ValidID: [A-Za-z0-9_-]{1,64}).
type layoutIDs struct {
	seen map[string]int
	n    int
}

// take returns prefix plus the sanitised seed, with "-2", "-3" on repeat. An
// empty seed yields prefix plus a counter.
func (a *layoutIDs) take(prefix, seed string) string {
	if a.seen == nil {
		a.seen = map[string]int{}
	}
	var b strings.Builder
	for _, r := range seed {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			b.WriteRune(r)
		}
	}
	base := b.String()
	if base == "" {
		a.n++
		base = strconv.Itoa(a.n)
	}
	id := prefix + base
	if len(id) > layoutIDMax {
		id = id[:layoutIDMax]
	}
	for {
		a.seen[id]++
		if a.seen[id] == 1 {
			return id
		}
		id = id + "-" + strconv.Itoa(a.seen[id])
		if len(id) > 64 {
			id = id[len(id)-64:]
		}
	}
}

// spaceStepsRem is the builder spacing scale (builder/style.go spaceSteps), by step.
var spaceStepsRem = []float64{0, .25, .5, .75, 1, 1.25, 1.5, 2, 2.5, 3, 4, 5, 6}

// snapSpace maps px to "space-N" when within layoutSpaceTolerancePx of a step,
// else "<n>px"; "" for negative, NaN or huge values.
func snapSpace(px float64) string {
	if math.IsNaN(px) || px < 0 || px > layoutMaxPx {
		return ""
	}
	best, bestD := -1, float64(layoutSpaceTolerancePx)+1
	for i, rem := range spaceStepsRem {
		if d := math.Abs(px - rem*16); d <= layoutSpaceTolerancePx && d < bestD {
			best, bestD = i, d
		}
	}
	if best >= 0 {
		return "space-" + strconv.Itoa(best)
	}
	return strconv.FormatFloat(math.Round(px*100)/100, 'f', -1, 64) + "px"
}

// snapColor turns a CSS colour (#abc, #aabbcc, #aabbccdd, rgb(), rgba()) into a
// palette token when it equals a palette entry, else lower-case hex (hex8 when
// the alpha is below 1). Anything else gives "".
func snapColor(raw string, palette map[string]string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var r, g, b, a int = 0, 0, 0, 255
	switch {
	case strings.HasPrefix(raw, "#"):
		h := raw[1:]
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		if len(h) != 6 && len(h) != 8 {
			return ""
		}
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return ""
		}
		if len(h) == 8 {
			r, g, b, a = int(v>>24), int(v>>16&0xff), int(v>>8&0xff), int(v&0xff)
		} else {
			r, g, b = int(v>>16), int(v>>8&0xff), int(v&0xff)
		}
	case strings.HasPrefix(raw, "rgb(") || strings.HasPrefix(raw, "rgba("):
		open := strings.IndexByte(raw, '(')
		if !strings.HasSuffix(raw, ")") {
			return ""
		}
		parts := strings.FieldsFunc(raw[open+1:len(raw)-1], func(c rune) bool { return c == ',' || c == ' ' || c == '/' })
		if len(parts) != 3 && len(parts) != 4 {
			return ""
		}
		ch := [3]int{}
		for i := 0; i < 3; i++ {
			f, err := strconv.ParseFloat(parts[i], 64)
			if err != nil || math.IsNaN(f) || f < 0 || f > 255 {
				return ""
			}
			ch[i] = int(math.Round(f))
		}
		r, g, b = ch[0], ch[1], ch[2]
		if len(parts) == 4 {
			s, pct := strings.TrimSuffix(parts[3], "%"), strings.HasSuffix(parts[3], "%")
			f, err := strconv.ParseFloat(s, 64)
			if err != nil || math.IsNaN(f) || f < 0 {
				return ""
			}
			if pct {
				f /= 100
			}
			if f > 1 {
				f = 1
			}
			a = int(math.Round(f * 255))
		}
	default:
		return ""
	}
	hex := "#" + hex2(r) + hex2(g) + hex2(b)
	if a == 255 {
		if tok, ok := palette[hex]; ok {
			return tok
		}
		return hex
	}
	return hex + hex2(a)
}

func hex2(v int) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[v>>4], digits[v&15]})
}

// finishLayout validates nodes as a v2 doc: count <= layoutMaxNodes and
// builder.Parse accepts the marshalled doc (depth, bytes, props). On failure it
// returns nil and a report note.
func finishLayout(nodes []*builder.Node) (*builder.Doc, string) {
	doc := &builder.Doc{V: 2, Nodes: nodes}
	if doc.Count() > layoutMaxNodes {
		return nil, "layout too large: text kept as HTML"
	}
	raw, err := jsonx.Marshal(doc)
	if err != nil {
		return nil, "layout could not be read: text kept as HTML"
	}
	parsed, err := builder.Parse(raw)
	if err != nil {
		if strings.Contains(err.Error(), "depth >") || strings.Contains(err.Error(), "more than") || strings.Contains(err.Error(), "larger than") {
			return nil, "layout too large: text kept as HTML"
		}
		return nil, "layout could not be read: text kept as HTML"
	}
	return parsed, ""
}
