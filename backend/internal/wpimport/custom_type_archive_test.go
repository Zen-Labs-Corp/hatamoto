package wpimport

import (
	"strings"
	"testing"
)

func archiveItem(id, typ, status, link string) string {
	return `<item><title>T` + id + `</title><link>` + link + `</link><content:encoded><![CDATA[<p>x</p>]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_name>item-` + id + `</wp:post_name><wp:status>` + status + `</wp:status>
<wp:post_type>` + typ + `</wp:post_type></item>`
}

func TestWXRCustomTypeGuessesArchive(t *testing.T) {
	t.Parallel()
	doc := frontPageWXR("https://example.com", archiveItem("1", "book", "publish", "https://example.com/books/item-1/"))
	d, err := ParseWXR(strings.NewReader(doc), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Detect.CustomTypes) != 1 {
		t.Fatalf("custom types = %+v", d.Detect.CustomTypes)
	}
	if ct := d.Detect.CustomTypes[0]; ct.Slug != "book" || !ct.ArchiveGuess || ct.HasArchive {
		t.Fatalf("custom type = %+v", ct)
	}
	// A type the selection leaves out is gone, so it gets no schema and no archive.
	Selection{Types: []string{"event"}}.Apply(d)
	if len(d.Detect.CustomTypes) != 0 {
		t.Fatalf("left-out type kept: %+v", d.Detect.CustomTypes)
	}
}

func TestCustomTypeSettingsArchive(t *testing.T) {
	t.Parallel()
	book := func(link string) []Item {
		return []Item{{ID: "1", Type: "book", Status: wpPublish, Slug: "a", Link: link}}
	}
	cases := []struct {
		name        string
		ct          CustomType
		items       []Item
		home        string
		wantArchive string
		wantGuess   string
	}{
		{"rest true", CustomType{Slug: "book", HasArchive: true}, book("https://example.com/books/a/"), "", "/books", ""},
		{"rest false", CustomType{Slug: "book"}, book("https://example.com/books/a/"), "", "", ""},
		{"rest string slug", CustomType{Slug: "book", HasArchive: true, ArchiveSlug: "library"}, book("https://example.com/books/a/"), "", "/library", ""},
		{"rest bad slug", CustomType{Slug: "book", HasArchive: true, ArchiveSlug: "../x"}, book("https://example.com/books/a/"), "", "/books", ""},
		{"rest string no links", CustomType{Slug: "book", HasArchive: true, ArchiveSlug: "library"}, nil, "", "/library", ""},
		{"wxr guess", CustomType{Slug: "book", ArchiveGuess: true}, book("https://example.com/books/a/"), "", "/books", "/books"},
		{"wxr plain links", CustomType{Slug: "book", ArchiveGuess: true}, book("https://example.com/?book=a"), "", "", ""},
		{"wxr page at path", CustomType{Slug: "book", ArchiveGuess: true}, append(book("https://example.com/books/a/"),
			Item{ID: "2", Type: "page", Status: wpPublish, Slug: "books", Link: "https://example.com/books/"}), "", "", ""},
		{"wxr draft page does not block", CustomType{Slug: "book", ArchiveGuess: true}, append(book("https://example.com/books/a/"),
			Item{ID: "2", Type: "page", Status: wpDraft, Slug: "books", Link: "https://example.com/books/"}), "", "/books", "/books"},
		{"wxr mixed prefixes", CustomType{Slug: "book", ArchiveGuess: true}, append(book("https://example.com/portfolio/web/a/"),
			Item{ID: "2", Type: "book", Status: wpPublish, Slug: "y", Link: "https://example.com/portfolio/print/y/"}), "", "", ""},
		{"wxr all agree", CustomType{Slug: "book", ArchiveGuess: true}, append(book("https://example.com/portfolio/web/a/"),
			Item{ID: "2", Type: "book", Status: wpPublish, Slug: "y", Link: "https://example.com/portfolio/web/y/"}), "", "/portfolio/web", "/portfolio/web"},
		{"wxr subdir home", CustomType{Slug: "book", ArchiveGuess: true}, book("https://example.com/wp/books/a/"), "/wp", "/books", "/books"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, guessed := customTypeSettings(c.ct, c.ct.Slug, c.items, c.home)
			arch, _ := got["archive_path"].(string)
			if arch != c.wantArchive || guessed != c.wantGuess {
				t.Fatalf("archive_path = %q guessed = %q, want %q %q (settings %v)", arch, guessed, c.wantArchive, c.wantGuess, got)
			}
		})
	}
}

func TestRESTHasArchive(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   any
		has  bool
		slug string
	}{
		{true, true, ""}, {false, false, ""}, {nil, false, ""}, {"", false, ""},
		{"products", true, "products"}, {"/products/", true, "products"}, {1.0, false, ""}, {"a//b", false, ""},
	}
	for _, c := range cases {
		if has, slug := restHasArchive(c.in); has != c.has || slug != c.slug {
			t.Errorf("restHasArchive(%#v) = %v, %q; want %v, %q", c.in, has, slug, c.has, c.slug)
		}
	}
}
