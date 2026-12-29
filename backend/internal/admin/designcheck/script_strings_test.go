package designcheck

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18nscan"
)

// Script strings (#792): a tx id in web/admin/js must be rendered by a trScript on
// the element its script owns, a rendered id must be read, and pack text reaches
// the DOM only as text.
//
//   - SS-1: a tx id that no trScript lists;
//   - SS-2: a trScript id that no tx uses;
//   - SS-3: a line holding tx( and an HTML sink.

// htmlSinks are the ways to put a string into the DOM as markup.
var htmlSinks = []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write"}

// scriptStringIssues reports SS-1 and SS-2, sorted.
func scriptStringIssues(scripts []i18nscan.Decl, refs []i18nscan.Ref) []string {
	rendered := map[string]bool{}
	for _, r := range refs {
		if r.Script {
			rendered[r.ID] = true
		}
	}
	read := map[string]bool{}
	var out []string
	for _, d := range scripts {
		read[d.ID] = true
		if !rendered[d.ID] {
			out = append(out, fmt.Sprintf("%s: tx id %q is rendered by no trScript; add it to the owning element's trScript list", d.Pos, d.ID))
		}
	}
	for _, r := range refs {
		if r.Script && !read[r.ID] {
			out = append(out, fmt.Sprintf("%s:%d: trScript id %q is read by no tx", r.File, r.Line, r.ID))
		}
	}
	slices.Sort(out)
	return out
}

var txCall = regexp.MustCompile(`\btxn?\(`)

// htmlSinkLines reports SS-3: the lines of src that hold tx( or txn( and an HTML sink.
// Line-local: a tx result stored in a variable and put in innerHTML on a later line is
// not caught; textContent-only is the rule.
func htmlSinkLines(name, src string) []string {
	var out []string
	for i, l := range strings.Split(src, "\n") {
		if !txCall.MatchString(l) {
			continue
		}
		for _, s := range htmlSinks {
			if strings.Contains(l, s) {
				out = append(out, fmt.Sprintf("%s:%d: pack text must reach the DOM as text, not through %s", name, i+1, s))
				break
			}
		}
	}
	return out
}

func TestAdminScriptStrings(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	res, err := i18nscan.ScanAll(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range scriptStringIssues(res.Scripts, res.Refs) {
		t.Error(s)
	}
	dir := filepath.Join(root, filepath.FromSlash(i18nscan.ScriptRoot))
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		for _, s := range htmlSinkLines(filepath.ToSlash(rel), string(src)) {
			t.Error(s)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestScriptStringIssuesFixtures(t *testing.T) {
	decl := func(id string) i18nscan.Decl { return i18nscan.Decl{ID: id, Pos: "web/admin/js/x.js:3"} }
	ref := func(id string, script bool) i18nscan.Ref {
		return i18nscan.Ref{ID: id, File: "web/admin/pages/x.html", Line: 5, Script: script}
	}
	tests := []struct {
		name    string
		scripts []i18nscan.Decl
		refs    []i18nscan.Ref
		want    string
	}{
		{"fine", []i18nscan.Decl{decl("admin.js.a")}, []i18nscan.Ref{ref("admin.js.a", true)}, ""},
		{"tx id with no trScript", []i18nscan.Decl{decl("admin.js.a")}, nil, `web/admin/js/x.js:3: tx id "admin.js.a" is rendered by no trScript`},
		{"a plain tr is not a trScript", []i18nscan.Decl{decl("admin.js.a")}, []i18nscan.Ref{ref("admin.js.a", false)}, "is rendered by no trScript"},
		{"trScript id no tx reads", nil, []i18nscan.Ref{ref("admin.js.b", true)}, `web/admin/pages/x.html:5: trScript id "admin.js.b" is read by no tx`},
	}
	for _, tc := range tests {
		got := scriptStringIssues(tc.scripts, tc.refs)
		if tc.want == "" {
			if len(got) != 0 {
				t.Errorf("%s: %v", tc.name, got)
			}
			continue
		}
		if len(got) != 1 || !strings.Contains(got[0], tc.want) {
			t.Errorf("%s: got %v, want %q", tc.name, got, tc.want)
		}
	}
}

func TestHTMLSinkLinesFixtures(t *testing.T) {
	tests := []struct {
		name, src string
		want      int
	}{
		{"innerHTML", `el.innerHTML = tx(el, "admin.js.a", "A");`, 1},
		{"txn innerHTML", `el.innerHTML = txn(el, "admin.js.a", n, "A", "B");`, 1},
		{"ctx is not tx", `const c = ctx(); el.innerHTML = "<b></b>";`, 0},
		{"textContent", `el.textContent = tx(el, "admin.js.a", "A");`, 0},
		{"insertAdjacentHTML", `x.insertAdjacentHTML("beforeend", tx(el, "admin.js.a", "A"));`, 1},
		{"sink on another line", "el.innerHTML = '<b></b>';\nel.title = tx(el, \"admin.js.a\", \"A\");", 0},
	}
	for _, tc := range tests {
		if got := htmlSinkLines("x.js", tc.src); len(got) != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	if got := htmlSinkLines("x.js", "\nel.outerHTML = tx(a, \"b\", \"C\");"); len(got) != 1 || !strings.HasPrefix(got[0], "x.js:2:") {
		t.Errorf("line number: %v", got)
	}
}
