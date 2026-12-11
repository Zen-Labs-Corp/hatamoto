package staticexport

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/redirect"
)

const wantSlashRule = "RewriteCond %{REQUEST_URI} !/$\nRewriteCond %{REQUEST_FILENAME}/index.html -f\nRewriteCond %{REQUEST_URI} \\?\n" +
	"RewriteRule ^(.*[^/])$ /$1/ [R=301,B=?#%\"<>\\^`{|},NE,L]\n" +
	"RewriteCond %{REQUEST_URI} !/$\nRewriteCond %{REQUEST_FILENAME}/index.html -f\nRewriteRule ^(.*[^/])$ /$1/ [R=301,L]\n"

func TestHTAccessSlash_NoRules(t *testing.T) {
	block, _ := RenderHTAccessWith(nil, nil, HTAccessOptions{TrailingSlash: true})
	want := htaccessBegin + "\n# Written by the static export. Lines between these markers are replaced on every export.\n" +
		"<IfModule mod_rewrite.c>\nRewriteEngine On\n" + strings.TrimSuffix(wantSlashRule, "\n") + "\n</IfModule>\n" + htaccessEnd + "\n"
	if string(block) != want {
		t.Fatalf("block:\n%s\nwant:\n%s", block, want)
	}
}

func TestHTAccessSlash_AfterUserRules(t *testing.T) {
	pats := []*redirect.Redirect{{SourcePath: "/a/*", TargetURL: "/b/$1", StatusCode: 301}}
	block, _ := RenderHTAccessWith([]Line{{From: "/x", To: "/y", Status: 301}}, pats, HTAccessOptions{TrailingSlash: true})
	s := string(block)
	i, j := strings.Index(s, "RewriteRule ^a/"), strings.Index(s, wantSlashRule)
	if i < 0 || j < 0 || i > j {
		t.Fatalf("slash rule not after user rules:\n%s", s)
	}
	if !strings.HasSuffix(s, wantSlashRule+"</IfModule>\n"+htaccessEnd+"\n") {
		t.Fatalf("slash rule is not last in the block:\n%s", s)
	}
}

func TestHTAccessSlash_OffEqualsPlain(t *testing.T) {
	lines := []Line{{From: "/x", To: "/y", Status: 301}}
	pats := []*redirect.Redirect{{SourcePath: "/a/*", TargetURL: "/b/$1", StatusCode: 301}}
	a, _ := RenderHTAccess(lines, pats)
	b, _ := RenderHTAccessWith(lines, pats, HTAccessOptions{})
	if string(a) != string(b) {
		t.Fatalf("differs:\n%s\n%s", a, b)
	}
}
