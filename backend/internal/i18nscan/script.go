package i18nscan

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"hatamoto.dev/core/internal/i18n"
)

// ScriptRoot is the admin script tree, relative to the backend module dir.
const ScriptRoot = "web/admin/js"

var (
	// txCall is tx(<expr>, "<id>", "<English>": the first argument may hold one level
	// of parentheses (document.querySelector(".x")), the id and text are "..." literals.
	txCall = regexp.MustCompile(`\btx\(((?:[^(),"'` + "`" + `]|\([^()]*\))*),\s*"((?:\\.|[^"\\\n])*)"\s*,\s*"((?:\\.|[^"\\\n])*)"`)
	txAny  = regexp.MustCompile(`\btx\(`)
	// txnCall is txn(<expr>, "<id>", <count expr>, "<other>", "<one>": a count tx.
	txnCall = regexp.MustCompile(`\btxn\(((?:[^(),"'` + "`" + `]|\([^()]*\))*),\s*"((?:\\.|[^"\\\n])*)"\s*,\s*((?:[^(),"'` + "`" + `]|\([^()]*\))+),\s*"((?:\\.|[^"\\\n])*)"\s*,\s*"((?:\\.|[^"\\\n])*)"`)
	txnAny  = regexp.MustCompile(`\btxn\(`)

	// The literal rule is the one of the public script check in
	// internal/admin/designcheck/public_literals_web_test.go, without its
	// catalog-fallback exemption.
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
	// jsProseRE is a capitalised word followed by at least one more word.
	jsProseRE = regexp.MustCompile(`^[A-Z][a-z']*[a-z][^\n]*\s\S`)
)

// ScanScripts walks root/ScriptRoot (*.js) and returns the literals that bypass
// the catalog (kind "js") and the tx and txn declarations (admin scope). A missing dir
// gives nothing.
func ScanScripts(root string) ([]Literal, []Decl, error) {
	dir := filepath.Join(root, filepath.FromSlash(ScriptRoot))
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	var lits []Literal
	var decls []Decl
	var errs []error
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".js") || strings.HasSuffix(d.Name(), ".min.js") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		l, ds, err := ScanScript(filepath.ToSlash(rel), src)
		if err != nil {
			errs = append(errs, err)
			return nil
		}
		lits = append(lits, l...)
		decls = append(decls, ds...)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(errs) > 0 {
		return nil, nil, errors.Join(errs...)
	}
	sortLiterals(lits)
	return lits, decls, nil
}

// ScanScript reads one script; name is root-relative (it forms the positions).
// A tx call must have the literal shape tx(el, "admin.js.x", "English"), a txn
// call txn(el, "admin.js.x", n, "other English", "one English"); any other tx( or
// txn( call is an error. The strings of a call are declarations, not literals.
func ScanScript(name string, src []byte) ([]Literal, []Decl, error) {
	blank := func(c string) string { return strings.Repeat("\n", strings.Count(c, "\n")) }
	s := jsBlockComment.ReplaceAllStringFunc(string(src), blank)
	s = jsLineComment.ReplaceAllString(s, "")
	line := func(i int) int { return strings.Count(s[:i], "\n") + 1 }

	// call is one well-formed tx (plural false) or txn (plural true) match.
	type call struct {
		m      []int
		plural bool
	}
	var calls []call
	at := make(map[int]bool)
	for _, m := range txCall.FindAllStringSubmatchIndex(s, -1) {
		calls = append(calls, call{m, false})
		at[m[0]] = true
	}
	for _, m := range txnCall.FindAllStringSubmatchIndex(s, -1) {
		calls = append(calls, call{m, true})
		at[m[0]] = true
	}
	sort.Slice(calls, func(i, j int) bool { return calls[i].m[0] < calls[j].m[0] })
	var errs []error
	for _, a := range []struct {
		re  *regexp.Regexp
		def string
		msg string
	}{
		{txAny, "function ", "tx takes a literal id and English text: tx(el, \"admin.js.x\", \"Text\")"},
		{txnAny, "function ", "txn takes a literal id, a count and English other and one texts: txn(el, \"admin.js.x\", n, \"{n} items\", \"{n} item\")"},
	} {
		for _, m := range a.re.FindAllStringIndex(s, -1) {
			if at[m[0]] || strings.HasSuffix(s[:m[0]], a.def) {
				continue
			}
			errs = append(errs, fmt.Errorf("%s:%d: %s", name, line(m[0]), a.msg))
		}
	}
	var decls []Decl
	var masked strings.Builder
	last := 0
	for _, c := range calls {
		m := c.m
		pos := fmt.Sprintf("%s:%d", name, line(m[0]))
		unq := func(i int) (string, error) { return strconv.Unquote(`"` + s[m[2*i]:m[2*i+1]] + `"`) }
		d := Decl{ID: s[m[4]:m[5]], Scope: i18n.ScopeAdmin, Pos: pos}
		var err error
		if c.plural {
			var one string
			if d.Text, err = unq(4); err == nil {
				one, err = unq(5)
			}
			d.Plural = map[string]string{"one": one}
		} else {
			d.Text, err = unq(3)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: tx text is not a valid string: %v", pos, err))
			continue
		}
		decls = append(decls, d)
		masked.WriteString(s[last:m[0]])
		for _, r := range s[m[0]:m[1]] {
			if r == '\n' {
				masked.WriteRune(r)
			} else {
				masked.WriteByte(' ')
			}
		}
		last = m[1]
	}
	if len(errs) > 0 {
		return nil, nil, errors.Join(errs...)
	}
	masked.WriteString(s[last:])
	return jsLiterals(name, masked.String()), decls, nil
}

// jsTernarySink reports whether before ends in a ternary branch ("? " or ": ")
// of a statement that holds a text sink.
func jsTernarySink(before string) bool {
	if !jsTernaryPre.MatchString(before) {
		return false
	}
	return jsSinkStmt.MatchString(before[strings.LastIndexAny(before, ";{}")+1:])
}

// jsLiterals counts the literals of comment-free src that are shown text.
func jsLiterals(name, src string) []Literal {
	var out []Literal
	for _, m := range jsLiteral.FindAllStringSubmatchIndex(src, -1) {
		var raw string
		for g := 1; g <= 3; g++ {
			if m[2*g] >= 0 {
				raw = src[m[2*g]:m[2*g+1]]
			}
		}
		t := jsQuoteEsc.ReplaceAllString(raw, "$1")
		if m[6] >= 0 {
			t = jsInterpRE.ReplaceAllString(t, "\x01")
		}
		before := src[:m[0]]
		prose := jsProseRE.MatchString(t) || (strings.Contains(t, " ") && jsProseEnd.MatchString(t))
		fallback := jsOrPrefix.MatchString(before)
		lettered := hasLetter(t) && (fallback || jsSinkPrefix.MatchString(before) || jsTernarySink(before))
		if prose || lettered {
			out = append(out, Literal{File: name, Line: strings.Count(before, "\n") + 1, Kind: "js", Text: shorten(strings.ReplaceAll(t, "\x01", "{}"))})
		}
	}
	return out
}
