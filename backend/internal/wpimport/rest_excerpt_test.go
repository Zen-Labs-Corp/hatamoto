package wpimport

import "testing"

const restTypes = `{"post":{"slug":"post","rest_base":"posts"},"page":{"slug":"page","rest_base":"pages"}}`

// In the edit context WordPress returns the excerpt the owner wrote as raw ("" when
// none was written) and, as rendered, its own teaser cut from the body. The answers
// are hand-built from the documented REST shape.
func TestRESTExcerptIsTheOneTheOwnerWrote(t *testing.T) {
	page := `[{"id":22,"slug":"about","status":"publish","type":"page","link":"http://x/about/",
 "title":{"rendered":"About","raw":"About"},
 "content":{"rendered":"<h2>Our bakery since 2011</h2><p>We started at a market stall.</p>","raw":"<!-- wp:heading --><h2>Our bakery since 2011</h2><!-- /wp:heading -->"},
 "excerpt":{"rendered":"<p>Our bakery since 2011 We started at a market stall. We still [&hellip;]</p>\n","raw":""}}]`
	posts := `[{"id":45,"slug":"rye","status":"publish","type":"post","link":"http://x/rye/",
 "title":{"rendered":"Rye","raw":"Rye"},"content":{"rendered":"<p>Body.</p>","raw":"<p>Body.</p>"},
 "excerpt":{"rendered":"<p>Fresh rye &amp; butter every Saturday.</p>\n","raw":"Fresh rye &amp; butter every Saturday."}},
 {"id":46,"slug":"members","status":"publish","type":"post","link":"http://x/members/","password":"x",
 "title":{"rendered":"Members","raw":"Members"},"content":{"rendered":"<form>password</form>","raw":"<p>Secret.</p>","protected":true},
 "excerpt":{"rendered":"There is no excerpt because this is a protected post.","raw":""}}]`
	routes := restRoutes(map[string]string{})
	routes["/wp/v2/pages"], routes["/wp/v2/posts"] = page, posts
	routes["/wp/v2/types"] = restTypes
	d := newFormsSite(t, `"wp/v2"`, routes).load(t, true)
	got := map[string]string{}
	for _, it := range d.Items {
		got[it.Slug] = it.Excerpt
	}
	if len(got) != 3 {
		t.Fatalf("items = %+v", d.Items)
	}
	if got["about"] != "" {
		t.Errorf("page excerpt = %q, want none: WordPress made it up from the body", got["about"])
	}
	if got["rye"] != "Fresh rye & butter every Saturday." {
		t.Errorf("post excerpt = %q, want the one the owner wrote", got["rye"])
	}
	if got["members"] != "" {
		t.Errorf("protected post excerpt = %q, want none", got["members"])
	}
}

// Without the application password the items are read in the view context, which
// has no raw excerpt: the rendered one is all there is, and it is kept as before.
func TestRESTExcerptWithoutPasswordKeepsRendered(t *testing.T) {
	page := `[{"id":22,"slug":"about","status":"publish","type":"page","link":"http://x/about/",
 "title":{"rendered":"About"},"content":{"rendered":"<p>Hi.</p>"},
 "excerpt":{"rendered":"<p>Our bakery since 2011 We still [&hellip;]</p>\n"}}]`
	routes := restRoutes(map[string]string{})
	routes["/wp/v2/pages"] = page
	routes["/wp/v2/types"] = restTypes
	d := newFormsSite(t, `"wp/v2"`, routes).load(t, false)
	if len(d.Items) != 1 || d.Items[0].Excerpt != "Our bakery since 2011 We still […]" {
		t.Fatalf("items = %+v", d.Items)
	}
}
