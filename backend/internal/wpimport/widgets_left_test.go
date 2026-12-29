package wpimport

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// widgetWP is a WordPress with widgets in a sidebar and a footer. The sidebar
// shows on posts only, and the widget routes need a login.
func widgetWP(t *testing.T, mayRead bool) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const footer = `<div class="widget woocommerce widget_product_search"><form></form></div>
<div class="footer-widgets"><div id="block-2" class="widget widget_block"><div class="wp-block-group"><h2>Opening hours</h2><p>Mon to Fri</p></div></div>
<div id="block-3" class="widget widget_block widget_text"><p>Call us on the number below or drop in at the harbour</p></div></div>`
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<html><body>`+footer+`</body></html>`)
			return
		case "/a/":
			fmt.Fprint(w, `<html><body><aside id="secondary" class="widget-area"><section id="search-2" class="widget widget_search"><form></form></section></aside>`+footer+`</body></html>`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		_, _, login := r.BasicAuth()
		switch route := strings.TrimPrefix(r.URL.Path, "/wp-json"); route {
		case "/", "":
			fmt.Fprintf(w, `{"name":"Widgets","url":%q,"home":%q,"namespaces":["wp/v2"],"authentication":{"application-passwords":{}}}`, srv.URL, srv.URL)
		case "/wp/v2/users/me":
			fmt.Fprint(w, `{"id":1}`)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","name":"Posts","rest_base":"posts"}}`)
		case "/wp/v2/posts":
			fmt.Fprintf(w, `[{"id":1,"slug":"a","status":"publish","link":"%s/a/","title":{"rendered":"A"},"content":{"rendered":"<p>x</p>"}}]`, srv.URL)
		case "/wp/v2/sidebars", "/wp/v2/widgets":
			switch {
			case !login || !mayRead:
				w.WriteHeader(http.StatusForbidden)
				fmt.Fprint(w, `{"code":"rest_cannot_manage_widgets"}`)
			case route == "/wp/v2/sidebars":
				fmt.Fprint(w, `[{"id":"wp_inactive_widgets","name":"Inactive widgets","status":"inactive"},{"id":"sidebar-1","name":"Main &amp; blog","status":"active"},{"id":"footer-1","name":"Footer","status":"active"},{"id":"footer-2","name":"Empty","status":"active"}]`)
			default:
				fmt.Fprint(w, `[{"id":"search-2","id_base":"search","sidebar":"sidebar-1","rendered":""},{"id":"text-9","id_base":"text","sidebar":"wp_inactive_widgets","rendered":"<p>parked</p>"},
{"id":"block-2","id_base":"block","sidebar":"footer-1","rendered":"<div id=\"block-2\" class=\"widget widget_block\"><h2>Opening hours</h2></div>"},
{"id":"block-3","id_base":"block","sidebar":"footer-1","rendered":"<div class=\"widget widget_block widget_recent_entries\"><ul></ul></div>"}]`)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Sidebar and footer widgets stay behind, and neither the scan nor the report
// said so.
func TestRESTScanNamesTheWidgetsLeftBehind(t *testing.T) {
	t.Run("with a login", func(t *testing.T) {
		w := leftWarnings(t, widgetWP(t, true), "owner", "abcd efgh")
		if want := `3 widgets of the old site not imported. Main & blog: search; Footer: block "Opening hours", recent entries. Add`; !strings.Contains(w, want) {
			t.Errorf("warnings %q lack %q", w, want)
		}
		if strings.Contains(w, "parked") || strings.Contains(w, "Empty") {
			t.Errorf("names what the old site does not show: %q", w)
		}
	})
	for name, user := range map[string]string{"without a login": "", "with a login that may not read widgets": "editor"} {
		t.Run(name, func(t *testing.T) {
			pass := ""
			if user != "" {
				pass = "abcd efgh"
			}
			w := leftWarnings(t, widgetWP(t, false), user, pass)
			if want := `3 widgets of the old site not imported (seen on the public pages; the list can be incomplete). block "Opening hours", text "Call us on the number below or drop in at...", search. Add`; !strings.Contains(w, want) {
				t.Errorf("warnings %q lack %q", w, want)
			}
		})
	}
	t.Run("a site without widgets", func(t *testing.T) {
		if w := leftWarnings(t, leftWP(t, false), "", ""); strings.Contains(w, "widget") {
			t.Errorf("warns about widgets: %q", w)
		}
	})
}

func TestExportFileSaysWidgetsAreNotInIt(t *testing.T) {
	d, err := ParseWXR(strings.NewReader(`<?xml version="1.0"?><rss xmlns:wp="http://wordpress.org/export/1.2/"><channel><title>Old</title><link>https://old.example</link><wp:base_blog_url>https://old.example</wp:base_blog_url></channel></rss>`), WXROptions{})
	if err != nil {
		t.Fatal(err)
	}
	if w := strings.Join(Scan(d, "x").Warnings, "\n"); !strings.Contains(w, "Widgets (the blocks in a sidebar or footer of the old site) are not in an export file") {
		t.Errorf("warnings = %q", w)
	}
}
