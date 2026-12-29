package designcheck

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Script and template walkers of TestPublicLiterals (rules in
// public_literals_test.go).
//
// Scripts: the public core scripts. canvas_bridge.js is builder-only (loaded in
// the canvas), so it is not scanned. A hit is a literal that is prose, or has a
// letter and follows "||", or is the value of a text sink, and is not catalog
// text (default-theme strings count for the theme's own assets).

// webRows classify script and template hits outside the public scope.
var webRows = []literalRow{
	{"render/themes/default/assets/js/hm.js", "=null", "marker", "JSON.parse argument for an empty draft, never shown"},
	{"render/themes/default/assets/js/hm.js", "=plugin", "unused", "noun fallback of a plugin directory list; no core template carries its data-hm-plugin-search hook, and a theme that does sets data-noun in its own language"},
	{"render/themes/default/assets/js/hm.js", "=s", "unused", "plural suffix of the same plugin directory count; see the plugin row"},
	{"render/widgets/form/widget.html", "Form not found", "builder", "canvas-only placeholder"},
	{"render/widgets/loop/widget.html", "Loop limit reached", "builder", "canvas-only"},
	{"render/widgets/loop/widget.html", "No items match", "builder", "canvas-only"},
	{"render/widgets/menu/widget.html", "has no items", "builder", "canvas-only"},
	{"render/widgets/pdf/widget.html", "PDF:", "builder", "canvas-only"},
	{"render/widgets/pdf/widget.html", "Choose a PDF from the media library", "builder", "canvas-only"},
	{"render/themes/default/partials/comments-form.html", "__hmcf_who__", "marker", "replaced by the signed-in name before sending"},
}

var (
	jsBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	jsLineComment  = regexp.MustCompile(`(?m)^[ \t]*//.*$`)
	jsLiteral      = regexp.MustCompile("\"((?:\\\\.|[^\"\\\\\\n])*)\"|'((?:\\\\.|[^'\\\\\\n])*)'|`([^`]*)`")
	jsQuoteEsc     = regexp.MustCompile(`\\(["'])`)
	jsOrPrefix     = regexp.MustCompile(`\|\|\s*$|\bsay\(\s*'[^']*'\s*,\s*$`)
	jsSinkHead     = `(?:textContent|innerText|innerHTML|ariaLabel|\.title|\.placeholder|\.alt|\.value)\s*\+?=|setAttribute\(\s*['"](?:aria-label|title|placeholder|alt)['"]\s*,|\b(?:alert|confirm|prompt|createTextNode)\(`
	jsSinkPrefix   = regexp.MustCompile(`(?:` + jsSinkHead + `)\s*$`)
	jsSinkStmt     = regexp.MustCompile(jsSinkHead)
	jsTernaryPre   = regexp.MustCompile(`[?:]\s*$`)
	jsInterpRE     = regexp.MustCompile(`\$\{[^}]*\}`)
	jsProseEnd     = regexp.MustCompile(`[a-z][.!?]$`)
)

// jsTernarySink reports whether before ends in a ternary branch ("? " or ": ")
// of a statement that holds a text sink.
func jsTernarySink(before string) bool {
	if !jsTernaryPre.MatchString(before) {
		return false
	}
	return jsSinkStmt.MatchString(before[strings.LastIndexAny(before, ";{}")+1:])
}

// jsHits reports the literals of src that are shown text and not catalog text.
func jsHits(file, src string, cat map[string]bool) []literalHit {
	blank := func(c string) string { return strings.Repeat("\n", strings.Count(c, "\n")) }
	src = jsBlockComment.ReplaceAllStringFunc(src, blank)
	src = jsLineComment.ReplaceAllString(src, "")
	var out []literalHit
	for _, m := range jsLiteral.FindAllStringSubmatchIndex(src, -1) {
		var raw string
		for g := 1; g <= 3; g++ {
			if m[2*g] >= 0 {
				raw = src[m[2*g]:m[2*g+1]]
			}
		}
		s := jsQuoteEsc.ReplaceAllString(raw, "$1")
		if m[6] >= 0 {
			s = jsInterpRE.ReplaceAllString(s, "\x01")
		}
		before := src[:m[0]]
		prose := proseRE.MatchString(s) || (strings.Contains(s, " ") && jsProseEnd.MatchString(s))
		fallback := jsOrPrefix.MatchString(before)
		lettered := hasLetter(s) && (fallback || jsSinkPrefix.MatchString(before) || jsTernarySink(before))
		if (prose || lettered) && !(fallback && cat[normText(s)]) {
			out = append(out, literalHit{file, strings.Count(before, "\n") + 1, "js", s})
		}
	}
	return out
}

// publicScripts are the public core scripts, with whether the default theme's
// strings count as catalog text for them.
func publicScripts(t *testing.T) (core, theme []string) {
	t.Helper()
	glob := func(pattern string) []string {
		m, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	for _, p := range glob("../../render/*.js") {
		if filepath.Base(p) != "canvas_bridge.js" {
			core = append(core, p)
		}
	}
	core = append(core, glob("../../render/islands/*.js")...)
	core = append(core, glob("../../render/widgets/*/island.js")...)
	theme = glob("../../render/themes/default/assets/js/*.js")
	return core, theme
}

func scriptHits(t *testing.T) []literalHit {
	t.Helper()
	core, theme := publicScripts(t)
	var out []literalHit
	for _, p := range core {
		out = append(out, jsHits(internalRel(p), readSrc(t, p), catalogTexts(t, false))...)
	}
	for _, p := range theme {
		out = append(out, jsHits(internalRel(p), readSrc(t, p), catalogTexts(t, true))...)
	}
	return out
}

// templateFileHits scans the default theme's templates and the widget templates.
func templateFileHits(t *testing.T) []literalHit {
	t.Helper()
	cat := catalogTexts(t, false)
	var files []string
	for _, d := range []string{"layouts", "partials", "sections"} {
		root := filepath.Join("../../render/themes/default", d)
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() && strings.HasSuffix(p, ".html") {
				files = append(files, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	m, err := filepath.Glob("../../render/widgets/*/widget.html")
	if err != nil {
		t.Fatal(err)
	}
	var out []literalHit
	for _, p := range append(files, m...) {
		out = append(out, templateHits(internalRel(p), 1, readSrc(t, p), cat)...)
	}
	return out
}
