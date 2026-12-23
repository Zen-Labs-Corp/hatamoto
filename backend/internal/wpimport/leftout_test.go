package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func wooItem(id, slug, title, body string) string {
	return `<item><title>` + title + `</title><link>https://example.com/` + slug + `/</link><content:encoded><![CDATA[` + body + `]]></content:encoded>
<wp:post_id>` + id + `</wp:post_id><wp:post_name>` + slug + `</wp:post_name><wp:status>publish</wp:status>
<wp:post_type>page</wp:post_type></item>`
}

func hasURLPath(urls []string, path string) bool {
	return slices.ContainsFunc(urls, func(u string) bool { return strings.HasSuffix(u, path) })
}

func TestWooCommercePagesLeftOutOfWXR(t *testing.T) {
	t.Parallel()

	d, err := ParseWXR(strings.NewReader(unroutedWXR(
		wooItem("1", "cart", "Cart", "[woocommerce_cart]"),
		wooItem("2", "checkout", "Checkout", "<!-- wp:woocommerce/checkout /-->"),
		wooItem("3", "my-account", "My account", "[woocommerce_my_account]"),
		wooItem("4", "about", "About", "<p>x</p>"),
	)), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Items) != 1 || d.Items[0].Slug != "about" || len(d.WooPages) != 3 {
		t.Fatalf("items %d (%v), woo pages %d", len(d.Items), typesOf(d), len(d.WooPages))
	}
	w := strings.Join(d.Warnings, "\n")
	if strings.Count(w, "WooCommerce pages not imported") != 1 || !strings.Contains(w, "3 WooCommerce pages not imported") || !strings.Contains(w, "Cart, Checkout, My account") {
		t.Errorf("warnings %q", w)
	}
	if !hasURLPath(d.OldURLs, "/about/") || hasURLPath(d.OldURLs, "/cart/") {
		t.Errorf("old URLs %v", d.OldURLs)
	}
}

func TestWooCommerceSlugWithoutMarkerKept(t *testing.T) {
	t.Parallel()

	d, err := ParseWXR(strings.NewReader(unroutedWXR(wooItem("1", "cart", "Cart", "<p>Shopping cart museum</p>"))), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Items) != 1 || len(d.WooPages) != 0 || strings.Contains(strings.Join(d.Warnings, "\n"), "WooCommerce") {
		t.Errorf("items %d, woo pages %d, warnings %v", len(d.Items), len(d.WooPages), d.Warnings)
	}
}

func TestWooCommercePagesLeftOutOverREST(t *testing.T) {
	t.Parallel()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		w.Header().Set("X-WP-TotalPages", "1")
		page := func(id int, slug string) string {
			return fmt.Sprintf(`{"id":%d,"slug":%q,"status":"publish","link":"%s/%s/","title":{"rendered":%q},"content":{"rendered":"<div class=\"woocommerce\"></div>"}}`, id, slug, srv.URL, slug, slug)
		}
		switch route {
		case "/", "":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"name":"Shop","url":"`+srv.URL+`","namespaces":["wp/v2","wc/v3"]}`)
		case "/wp/v2/types":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"page":{"slug":"page","name":"Pages","rest_base":"pages"},"3d-flip-book":{"slug":"3d-flip-book","name":"Flip books","rest_base":"3d-flip-book"}}`)
		case "/wp/v2/pages":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, "["+strings.Join([]string{page(1, "cart"), page(2, "checkout"), page(3, "my-account"), page(4, "about")}, ",")+"]")
		case "/wp/v2/3d-flip-book":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, "["+page(5, "a")+"]")
		case "/wp-sitemap.xml", "/sitemap.xml":
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, `<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`)
			for _, p := range []string{"cart", "checkout", "my-account", "about", "3d-flip-book/a"} {
				fmt.Fprintf(w, "<url><loc>%s/%s/</loc></url>", srv.URL, p)
			}
			fmt.Fprint(w, `</urlset>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range d.Items {
		if wooPageSlugs[it.Slug] {
			t.Errorf("%s was imported", it.Slug)
		}
	}
	if len(d.WooPages) != 3 {
		t.Errorf("woo pages %d", len(d.WooPages))
	}
	for _, p := range []string{"/cart/", "/checkout/", "/my-account/"} {
		if hasURLPath(d.OldURLs, p) {
			t.Errorf("old URLs keep %s: %v", p, d.OldURLs)
		}
	}
	if !hasURLPath(d.OldURLs, "/about/") {
		t.Errorf("old URLs lost /about/: %v", d.OldURLs)
	}
	w := strings.Join(d.Warnings, "\n")
	if !strings.Contains(w, "3 WooCommerce pages not imported") || !strings.Contains(w, "1 3d-flip-book items not imported unless chosen") {
		t.Errorf("warnings %q", w)
	}
}

// On a plain-permalink site every address is "/?page_id=N": only the query
// tells the set-aside page from the home page and the other pages.
func TestWooPagesLeaveOnlyTheirOwnQueryURLOut(t *testing.T) {
	t.Parallel()

	page := func(id int, status, body string) Item {
		return Item{ID: fmt.Sprint(id), Type: "page", Status: status, Title: "P", Content: body, Link: fmt.Sprintf("https://example.com/?page_id=%d", id)}
	}
	d := &Dump{
		Items: []Item{page(7, wpPublish, "[woocommerce_cart]"), page(8, wpPublish, "<p>x</p>"), page(9, wpDraft, "[woocommerce_checkout]")},
		OldURLs: []string{
			"https://example.com/", "https://example.com/?page_id=7", "https://example.com/?page_id=8", "https://example.com/?page_id=9",
		},
	}
	leaveOutByDefault(d)
	want := []string{"https://example.com/", "https://example.com/?page_id=8", "https://example.com/?page_id=9"}
	if !slices.Equal(d.OldURLs, want) {
		t.Errorf("old URLs %v, want %v", d.OldURLs, want)
	}
}
