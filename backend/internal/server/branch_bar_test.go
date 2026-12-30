package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBranchBarDecorate(t *testing.T) {
	doc := `<html><head><title>t</title></head><body class="home"><form action="/f" method=post><input></form></body></html>`
	r := httptest.NewRequest("GET", "/shop?x=1", nil)

	editor := string(branchBar{name: `Spring <script>`, href: "/admin/branches/abc"}.decorate(r, []byte(doc)))
	for _, want := range []string{
		`<body class="home"><div class="hm-pvsite-bar" role="region" aria-label="Branch view">`,
		`Branch: <a href="/admin/branches/abc">Spring &lt;script&gt;</a>`,
		`<a href="/-/branch?branch=off&amp;next=%2Fshop%3Fx%3D1">Exit branch view</a>`,
		`<form inert data-hm-branch action="/f" method=post><p class="hm-pvsite-formnote">`,
		`Forms are off in this branch view.`,
		`<style data-hm-pvsite-style>`,
	} {
		if !strings.Contains(editor, want) {
			t.Errorf("editor bar missing %q in %s", want, editor)
		}
	}
	if strings.Contains(editor, "<script>") || strings.Contains(editor, "live results") {
		t.Errorf("unescaped name or stray search note: %s", editor)
	}

	visitor := string(branchBar{name: "Spring", href: "/admin/branches/abc", link: true}.decorate(r, []byte(doc)))
	if strings.Contains(visitor, "/admin") || strings.Contains(visitor, branchEntryPath) {
		t.Errorf("link visitor bar leaks an admin or entry path: %s", visitor)
	}
	for _, want := range []string{`Branch: <strong>Spring</strong>`, `<a href="/preview/exit">Exit preview</a>`} {
		if !strings.Contains(visitor, want) {
			t.Errorf("visitor bar missing %q", want)
		}
	}

	search := string(branchBar{name: "B"}.decorate(httptest.NewRequest("GET", "/search?q=a", nil), []byte(doc)))
	if !strings.Contains(search, "Search shows live results.") {
		t.Error("no search note")
	}
	if bare := `<p>no body</p>`; string(branchBar{name: "B"}.decorate(r, []byte(bare))) != bare {
		t.Error("a document without a body changed")
	}
}
