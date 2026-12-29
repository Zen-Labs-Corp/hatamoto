package wpimport

import (
	"strings"
	"testing"
)

func serverPathsDump(permalink string) *Dump {
	page := func(id, parent, slug, path string) Item {
		return Item{ID: id, ParentID: parent, Type: "page", Slug: slug, Title: slug, Status: wpPublish, Link: "https://old.example.test" + path}
	}
	return &Dump{Site: Site{URL: "https://old.example.test", Permalink: permalink}, Items: []Item{
		page("1", "", "api", "/api/"), page("2", "1", "docs", "/api/docs/"), page("3", "", "media", "/media/"),
		page("4", "", "health", "/health/"), page("5", "", "preview", "/preview/"), page("6", "5", "sale", "/preview/sale/"),
		page("7", "", "about", "/about/"),
		{ID: "8", Type: "artist", Slug: "ann", Title: "Ann", Status: wpPublish, Link: "https://old.example.test/auth/ann/"},
	}}
}

func TestServerPathsWarning(t *testing.T) {
	w := serverPathsWarning(serverPathsDump("/%postname%/"))
	for _, want := range []string{"3 addresses", "/api/ -> /api-page/", "/api/docs/ -> /api-page/docs/", "/auth/ann/ (cannot be opened here"} {
		if !strings.Contains(w, want) {
			t.Errorf("warning lacks %q: %s", want, w)
		}
	}
	for _, no := range []string{"/media", "/health", "/preview", "/about"} {
		if strings.Contains(w, no) {
			t.Errorf("warning names %s, which opens: %s", no, w)
		}
	}
	w = serverPathsWarning(serverPathsDump("/%postname%"))
	for _, want := range []string{"5 addresses", "/health -> /health-page", "/preview/sale -> /preview-page/sale"} {
		if !strings.Contains(w, want) {
			t.Errorf("without trailing slashes: warning lacks %q: %s", want, w)
		}
	}
	d := serverPathsDump("/%postname%/")
	d.Items = d.Items[6:7]
	if w := serverPathsWarning(d); w != "" {
		t.Errorf("nothing is kept by the server, got %q", w)
	}
	// The old address of a WordPress in a directory can redirect like any other.
	d.Site.HomePath, d.Items[0].Slug, d.Items[0].Link = "/wp", "api", "https://old.example.test/wp/api/"
	if w := serverPathsWarning(d); w != "" {
		t.Errorf("WordPress in a directory: got %q", w)
	}
}

func TestFreeSlug(t *testing.T) {
	taken := func(s string) bool { return s == "api-page" }
	for _, tc := range []struct{ typ, slug, want string }{{"page", "api", "api-page-2"}, {"page", "admin", "admin-page"}, {"post", "api", "api-post"}, {"page", "about", "about"}, {"page", "media", "media"}} {
		if got := freeSlug(tc.typ, tc.slug, nil, true, taken); got != tc.want {
			t.Errorf("freeSlug(%s, %s) = %s, want %s", tc.typ, tc.slug, got, tc.want)
		}
	}
}

func TestStartsWithSlug(t *testing.T) {
	for _, tc := range []struct {
		schema, pattern string
		want            bool
	}{{"page", "", true}, {"post", "", false}, {"page", "/{path}", true}, {"post", "/{slug}", true}, {"post", "/{year}/{slug}", false}, {"post", "/api/{slug}", false}, {"page", "bad", false}} {
		if got := startsWithSlug(tc.schema, tc.pattern); got != tc.want {
			t.Errorf("startsWithSlug(%q, %q) = %v, want %v", tc.schema, tc.pattern, got, tc.want)
		}
	}
}
