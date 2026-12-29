package app

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/render"
)

var (
	fieldRefRe   = regexp.MustCompile(`(?:^|[^\w)\]])(\$\w*)?((?:\.[A-Za-z_]\w*)+)`)
	stringLitRe  = regexp.MustCompile("\"(?:\\\\.|[^\"\\\\])*\"|`[^`]*`|'(?:\\\\.|[^'\\\\])*'")
	sectionTplRe = regexp.MustCompile(`^sections/([^/]+)\.html$`)
)

// Frame kinds of the action stack in fieldWarnings.
const (
	frameSec    = "sec"    // the section's own define
	frameOther  = "other"  // any other define
	frameRebind = "rebind" // range, with: the dot changes
	frameBlock  = "block"  // block: the dot and $ change
	frameIf     = "if"
)

// fieldWarnings checks the dot field reads of sections/<t>.html at the
// section define's own dot: .Content.<k> against schemas/<t>.json, .Page.<F>
// and the section's dot fields against the render package. A bare .X inside
// range, with, block or another define is not checked (the dot differs
// there), and variables are not followed. Messages come without the file
// prefix.
func fieldWarnings(name, src string, files map[string][]byte) []lineWarn {
	m := sectionTplRe.FindStringSubmatch(name)
	if m == nil {
		return nil
	}
	typ := m[1]
	ptyp := printable(typ)
	accept, known, haveSchema := schemaKeys(files["schemas/"+typ+".json"])
	dotFields, pageFields := render.SectionDotFields(), render.SectionPageFields()
	var out []lineWarn
	seen := map[lineWarn]bool{}
	add := func(line int, msg string) {
		w := lineWarn{line, msg}
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	var stack []string
	lines := newLineIndex(src)
	for _, loc := range actionRe.FindAllStringSubmatchIndex(src, -1) {
		act := actionText(src[loc[2]:loc[3]])
		line := lines.at(loc[0])
		word, rest := firstWord(act)
		if slices.Contains(stack, frameSec) && !slices.Contains(stack, frameOther) {
			inBlock := slices.Contains(stack, frameBlock)
			rebound := inBlock || slices.Contains(stack, frameRebind)
			for _, ref := range fieldRefRe.FindAllStringSubmatch(stringLitRe.ReplaceAllString(act, `""`), -1) {
				if ref[1] != "" && ref[1] != "$" || ref[1] == "$" && inBlock || ref[1] == "" && rebound {
					continue
				}
				segs := strings.Split(ref[2][1:], ".")
				switch {
				case !slices.Contains(dotFields, segs[0]):
					add(line, fmt.Sprintf(".%s is not a field of a section's dot; it fails the render. Known: %s.", segs[0], strings.Join(dotFields, ", ")))
				case segs[0] == "Page" && len(segs) > 1 && !slices.Contains(pageFields, segs[1]):
					add(line, fmt.Sprintf(".Page.%s is not a field of a section's .Page. Known: %s.", segs[1], strings.Join(pageFields, ", ")))
				case segs[0] == "Content" && len(segs) > 1 && haveSchema && !accept[segs[1]]:
					add(line, fmt.Sprintf(".Content.%s is not a field of schemas/%s.json; it renders nothing. Known: %s.", printable(segs[1]), ptyp, strings.Join(known, ", ")))
				}
			}
		}
		switch word {
		case "define":
			if strings.Contains(rest, `"section-`+typ+`"`) {
				stack = append(stack, frameSec)
			} else {
				stack = append(stack, frameOther)
			}
		case "range", "with":
			stack = append(stack, frameRebind)
		case "block":
			stack = append(stack, frameBlock)
		case "if":
			stack = append(stack, frameIf)
		case "else":
			if w, _ := firstWord(rest); w == "with" && len(stack) > 0 && stack[len(stack)-1] != frameBlock {
				stack[len(stack)-1] = frameRebind
			}
		case "end":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return out
}

// schemaKeys returns the property and x-hm-alias names a section schema
// accepts under .Content, and its sorted canonical property names. ok is
// false when the schema is missing, unparsable or has no properties.
func schemaKeys(raw []byte) (accept map[string]bool, known []string, ok bool) {
	var s struct {
		Properties map[string]struct {
			Alias []string `json:"x-hm-alias"`
		} `json:"properties"`
	}
	if len(raw) == 0 || jsonx.Unmarshal(raw, &s, jsonx.StoredLoose) != nil || len(s.Properties) == 0 {
		return nil, nil, false
	}
	accept = map[string]bool{}
	for k, p := range s.Properties {
		accept[k] = true
		known = append(known, k)
		for _, a := range p.Alias {
			accept[a] = true
		}
	}
	sort.Strings(known)
	for i, k := range known {
		known[i] = printable(k)
	}
	return accept, known, true
}

// firstWord splits an action into its keyword (up to whitespace or "(") and
// the rest.
func firstWord(act string) (word, rest string) {
	i := strings.IndexFunc(act, func(r rune) bool { return r == '(' || unicode.IsSpace(r) })
	if i < 0 {
		return act, ""
	}
	return act[:i], strings.TrimSpace(act[i:])
}
