package app

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// lineWarn is one finding in a file; line 0 means the whole file.
type lineWarn struct {
	line int
	msg  string
}

var (
	bundledCSSRe = regexp.MustCompile(`^assets/css/(?:sections/)?[^/]+\.css$`)
	queryVarRe   = regexp.MustCompile(`\$(\w+)\s*:?=\s*query\b`)
	actionRe     = regexp.MustCompile(`(?s)\{\{(.*?)\}\}`)
	rangeVarRe   = regexp.MustCompile(`^range\s+(?:\$\w+\s*(?:,\s*\$\w+\s*)?:=\s*)?\$(\w+)$`)
	rangeQueryRe = regexp.MustCompile(`^range\s+(?:\$\w+\s*(?:,\s*\$\w+\s*)?:=\s*)?query\b`)
	dynTagRe     = regexp.MustCompile(`</?\{\{`)
)

const queryShape = "a query returns {Items, Total, Page, Pages, Limit}"

// themeTemplateWarnings lists template mistakes that render silently wrong:
// stray stylesheets, range over a query result, dynamic tag names and
// unknown section fields. It is a text scan of the theme's files, advisory
// only. Files come in name order, findings of one file in line order.
func themeTemplateWarnings(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var htmlSrc []string
	for _, name := range names {
		if strings.EqualFold(path.Ext(name), ".html") {
			htmlSrc = append(htmlSrc, string(files[name]))
		}
	}
	var out []string
	for _, name := range names {
		var ws []lineWarn
		switch strings.ToLower(path.Ext(name)) {
		case ".css":
			ws = strayCSSWarnings(name, htmlSrc)
		case ".html":
			src := string(files[name])
			ws = append(ws, rangeQueryWarnings(src)...)
			ws = append(ws, dynamicTagWarnings(src)...)
			ws = append(ws, fieldWarnings(name, src, files)...)
		}
		sort.SliceStable(ws, func(i, j int) bool { return ws[i].line < ws[j].line })
		for _, w := range ws {
			if w.line > 0 {
				out = append(out, fmt.Sprintf("%s:%d: %s", printable(name), w.line, w.msg))
			} else {
				out = append(out, fmt.Sprintf("%s: %s", printable(name), w.msg))
			}
		}
	}
	return out
}

// strayCSSWarnings flags a stylesheet the bundler does not pick up. A file
// under assets/ is served as a static asset, so it is fine when some
// template links it by its full path or by its asset-relative name
// (`{{asset "vendor/x.css"}}`).
func strayCSSWarnings(name string, htmlSrc []string) []lineWarn {
	if bundledCSSRe.MatchString(name) {
		return nil
	}
	if strings.HasPrefix(name, "assets/") {
		for _, src := range htmlSrc {
			if linksAsset(src, name) {
				return nil
			}
		}
	}
	return []lineWarn{{0, "not bundled; only assets/css/*.css and assets/css/sections/*.css are. Move it to assets/css/ to bundle it, or link it with {{asset ...}}."}}
}

// linksAsset reports whether src mentions the file name (under assets/) by
// its full path or as a quoted asset name without the assets/ prefix.
func linksAsset(src, name string) bool {
	if strings.Contains(src, name) {
		return true
	}
	rel := strings.TrimPrefix(name, "assets/")
	for _, q := range []string{`"`, "`", "'"} {
		if strings.Contains(src, q+rel+q) || strings.Contains(src, q+"/"+rel+q) {
			return true
		}
	}
	return false
}

// rangeQueryWarnings flags `range` over a query result (a variable assigned
// from query, or query itself) instead of its .Items.
func rangeQueryWarnings(src string) []lineWarn {
	vars := map[string]bool{}
	for _, m := range queryVarRe.FindAllStringSubmatch(src, -1) {
		vars[m[1]] = true
	}
	var out []lineWarn
	lines := newLineIndex(src)
	for _, loc := range actionRe.FindAllStringSubmatchIndex(src, -1) {
		act := actionText(src[loc[2]:loc[3]])
		line := lines.at(loc[0])
		if m := rangeVarRe.FindStringSubmatch(act); m != nil && vars[m[1]] {
			out = append(out, lineWarn{line, fmt.Sprintf("range over a query result; %s. Use `range $%s.Items`.", queryShape, m[1])})
		} else if rangeQueryRe.MatchString(act) {
			out = append(out, lineWarn{line, fmt.Sprintf("range over a query result; %s. Assign it first: `{{$r := query ...}}{{range $r.Items}}`.", queryShape)})
		}
	}
	return out
}

// dynamicTagWarnings flags an action used as (part of) a tag name, which
// html/template escapes into text.
func dynamicTagWarnings(src string) []lineWarn {
	var out []lineWarn
	seen := map[lineWarn]bool{}
	lines := newLineIndex(src)
	for _, loc := range dynTagRe.FindAllStringIndex(src, -1) {
		end := len(src)
		if i := strings.Index(src[loc[1]:], "}}"); i >= 0 {
			end = loc[1] + i + 2
		}
		if end < len(src) && src[end] == '>' {
			end++
		}
		w := lineWarn{lines.at(loc[0]), fmt.Sprintf("dynamic tag name `%s` is escaped as text, not rendered as an element. Use `{{heading $level .Content.title}}`.", printable(src[loc[0]:end]))}
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// lineIndex holds the byte offsets of the newlines of one file.
type lineIndex []int

func newLineIndex(src string) lineIndex {
	var nl lineIndex
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			nl = append(nl, i)
		}
	}
	return nl
}

// at returns the 1-based line of byte offset off.
func (nl lineIndex) at(off int) int { return sort.SearchInts(nl, off) + 1 }

// actionText returns the body of a {{...}} action without trim markers and
// surrounding space; a comment gives "".
func actionText(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "/*") || strings.HasPrefix(s, "- /*") {
		return ""
	}
	s = strings.TrimPrefix(s, "- ")
	s = strings.TrimSuffix(s, " -")
	return strings.TrimSpace(s)
}
