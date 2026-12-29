package wpimport

import (
	"fmt"
	"html"
	"net/url"
	"strings"
)

// itemTerms collects the terms that only the items of an export name. Tools >
// Export > All content lists every category and tag of the site first; an
// export of posts alone has no such list, only the slug and name on each post.
type itemTerms struct {
	known map[TermRef]bool
	added []Term
}

func newItemTerms(listed []Term) *itemTerms {
	t := &itemTerms{known: map[TermRef]bool{}}
	for _, l := range listed {
		t.known[TermRef{l.Taxonomy, l.Slug}] = true
	}
	return t
}

func (t *itemTerms) add(ref TermRef, name string) {
	if ref.Slug == "" || t.known[ref] {
		return
	}
	t.known[ref] = true
	t.added = append(t.added, Term{Taxonomy: ref.Taxonomy, Slug: ref.Slug, Name: firstNonEmpty(html.UnescapeString(strings.TrimSpace(name)), ref.Slug)})
}

func (t *itemTerms) warning() string {
	return fmt.Sprintf("This export file does not list %d of its categories and tags, as a file with posts only does not. They were read from the posts, "+
		"without descriptions and parent categories. Export All content in WordPress (Tools > Export) to bring those too.", len(t.added))
}

// setTermLinks gives the categories and tags whose slug changes on import
// their WordPress address, so the old archive is redirected. An export file
// does not say it. It is /category/ or /tag/ after the fixed start of the
// permalink structure, unless the owner chose other words in Settings >
// Permalinks, which the file does not say either.
func setTermLinks(d *Dump) {
	front, _, ok := strings.Cut(d.Site.Permalink, "%")
	if !ok || d.Site.URL == "" {
		return // plain permalinks: ?cat=3
	}
	parent := map[TermRef]string{}
	for _, t := range d.Terms {
		parent[TermRef{t.Taxonomy, t.Slug}] = t.ParentSlug
	}
	root := strings.TrimRight(d.Site.URL, "/") + strings.TrimRight(front, "/")
	for i := range d.Terms {
		t := &d.Terms[i]
		base := map[string]string{"category": "/category/", "post_tag": "/tag/"}[t.Taxonomy]
		if base == "" || t.Link != "" {
			continue
		}
		if un, err := url.PathUnescape(t.Slug); err != nil || termSlug(*t) == un {
			continue
		}
		path := t.Slug
		for p, n := t.ParentSlug, 0; p != "" && n < 10; n++ {
			path, p = p+"/"+path, parent[TermRef{t.Taxonomy, p}]
		}
		t.Link = root + base + path + "/"
	}
}
