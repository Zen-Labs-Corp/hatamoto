package designcheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
)

// Language packs (#790): every word the core prints on a public page is a
// catalog text (i18n.Public) or a string of the default theme, so an owner can
// translate it. These tests fail on a user-facing literal in the public scope
// that is neither. The public scope has no allow list: only code outside it
// (owner, builder, API, machine, token, degraded, content, email, dev) is
// listed in literalRows, each with a class and a reason.
//
// Go walkers:
//   - go-sinks: every plain-body response writer (http.Error, writeGateText,
//     http.NotFound, http.NotFoundHandler) in internal/server and
//     internal/render. A localized body is never a literal, so sinks have no
//     catalog pass. Bodies written with io.WriteString or w.Write are not seen;
//     visitor bodies go through themed pages.
//   - go-prose: prose-shaped string literals in the visitor Go scope.
// The script and template walkers are in public_literals_web_test.go.

// literalRow puts a location outside the public scope. A row matches a hit in
// File whose text contains Needle; an empty Needle matches every hit in File,
// and a Needle starting with "=" matches only a hit whose whole text follows.
type literalRow struct{ File, Needle, Class, Reason string }

// literalClasses is the closed set of classes. There is no "public" class.
var literalClasses = map[string]bool{
	"owner": true, "builder": true, "api": true, "machine": true, "script": true,
	"degraded": true, "token": true, "content": true, "email": true, "dev": true,
	"unused": true, "marker": true, "fallback": true,
}

// literalRows lists every hit that is not public text. A row that matches
// nothing fails (TestPublicLiteralRowsValid), so the list cannot go stale.
// Files are relative to backend/internal.
var literalRows = []literalRow{
	{"server/admin_content.go", "", "owner", "admin page preview, render switched off"},
	{"server/adminaddr_seam.go", "", "owner", "admin address seam"},
	{"server/asof_gate.go", "", "owner", "past view, owner/superadmin session only"},
	{"server/branch_gate.go", "", "owner", "branch view entry, editor session only"},
	{"server/consent_handlers.go", `={"error":"invalid_payload"}`, "api", "JSON body of the consent record POST, read by hm_consent.js, never shown"},
	{"server/consent_handlers.go", `={"error":"unavailable"}`, "api", "JSON body of the consent record POST, read by hm_consent.js, never shown"},
	{"server/demo.go", "", "owner", "demo write limits on admin writes"},
	{"server/fault_testkeys.go", "", "dev", "fault injection for tests"},
	{"server/feeds.go", "", "machine", "feed and sitemap XSL answers for feed readers"},
	{"server/form_file_link.go", "", "token", "token links: every refusal is the same plain 404 by design"},
	{"server/form_page.go", "http.NotFound", "degraded", "no render handlers or form service; the themed 404 is localized"},
	{"server/llms_handlers.go", "", "machine", "llms.txt for crawlers"},
	{"server/preview_pin_open.go", "", "owner", "open at pin: a signed-in editor's link, every refusal a plain 404"},
	{"server/preview_pin_post.go", "", "token", "preview pins: the pin layer reads these refusals, only holders of the preview link reach them"},
	{"server/preview_share.go", "", "token", "shared draft previews: uniform 404 refusals"},
	{"server/preview_site_handler.go", "", "token", "shared preview sites: uniform refusals and the token-only password page"},
	{"server/private_media_bundle.go", "", "token", "private media links: uniform refusals"},
	{"server/private_media_link.go", "", "token", "private media links: uniform refusals"},
	{"server/media_access.go", "This file needs access", "degraded", "only when the theme draws no gate page"},
	{"server/render_handlers.go", "not found", "degraded", "the theme's 404 failed to render"},
	{"server/render_handlers.go", "http.StatusText", "degraded", "the theme's error page failed to render"},
	{"server/render_hooks.go", "http.NotFoundHandler", "machine", "font file route"},
	{"server/render_root_handlers.go", "404 page not found", "machine", "root text files (robots.txt, ads.txt)"},
	{"server/render_root_handlers.go", "http.NotFound", "machine", "root text files"},
	{"server/render_admin_handlers.go", "", "owner", "admin menu preview"},
	{"server/render_view.go", "Wheelchair access", "machine", "amenity names in JSON-LD only"},
	{"server/render_view.go", "Air conditioning", "machine", "amenity names in JSON-LD only"},
	{"server/site_access_gate.go", "User-agent", "machine", "robots.txt body"},
	{"server/site_access_gate.go", "Service unavailable", "machine", "machine paths in maintenance mode"},
	{"server/site_access_gate.go", "Not found", "machine", "machine paths while the site is closed"},
	{"server/site_access_gate.go", "http.StatusText", "degraded", "no theme renders the notice"},
	{"server/smoke_listener.go", "", "dev", "smoke listener with a token"},
	{"server/theme_preview.go", "", "owner", "theme preview"},
	{"server/comment_form_live.go", "http.NotFound", "script", "fetched by hm_live.js, which never shows the body"},
	{"server/comment_identity.go", "http.NotFound", "degraded", "no render handlers"},
	{"server/comment_post.go", "http.NotFound", "degraded", "commentNotFound without a theme"},
	{"server/comment_signin.go", "http.NotFound", "degraded", "no render handlers"},
	{"server/comment_unsubscribe.go", "http.NotFound", "degraded", "comments not set up"},
	{"server/form_handlers.go", "We have received your submission", "email", "confirmation email text (no email text in the language packs)"},
	{"render/assets.go", "", "machine", "asset server"},
	{"render/node.go", "Content slot", "builder", "canvas-only slot label"},
	{"render/refs.go", "", "builder", "canvas-only ref placeholders; public render writes an HTML comment"},
	{"render/refusalwords.go", "", "builder", "plugin refusal words shown in admin"},
	{"render/smoke.go", "", "dev", "smoke render fixture data, never served"},
	{"render/widget_data.go", "This page", "builder", "canvas breadcrumb trail"},
	{"render/widget_fact.go", "Fact (no value)", "builder", "canvas-only placeholder; the public page renders nothing"},
	{"form/definition.go", "", "owner", "form editor validation"},
	{"form/autocomplete.go", "", "owner", "form editor validation"},
	{"form/service.go", "Thank you for your submission!", "content", "default saved with a new form; the owner edits it per form"},
	{"form/templates.go", "", "content", "starter forms copied into the owner's forms"},
	{"consent/settings.go", "Choose where the banner shows.", "owner", "consent settings validation, admin only"},
	{"consent/settings.go", "=The title can be at most %d characters.", "owner", "consent settings validation, admin only"},
	{"consent/settings.go", "=The text can be at most %d characters.", "owner", "consent settings validation, admin only"},
	{"consent/settings.go", "Unknown category ", "owner", "consent settings validation, admin only"},
	{"consent/settings.go", "Each category can be listed once.", "owner", "consent settings validation, admin only"},
	{"consent/settings.go", "=Cookies on this site", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=We use cookies to measure how the site is used and to improve it. You can accept all, reject all or choose.", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=Accept all", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=Reject all", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=Save choices", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=Cookie preferences", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=Needed for the site to work. Always on.", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=Helps us understand how the site is used.", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=Used to show relevant ads and measure them.", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=Remembers your settings and preferences.", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"consent/settings.go", "=Cookie notice", "fallback", "consent.DefaultStrings: English fallback when the owner sets no text (served through the consent strings, translated in the language pack)"},
	{"comment/identity/email.go", "", "unused", "MsgEmail* reach no response; the comment form shows theme strings email/email_domain (follow-up: delete)"},
}

// allRows is every row the walkers may match.
func allRows() []literalRow { return append(append([]literalRow{}, literalRows...), webRows...) }

type literalHit struct {
	File   string // relative to backend/internal, slash form
	Line   int
	Walker string
	Text   string
}

const internalRoot = "../.."

// internalRel is path relative to backend/internal in slash form.
func internalRel(path string) string {
	rel, err := filepath.Rel(internalRoot, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

var (
	placeholderRE = regexp.MustCompile(`\{\w+\}`)
	spacesRE      = regexp.MustCompile(`\s+`)
)

// normText collapses whitespace and turns each {name} into the action marker.
func normText(s string) string {
	s = placeholderRE.ReplaceAllString(s, "\x01")
	return strings.TrimSpace(spacesRE.ReplaceAllString(s, " "))
}

// catalogTexts is the normalised English text of every public entry (all
// plural forms). With withTheme it adds the default theme's strings.
func catalogTexts(t *testing.T, withTheme bool) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, e := range i18n.Public().Entries() {
		out[normText(e.Text)] = true
		for _, p := range e.Plural {
			out[normText(p)] = true
		}
	}
	if withTheme {
		var th struct {
			Strings map[string]string `json:"strings"`
		}
		if err := jsonx.Unmarshal([]byte(readSrc(t, "../../render/themes/default/theme.json")), &th); err != nil {
			t.Fatal(err)
		}
		for _, s := range th.Strings {
			out[normText(s)] = true
		}
	}
	return out
}

func hasLetter(s string) bool {
	return strings.IndexFunc(s, unicode.IsLetter) >= 0
}

// goFiles lists the non-test .go files under dir (recursive, no testdata).
func goFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			out = append(out, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func parseGo(t *testing.T, path string) (*token.FileSet, *ast.File) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return fset, f
}

func callName(c *ast.CallExpr) string {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}

func isHTTPCall(c *ast.CallExpr, name string) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == "http"
}

// sinkBody hits: the string literals with a letter, and http.StatusText calls, in e.
func sinkBody(fset *token.FileSet, file string, e ast.Expr, out *[]literalHit) {
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			if x.Kind == token.STRING {
				if s, err := strconv.Unquote(x.Value); err == nil && hasLetter(s) {
					*out = append(*out, literalHit{file, fset.Position(x.Pos()).Line, "go-sinks", s})
				}
			}
		case *ast.CallExpr:
			if isHTTPCall(x, "StatusText") {
				*out = append(*out, literalHit{file, fset.Position(x.Pos()).Line, "go-sinks", "http.StatusText"})
			}
		}
		return true
	})
}

// goSinkHits are the plain-body response writers of internal/server and internal/render.
func goSinkHits(t *testing.T) []literalHit {
	t.Helper()
	var out []literalHit
	for _, dir := range []string{"server", "render"} {
		for _, p := range goFiles(t, filepath.Join(internalRoot, dir)) {
			fset, f := parseGo(t, p)
			rel := internalRel(p)
			ast.Inspect(f, func(n ast.Node) bool {
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				line := fset.Position(c.Pos()).Line
				switch {
				case isHTTPCall(c, "Error") && len(c.Args) >= 2:
					sinkBody(fset, rel, c.Args[1], &out)
				case callName(c) == "writeGateText" && len(c.Args) >= 4:
					sinkBody(fset, rel, c.Args[3], &out)
				case isHTTPCall(c, "NotFound"):
					out = append(out, literalHit{rel, line, "go-sinks", "http.NotFound"})
				case isHTTPCall(c, "NotFoundHandler"):
					out = append(out, literalHit{rel, line, "go-sinks", "http.NotFoundHandler"})
				}
				return true
			})
		}
	}
	return out
}

// proseRE is a capitalised word followed by at least one more word.
var proseRE = regexp.MustCompile(`^[A-Z][a-z']*[a-z][^\n]*\s\S`)

// proseSkipCalls are calls whose arguments are never shown to a visitor: log,
// error and SQL text, and JSON API bodies.
var proseSkipCalls = map[string]bool{
	"Errorf": true, "New": true, "M": true, "P": true, "Debug": true, "Info": true, "Warn": true,
	"Error": true, "DebugContext": true, "InfoContext": true, "WarnContext": true, "ErrorContext": true,
	"Log": true, "LogAttrs": true, "writeError": true, "writeJSON": true, "Println": true,
	"Fatalf": true, "Wrap": true, "Wrapf": true, "Exec": true, "Query": true,
	"QueryRow": true, "ExecContext": true, "QueryContext": true, "QueryRowContext": true,
}

// visitorServerPrefixes are the file name prefixes of visitor handlers in internal/server.
var visitorServerPrefixes = []string{"comment_", "age_gate", "site_access", "form_", "consent_", "private_media_", "media_access", "render_"}

// visitorGoFiles is the visitor Go scope: whole public packages plus the
// visitor handler files of internal/server.
func visitorGoFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, dir := range []string{"render", "form", "consent", "comment/identity"} {
		out = append(out, goFiles(t, filepath.Join(internalRoot, filepath.FromSlash(dir)))...)
	}
	ents, err := os.ReadDir(filepath.Join(internalRoot, "server"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		for _, p := range visitorServerPrefixes {
			if strings.HasPrefix(n, p) {
				out = append(out, filepath.Join(internalRoot, "server", n))
				break
			}
		}
	}
	return out
}

// goProseHits are the prose-shaped literals of the visitor Go scope that are
// not catalog text. Go-embedded page templates go through templateHits.
func goProseHits(t *testing.T) []literalHit {
	t.Helper()
	cat := catalogTexts(t, false)
	var out []literalHit
	for _, p := range visitorGoFiles(t) {
		fset, f := parseGo(t, p)
		out = append(out, goProseFile(fset, f, internalRel(p), cat)...)
	}
	return out
}

// goProseFile is the go-prose walk of one parsed file.
func goProseFile(fset *token.FileSet, f *ast.File, rel string, cat map[string]bool) []literalHit {
	var out []literalHit
	tags := map[*ast.BasicLit]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if fl, ok := n.(*ast.Field); ok && fl.Tag != nil {
			tags[fl.Tag] = true
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.ImportSpec:
			return false
		case *ast.CallExpr:
			if proseSkipCalls[callName(x)] {
				return false
			}
		case *ast.BasicLit:
			if x.Kind != token.STRING || tags[x] {
				return true
			}
			s, err := strconv.Unquote(x.Value)
			if err != nil {
				return true
			}
			line := fset.Position(x.Pos()).Line
			if strings.Contains(s, "{{") && strings.Contains(s, "</") {
				out = append(out, templateHits(rel, line, s, cat)...)
			} else if !strings.Contains(s, "\n") && proseRE.MatchString(s) {
				out = append(out, literalHit{rel, line, "go-prose", s})
			}
		}
		return true
	})
	return out
}

var (
	tmplActionRE = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	tmplDropRE   = regexp.MustCompile(`(?is)<!--.*?-->|<script.*?</script>|<style.*?</style>`)
	tmplTagRE    = regexp.MustCompile(`(?s)<[^>]*>|\x02`)
	tmplAttrRE   = regexp.MustCompile(`(?is)\b(?:aria-label|title|placeholder|alt|aria-description)\s*=\s*"([^"]*)"`)
	tmplEntityRE = regexp.MustCompile(`&#?\w+;`)
	tmplLetters2 = regexp.MustCompile(`[A-Za-z]{2}`)
)

// inTemplateCatalog reports whether a template text is catalog text. Actions
// at either end (an {{if}} around the sentence) are not part of the sentence.
func inTemplateCatalog(cat map[string]bool, v string) bool {
	return cat[v] || cat[strings.TrimSpace(strings.Trim(v, "\x01"))]
}

var tmplBlockRE = regexp.MustCompile(`^\{\{-?\s*(if|with|range|define|block|else|end)\b`)

// tmplFallbackSpans replaces the actions of src with \x01 (\x02 where a
// branch starts or ends, which also splits text runs) and returns the result with the byte spans of every {{else}} branch of an {{if}} or {{with}}:
// the only place a catalog text may be written out as a fallback.
func tmplFallbackSpans(src string) (string, [][2]int) {
	type open struct {
		fallback bool
		start    int
	}
	var (
		sb    strings.Builder
		stack []open
		spans [][2]int
		last  int
	)
	for _, m := range tmplActionRE.FindAllStringIndex(src, -1) {
		sb.WriteString(src[last:m[0]])
		last = m[1]
		mark := "\x01"
		switch kw := tmplBlockRE.FindStringSubmatch(src[m[0]:m[1]]); {
		case kw == nil:
		case kw[1] == "else":
			mark = "\x02"
			if n := len(stack); n > 0 && stack[n-1].fallback && stack[n-1].start < 0 {
				stack[n-1].start = sb.Len()
			}
		case kw[1] == "end":
			if n := len(stack); n > 0 {
				if o := stack[n-1]; o.start >= 0 && o.fallback {
					spans = append(spans, [2]int{o.start, sb.Len()})
					mark = "\x02"
				}
				stack = stack[:n-1]
			}
		default:
			stack = append(stack, open{fallback: kw[1] == "if" || kw[1] == "with", start: -1})
		}
		sb.WriteString(mark)
	}
	sb.WriteString(src[last:])
	return sb.String(), spans
}

func inSpans(spans [][2]int, pos int) bool {
	for _, s := range spans {
		if pos >= s[0] && pos < s[1] {
			return true
		}
	}
	return false
}

// templateHits reports the visible text of a page template that is not a
// fallback: lettered text runs, and lettered attribute values (the text around an action counts).
// A text equal to catalog text passes only in the {{else}} branch of an {{if}}
// or {{with}} (the fallback of an optional string). line is the template's
// first line in its file.
func templateHits(file string, line int, src string, cat map[string]bool) []literalHit {
	src, spans := tmplFallbackSpans(src)
	src = tmplDropRE.ReplaceAllStringFunc(src, func(m string) string { return strings.Repeat(" ", len(m)) })
	var out []literalHit
	for _, m := range tmplAttrRE.FindAllStringSubmatchIndex(src, -1) {
		v := normText(src[m[2]:m[3]])
		if tmplLetters2.MatchString(strings.ReplaceAll(v, "\x01", "")) && !(inSpans(spans, m[0]) && inTemplateCatalog(cat, v)) {
			out = append(out, literalHit{file, line, "templates", v})
		}
	}
	runStart := 0
	flush := func(end int) {
		v := normText(tmplEntityRE.ReplaceAllString(src[runStart:end], " "))
		if tmplLetters2.MatchString(v) && !(inSpans(spans, runStart) && inTemplateCatalog(cat, v)) {
			out = append(out, literalHit{file, line, "templates", v})
		}
	}
	for _, m := range tmplTagRE.FindAllStringIndex(src, -1) {
		flush(m[0])
		runStart = m[1]
	}
	flush(len(src))
	return out
}

// rowMatches reports whether row r covers hit h.
func rowMatches(r literalRow, h literalHit) bool {
	if r.File != h.File {
		return false
	}
	if exact, ok := strings.CutPrefix(r.Needle, "="); ok {
		return h.Text == exact
	}
	return strings.Contains(h.Text, r.Needle)
}

// classify returns the row that puts h outside the public scope.
func classify(h literalHit) (literalRow, bool) {
	for _, r := range allRows() {
		if rowMatches(r, h) {
			return r, true
		}
	}
	return literalRow{}, false
}

// allLiteralHits is every hit of every walker (the input of the row check).
func allLiteralHits(t *testing.T) []literalHit {
	t.Helper()
	out := append(goSinkHits(t), goProseHits(t)...)
	out = append(out, scriptHits(t)...)
	return append(out, templateFileHits(t)...)
}

func reportUnclassified(t *testing.T, hits []literalHit) {
	t.Helper()
	for _, h := range hits {
		if _, ok := classify(h); !ok {
			t.Errorf("%s:%d %s %q: declare an ID with i18n.M in the package strings_i18n.go, or add a literalRows entry with a non-public class and reason", h.File, h.Line, h.Walker, h.Text)
		}
	}
}

func TestPublicLiterals(t *testing.T) {
	t.Run("go-sinks", func(t *testing.T) { reportUnclassified(t, goSinkHits(t)) })
	t.Run("go-prose", func(t *testing.T) { reportUnclassified(t, goProseHits(t)) })
	t.Run("js", func(t *testing.T) { reportUnclassified(t, scriptHits(t)) })
	t.Run("templates", func(t *testing.T) { reportUnclassified(t, templateFileHits(t)) })
}

func TestPublicLiteralRowsValid(t *testing.T) {
	hits := allLiteralHits(t)
	for _, r := range allRows() {
		if !literalClasses[r.Class] {
			t.Errorf("row %s %q: class %q is not in the closed set", r.File, r.Needle, r.Class)
		}
		if strings.TrimSpace(r.Reason) == "" {
			t.Errorf("row %s %q: no reason", r.File, r.Needle)
		}
		matched := false
		for _, h := range hits {
			if rowMatches(r, h) {
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("row %s %q matches no hit: delete it", r.File, r.Needle)
		}
	}
}
