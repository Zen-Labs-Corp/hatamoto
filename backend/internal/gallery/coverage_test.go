package gallery

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestKindDeclaredFromLayouts(t *testing.T) {
	theme := fstest.MapFS{
		"layouts/base.html":         {},
		"layouts/error.html":        {},
		"layouts/comment-form.html": {},
		"layouts/coming-soon.html":  {},
		"layouts/single-post.html":  {},
		"layouts/taxonomy.html":     {},
		"layouts/author.html":       {},
		"layouts/search.html":       {},
		"layouts/404.html":          {},
		"layouts/notes.txt":         {},
	}
	got, err := DeclaredKinds(theme)
	if err != nil {
		t.Fatal(err)
	}
	want := []Kind{"archive", "author", "home", "notfound", "page", "search", "single", "taxonomy"}
	if !slices.Equal(got, want) {
		t.Errorf("kinds = %v, want %v", got, want)
	}
}

func TestKindDeclaredWithoutLayoutsDir(t *testing.T) {
	got, err := DeclaredKinds(fstest.MapFS{"theme.json": {}})
	if err != nil {
		t.Fatal(err)
	}
	want := []Kind{"archive", "home", "notfound", "page", "single"}
	if !slices.Equal(got, want) {
		t.Errorf("kinds = %v, want %v", got, want)
	}
}

func fixtureSeeded() *Seeded {
	return &Seeded{
		SiteName:      "Fixture Site",
		Home:          EntryRef{URL: "/", Title: "Fixture Site"},
		FirstPost:     EntryRef{URL: "/hello", Title: "Hello & Welcome"},
		FirstPage:     EntryRef{URL: "/about", Title: "About"},
		FirstCategory: EntryRef{URL: "/category/news", Title: "News"},
		Author:        EntryRef{URL: "/author/fixture", Title: "Fixture Author"},
		PostArchive:   "/journal",
		SearchWord:    "Hello",
	}
}

func TestKindProbesFromSeed(t *testing.T) {
	kinds := []Kind{"archive", "author", "home", "notfound", "page", "search", "single", "taxonomy"}
	probes, reasons := Probes(kinds, fixtureSeeded())
	if len(reasons) != 0 || len(probes) != len(kinds) {
		t.Fatalf("probes = %d, reasons = %v", len(probes), reasons)
	}
	for _, p := range probes {
		if p.Kind == KindNotFound && (p.Path != "/404.html" || p.Status != 404) {
			t.Errorf("notfound probe = %+v", p)
		}
		if p.Kind == KindSearch && p.Path != "/search?q=Hello" {
			t.Errorf("search probe path = %q", p.Path)
		}
	}
}

func TestKindProbesMissingSeedData(t *testing.T) {
	s := fixtureSeeded()
	s.Author = EntryRef{}
	probes, reasons := Probes([]Kind{"author", "home"}, s)
	if len(probes) != 1 || probes[0].Kind != KindHome {
		t.Errorf("probes = %+v", probes)
	}
	if len(reasons) != 1 || reasons[0] != `kind "author": the seed has no author` {
		t.Errorf("reasons = %v", reasons)
	}
}

func TestKindCheckResults(t *testing.T) {
	f := newFakeSource()
	f.html("/", "<h1>Fixture Site</h1>")
	f.html("/hello", "<h1>Hello &amp; Welcome</h1>")
	f.html("/journal", "   ")
	f.pages["/about"] = fakePage{500, "text/html", "<p>boom</p>"}
	f.put("/author/fixture", "application/json", "{}")
	f.html("/category/news", "<h1>Other</h1>")
	f.pages["/404.html"] = fakePage{404, "text/html; charset=utf-8", "<h1>Not found</h1>"}

	kinds := []Kind{"archive", "author", "home", "notfound", "page", "single", "taxonomy"}
	probes, reasons := Probes(kinds, fixtureSeeded())
	if len(reasons) != 0 {
		t.Fatal(reasons)
	}
	got := map[Kind]KindResult{}
	for _, r := range CheckKinds(t.Context(), f, probes) {
		got[r.Kind] = r
	}
	for k, reason := range map[Kind]string{
		"home":     "",
		"single":   "",
		"notfound": "",
		"archive":  `kind "archive": body empty`,
		"page":     `kind "page": status 500`,
		"author":   `kind "author": content type "application/json" is not html`,
		"taxonomy": `kind "taxonomy": title "News" not found`,
	} {
		r := got[k]
		if r.Reason != reason || r.OK != (reason == "") {
			t.Errorf("%s: OK=%v reason=%q, want %q", k, r.OK, r.Reason, reason)
		}
	}
	if !strings.Contains(got["single"].Path, "hello") || got["single"].Bytes == 0 {
		t.Errorf("single result = %+v", got["single"])
	}
}
