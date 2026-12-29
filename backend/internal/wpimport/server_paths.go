package wpimport

import (
	"context"
	"fmt"
	"strings"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/urlpattern"
)

// WordPress has no page address of its own at /api/, /admin/ or /health, so a
// site can have pages there. This server answers those addresses itself (see
// urlpattern.ServerOwned): a page imported at one could never be opened, and a
// redirect from it would never run. Such a page gets a free address, and the
// scan and the report name the old and the new one.

// freeSlug is slug, or a free one ("api-page") when the server answers at the
// address of a top-level item with that slug, or at one of its children
// ("/preview/sale"). taken reports a slug that is in use.
func freeSlug(typ, slug string, children []string, slash bool, taken func(string) bool) string {
	owned := urlpattern.ServerOwned("/"+slug, slash)
	for _, c := range children {
		owned = owned || urlpattern.ServerOwned("/"+slug+"/"+c, slash)
	}
	if !owned {
		return slug
	}
	suffix := "-page"
	if typ == "post" {
		suffix = "-post"
	}
	free := slug + suffix
	for n := 2; taken(free) && n <= maxSlugTries; n++ {
		free = fmt.Sprintf("%s%s-%d", slug, suffix, n)
	}
	return free
}

// childSlugs lists the slugs of the items directly under each parent id.
func childSlugs(items []Item) map[string][]string {
	out := map[string][]string{}
	for i := range items {
		if it := &items[i]; it.ParentID != "" && it.Status != wpTrash {
			out[it.ParentID] = append(out[it.ParentID], decodeSlug(it.Slug))
		}
	}
	return out
}

// startsWithSlug reports whether the first segment of a top-level entry's
// address is its slug under pattern ("" is the default of the schema).
func startsWithSlug(schema, pattern string) bool {
	if pattern == "" {
		return schema == "page"
	}
	p, err := urlpattern.Parse(pattern)
	if err != nil {
		return false
	}
	switch p.Segments()[0].Token {
	case urlpattern.TokenSlug, urlpattern.TokenPath, urlpattern.TokenParent:
		return true
	}
	return false
}

// slugOffServerPaths is the slug of ii, moved off an address the server keeps.
// Its children follow by themselves. Every run does this, also for an item an
// earlier version imported at such an address: nobody could open it there.
func (r *Runner) slugOffServerPaths(ctx context.Context, it *Item, ii entity.ImportItem, site string) string {
	if ii.ParentKey != "" || ii.Locale != site {
		return ii.Slug
	}
	sc, err := r.schema(ctx, ii.SchemaSlug)
	if err != nil {
		return ii.Slug // the import of the item reports it
	}
	st, err := sc.URLSettings()
	if err != nil || !startsWithSlug(ii.SchemaSlug, st.URLPattern) {
		return ii.Slug
	}
	if !r.slashRead {
		r.loadSlash(ctx)
		r.slashRead = true
	}
	if r.children == nil {
		r.children = childSlugs(r.dump.Items)
	}
	held := r.publishedSlugs()[ii.SchemaSlug]
	return freeSlug(it.Type, ii.Slug, r.children[it.ID], r.slash, func(s string) bool { return held[s] != "" })
}

// serverPathConflict is the report line for an old address no redirect can
// answer, because the server does. to is where the content lives now.
func (r *Runner) serverPathConflict(old, to string) (URLConflict, bool) {
	if !urlpattern.ServerOwned(old, r.slash) {
		return URLConflict{}, false
	}
	c := URLConflict{URL: old, Target: to}
	switch {
	case normPath(to) == old:
		c.Reason = "the server keeps this address for itself, so the page cannot be opened: give it another address"
	case urlpattern.ServerOwned(to, r.slash):
		c.Reason = "the server keeps this address for itself, so the page cannot be opened, and neither can its address here, " + r.publicPath(to) + ": give it another one"
	default:
		c.Reason = "the server keeps this address for itself, so no redirect can work here; the page is now at " + r.publicPath(to) + ". Links and menus on this site use the new address; change the links to it on other sites"
	}
	return c, true
}

// serverPathsMax is how many addresses the scan warning names.
const serverPathsMax = 5

// serverPathsWarning is the scan line that names the published items whose
// address the server keeps, with the address they get, or "" for none.
func serverPathsWarning(d *Dump) string {
	slash := PermalinkTrailingSlash(d.Site.Permalink)
	children := childSlugs(d.Items)
	slugs := map[string]bool{} // published slugs per type
	for i := range d.Items {
		if it := &d.Items[i]; it.Status == wpPublish {
			slugs[it.Type+"/"+decodeSlug(it.Slug)] = true
		}
	}
	// The first segment of a page's address becomes the new slug of the page
	// at the top of its tree.
	moved := map[string]string{}
	pattern, _ := PatternFromPermalink(d.Site.Permalink)
	for i := range d.Items {
		it := &d.Items[i]
		if it.ParentID != "" || (it.Type != "page" && (it.Type != "post" || pattern == "" || !startsWithSlug("post", pattern))) {
			continue
		}
		slug := decodeSlug(it.Slug)
		free := freeSlug(it.Type, slug, children[it.ID], slash, func(s string) bool { return slugs[it.Type+"/"+s] })
		if free != slug {
			moved[it.Type+"/"+slug] = free
		}
	}
	var lines []string
	n := 0
	for i := range d.Items {
		it := &d.Items[i]
		if it.Status != wpPublish || it.Link == "" {
			continue
		}
		// The address as it is outside: a WordPress in a directory (/wp/api/)
		// has an old address that can redirect like any other.
		old := normPath(pathOf(it.Link))
		if !urlpattern.ServerOwned(old, slash) {
			continue
		}
		if n++; len(lines) == serverPathsMax {
			continue
		}
		first, rest, nested := strings.Cut(strings.TrimPrefix(old, "/"), "/")
		to, ok := moved[it.Type+"/"+first]
		if !ok {
			lines = append(lines, urlpattern.PublicPath(old, slash)+" (cannot be opened here: give it another address after the import)")
			continue
		}
		to = "/" + to
		if nested {
			to += "/" + rest
		}
		lines = append(lines, urlpattern.PublicPath(old, slash)+" -> "+urlpattern.PublicPath(to, slash))
	}
	if n == 0 {
		return ""
	}
	head := fmt.Sprintf("%d addresses are kept by the server for itself, so the content there gets a new address", n)
	if n == 1 {
		head = "1 address is kept by the server for itself, so the content there gets a new address"
	}
	w := head + " and no redirect can work: " + strings.Join(lines, ", ")
	if more := n - len(lines); more > 0 {
		w += fmt.Sprintf(" and %d more", more)
	}
	return w + ". Links and menus are changed for you; links on other sites are not"
}
