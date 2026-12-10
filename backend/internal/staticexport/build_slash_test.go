package staticexport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuild_SlashToggleWritesNoStub(t *testing.T) {
	f := newFake("/k3x9-admin", "/about")
	f.site.TrailingSlash = true
	f.pages["/about"] = fakeResp{status: 301, loc: "/about/"}
	f.html("/about/", "<p>about</p>")
	dir := t.TempDir()
	m, r, err := Build(context.Background(), f, f.site, dir, BuildOptions{HTAccess: true})
	if err != nil {
		t.Fatal(err)
	}
	mustHave(t, m, "about/index.html")
	if r.Stubs != 0 || len(m.Files) == 0 {
		t.Fatalf("stubs = %d", r.Stubs)
	}
	b, err := os.ReadFile(filepath.Join(dir, "about", "index.html"))
	if err != nil || !strings.Contains(string(b), "<p>about</p>") {
		t.Fatalf("about/index.html = %q, %v", b, err)
	}
	if red, err := os.ReadFile(filepath.Join(dir, "_redirects")); err == nil && strings.Contains(string(red), "/about") {
		t.Fatalf("_redirects has the slash line: %s", red)
	}
	ht, err := os.ReadFile(filepath.Join(dir, HTAccessFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ht), wantSlashRule) || strings.Contains(string(ht), "RedirectMatch") {
		t.Fatalf(".htaccess:\n%s", ht)
	}
}

func TestBuild_SlashOffNoHTAccessRule(t *testing.T) {
	f := newFake("/k3x9-admin", "/")
	f.html("/", "<p>home</p>")
	dir := t.TempDir()
	if _, _, err := Build(context.Background(), f, f.site, dir, BuildOptions{HTAccess: true}); err != nil {
		t.Fatal(err)
	}
	if ht, err := os.ReadFile(filepath.Join(dir, HTAccessFile)); err == nil && strings.Contains(string(ht), "index.html -f") {
		t.Fatalf("slash rule written with the flag off:\n%s", ht)
	}
}

// With the setting off the slash-only redirect is not skipped: it gets its
// stub as before the setting existed, and that stub and the page it points at
// share one output file, which the build reports.
func TestBuild_SlashOffSlashOnlyRedirectGetsStub(t *testing.T) {
	f := newFake("/k3x9-admin", "/contact")
	f.pages["/contact"] = fakeResp{status: 301, loc: "/contact/"}
	f.html("/contact/", "<p>contact</p>")
	_, _, err := Build(context.Background(), f, f.site, t.TempDir(), BuildOptions{HTAccess: true})
	if err == nil || !strings.Contains(err.Error(), "contact/index.html") {
		t.Fatalf("err = %v, want the stub/page collision on contact/index.html", err)
	}
}
