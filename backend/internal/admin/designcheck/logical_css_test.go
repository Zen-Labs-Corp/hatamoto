package designcheck

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The built-in theme mirrors under dir="rtl" (#790): its CSS uses logical
// properties. Not checked: other properties with a physical value
// (background-position, transform-origin, translateX) and 4-value
// border-radius.

const (
	themeAssetsRoot = "../../render/themes/default/assets"
	consentScript   = "../../render/hm_consent.js"
	consentName     = "hm_consent.js"
)

type logicalAllowEntry struct{ File, Needle, Reason string }

// logicalAllow lists the physical lines that stay. An entry matches a reported
// line of File that contains Needle; an entry that matches nothing fails.
var logicalAllow = []logicalAllowEntry{
	{"css/wp-compat.css", ".hm-entry .alignleft", "WordPress class names a physical side"},
	{"css/wp-compat.css", ".hm-entry .alignright", "WordPress class names a physical side"},
	{"css/wp-compat.css", ".has-text-align-right", "WordPress class names a physical side"},
	{"css/wp-compat.css", ".has-text-align-left", "WordPress class names a physical side"},
	{"hm_consent.js", ".hm-consent-reopen{position:fixed", "stays bottom-left: contact-float.css stacks the bottom-left float above it, and the default bottom-right float would sit under it in RTL"},
	{"css/contact-float.css", "--bottom-right", "the owner picks a physical corner"},
	{"css/contact-float.css", "--bottom-left", "the owner picks a physical corner"},
	{"css/docs.css", "summary::after", "chevron drawn by right/bottom borders and a rotation"},
	{"css/sections/logo_strip.css", "hm-logo-strip__track", "end padding pairs with the translateX marquee, which runs direction: ltr (two lines)"},
}

// physicalProp matches a physical left/right property name at a declaration start.
var physicalProp = regexp.MustCompile(`(?:^|[;{\s])((?:margin|padding|scroll-margin|scroll-padding)-(?:left|right)|border-(?:left|right)(?:-(?:width|color|style))?|border-(?:top|bottom)-(?:left|right)-radius|left|right)\s*:`)

// physicalValue matches text-align, float and clear set to a physical side.
var physicalValue = regexp.MustCompile(`(?:^|[;{\s])((?:text-align|float|clear)\s*:\s*(?:left|right))\b`)

// shorthand matches a margin, padding or inset declaration and captures its value.
var shorthand = regexp.MustCompile(`(?:^|[;{\s])(margin|padding|inset)\s*:\s*([^;}]+)`)

var cssBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

type cssHit struct {
	Line        int
	Match, Text string
}

// physicalCSS reports the physical left/right declarations of src, one hit per
// match, with 1-based line numbers.
func physicalCSS(src string) []cssHit {
	src = cssBlockComment.ReplaceAllStringFunc(src, func(c string) string {
		return strings.Repeat("\n", strings.Count(c, "\n"))
	})
	var hits []cssHit
	for i, line := range strings.Split(src, "\n") {
		add := func(m string) { hits = append(hits, cssHit{Line: i + 1, Match: m, Text: strings.TrimSpace(line)}) }
		for _, m := range physicalProp.FindAllStringSubmatch(line, -1) {
			add(m[1])
		}
		for _, m := range physicalValue.FindAllStringSubmatch(line, -1) {
			add(m[1])
		}
		for _, m := range shorthand.FindAllStringSubmatch(line, -1) {
			if fourValueAsymmetric(m[2]) {
				add(m[1] + ": " + strings.TrimSpace(m[2]))
			}
		}
	}
	return hits
}

// fourValueAsymmetric reports whether a shorthand value has four top-level
// parts whose second and fourth differ, which hides a physical side.
func fourValueAsymmetric(decl string) bool {
	decl = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(decl), "!important"))
	var parts []string
	depth, start := 0, 0
	for i := 0; i <= len(decl); i++ {
		if i < len(decl) {
			switch decl[i] {
			case '(':
				depth++
			case ')':
				depth--
			}
			if !strings.ContainsRune(" \t\r\n\f", rune(decl[i])) || depth > 0 {
				continue
			}
		}
		if i > start {
			parts = append(parts, decl[start:i])
		}
		start = i + 1
	}
	return len(parts) == 4 && parts[1] != parts[3]
}

var quotedString = regexp.MustCompile(`'((?:[^'\\\n]|\\.)*)'`)

// consentCSS returns the single-quoted string literals of the consent script,
// each kept on its own source line so reported line numbers hold.
func consentCSS(src string) string {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		var b strings.Builder
		for _, m := range quotedString.FindAllStringSubmatch(l, -1) {
			b.WriteString(m[1])
			b.WriteByte(' ')
		}
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}

// cssReport is one physical hit with the file it came from.
type cssReport struct {
	File string
	cssHit
}

// physicalFS reports the physical CSS of every .css file under root of fsys.
func physicalFS(fsys fs.FS, root string) ([]cssReport, error) {
	var found []cssReport
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) != ".css" {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, root), "/")
		for _, h := range physicalCSS(string(b)) {
			found = append(found, cssReport{rel, h})
		}
		return nil
	})
	return found, err
}

// reportLogical fails t for every hit of found that no allow entry covers, for
// an entry without a reason, and for an entry that matches nothing.
func reportLogical(t *testing.T, found []cssReport, allow []logicalAllowEntry) {
	t.Helper()
	used := make([]bool, len(allow))
	var bad []string
	for _, r := range found {
		allowed := false
		for i, a := range allow {
			if a.File == r.File && strings.Contains(r.Text, a.Needle) {
				used[i], allowed = true, true
			}
		}
		if !allowed {
			bad = append(bad, fmt.Sprintf("%s:%d: physical CSS %q: use the logical property (margin-inline-start, inset-inline-end, text-align: start, ...)", r.File, r.Line, r.Match))
		}
	}
	for i, a := range allow {
		if strings.TrimSpace(a.Reason) == "" {
			t.Errorf("allow[%d] (%s %q) has no reason", i, a.File, a.Needle)
		}
		if !used[i] {
			t.Errorf("allow[%d] (%s %q) matches no physical line: remove it", i, a.File, a.Needle)
		}
	}
	sort.Strings(bad)
	for _, m := range bad {
		t.Error(m)
	}
}

func TestThemeLogicalCSS(t *testing.T) {
	t.Parallel()

	found, err := physicalFS(os.DirFS(themeAssetsRoot), ".")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile(consentScript)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range physicalCSS(consentCSS(string(js))) {
		found = append(found, cssReport{consentName, h})
	}
	reportLogical(t, found, logicalAllow)
}

func TestPhysicalCSSMatcher(t *testing.T) {
	t.Parallel()

	flagged := []string{
		".a { margin-left: 1px; }",
		".a { padding-right: 1px; }",
		".a { border-left: 1px solid red; }",
		".a { border-right-width: 1px; }",
		".a { position: absolute; left: 0; }",
		".a { position: absolute; right: 0 }",
		".a { text-align: left; }",
		".a { float: right; }",
		".a { clear: left; }",
		".a { border-top-left-radius: 4px; }",
		".a { scroll-margin-left: 4px; }",
		".a { margin: 1px 2px 3px 4px; }",
		".a { padding: 0 0 0 1em; }",
		".a { inset: 0 1px 0 2px; }",
		".a{margin:2em 0;padding:0 0 0 1em;color:red}",
		".a { margin:\t0\t0\t0\t1px; }",
	}
	for _, s := range flagged {
		if len(physicalCSS(s)) == 0 {
			t.Errorf("not flagged: %s", s)
		}
	}
	clean := []string{
		".a { margin-inline-start: 1px; }",
		".a { inset-inline-end: 0; }",
		".a { --x-left: 1px; }",
		".left { color: red; }",
		".a { text-align: start; }",
		".a { padding: 0 1rem; }",
		".a { margin: clamp(1rem, 2vw, 3rem) 0; }",
		".a { margin: 1px 2px 3px 2px; }",
		".a { margin: 0.25rem 0 0.5rem; }",
		"/* margin-left: 1px; */ .a { color: red; }",
	}
	for _, s := range clean {
		if h := physicalCSS(s); len(h) != 0 {
			t.Errorf("flagged %q: %+v", s, h)
		}
	}
	if h := physicalCSS("/* a\nb */\n.a { left: 0 }"); len(h) != 1 || h[0].Line != 3 {
		t.Errorf("line numbers after a comment: %+v", h)
	}
}

func TestLogoMarqueeStaysLTR(t *testing.T) {
	t.Parallel()

	b, err := os.ReadFile(path.Join(themeAssetsRoot, "css/sections/logo_strip.css"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`\.hm-logo-strip--marquee \.hm-logo-strip__viewport\s*\{[^}]*direction:\s*ltr`).Match(b) {
		t.Error("the marquee viewport needs direction: ltr: its physical translateX loop breaks under dir=rtl")
	}
}
