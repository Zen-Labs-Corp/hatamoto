package wpimport

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/media"
)

// The rendered classic gallery of WordPress 7.2, link left at its default
// (the attachment page), as an import from the site's address reads it.
const restGalleryHTML = `<div id='gallery-1' class='gallery galleryid-91 gallery-columns-3 gallery-size-thumbnail'><figure class='gallery-item'>
			<div class='gallery-icon landscape'>
				<a href='http://old.example.test/gallery-chain/'><img width="150" height="150" src="http://old.example.test/wp-content/uploads/2026/12/gallery-chain-150x150.jpg" class="attachment-thumbnail size-thumbnail" alt="" /></a>
			</div></figure><figure class='gallery-item'>
			<div class='gallery-icon landscape'>
				<a href='http://old.example.test/?attachment_id=39'><img width="150" height="150" src="http://old.example.test/wp-content/uploads/2026/12/gallery-brakes-150x150.jpg" class="attachment-thumbnail size-thumbnail" alt="" /></a>
			</div></figure>
		</div>`

func TestAttachmentPagesMapPathsToFiles(t *testing.T) {
	got := attachmentPages([]Media{
		{ID: "40", Link: "http://old.example.test/gallery-chain/"},
		{ID: "39", Link: "http://old.example.test/?attachment_id=39"}, // plain permalinks: found by id
		{ID: "12", Link: "http://old.example.test/2026/12/winter/brakes-2/"},
		{ID: "13"},
	})
	want := map[string]string{"/gallery-chain": "40", "/2026/12/winter/brakes-2": "12"}
	if len(got) != len(want) {
		t.Fatalf("attachmentPages = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("attachmentPages[%q] = %q, want %q", k, got[k], v)
		}
	}
}

// Both attachment page links of a gallery point at the imported files, and
// the page address (not the ?attachment_id= one) is kept for its redirect.
func TestRewriterLinksAttachmentPagesToTheirFile(t *testing.T) {
	lib := []Media{
		{ID: "40", URL: "http://old.example.test/wp-content/uploads/2026/12/gallery-chain.jpg", Title: "gallery-chain",
			Link: "http://old.example.test/gallery-chain/"},
		{ID: "39", URL: "http://old.example.test/wp-content/uploads/2026/12/gallery-brakes.jpg", Title: "gallery-brakes",
			Link: "http://old.example.test/gallery-brakes/"},
	}
	r := &Runner{media: newMediaRegistry(), mediaByID: MediaByID(lib), attachPages: attachmentPages(lib)}
	for i, f := range []string{"/media/u/chain.jpg", "/media/u/brakes.jpg"} {
		u := f
		r.media.add(&lib[i], &media.Media{PublicURL: &u})
	}
	rw := &Rewriter{Hosts: map[string]bool{"old.example.test": true}, Media: r.resolveMedia(context.Background()),
		Entity:     func(string, url.Values) (EntityRef, bool) { return EntityRef{}, false },
		Attachment: r.attachmentFile(context.Background())}
	out, st := rw.Rewrite(restGalleryHTML)
	for _, want := range []string{`<a href="/media/u/chain.jpg"><img`, `<a href="/media/u/brakes.jpg"><img`, `src="/media/u/chain.jpg"`} {
		if !strings.Contains(out, want) {
			t.Errorf("rewrite lacks %s:\n%s", want, out)
		}
	}
	if len(st.UnresolvedLinks) != 0 {
		t.Errorf("attachment pages left unresolved: %v", st.UnresolvedLinks)
	}
	if got := r.attachLinked["/gallery-chain"]; got.file != "/media/u/chain.jpg" || got.title != "gallery-chain" {
		t.Errorf("attachLinked[/gallery-chain] = %+v", got)
	}
	if len(r.attachLinked) != 1 {
		t.Errorf("attachLinked = %v, want only the page address", r.attachLinked)
	}

	// A file that was not imported leaves its link to the probe, as before.
	r2 := &Runner{media: newMediaRegistry(), mediaByID: MediaByID(lib), attachPages: attachmentPages(lib), opts: Options{SkipMedia: true}}
	rw.Attachment = r2.attachmentFile(context.Background())
	if _, st := rw.Rewrite(`<a href="http://old.example.test/gallery-chain/">x</a>`); len(st.UnresolvedLinks) != 1 {
		t.Errorf("a file that is not here resolved: %v", st.UnresolvedLinks)
	}
}
