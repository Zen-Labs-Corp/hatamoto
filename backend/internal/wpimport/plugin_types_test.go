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

// pluginTypeSite is a WordPress site with a plugin that serves its type under
// its own namespace (popup), one that lists a type without a route (cta), and a
// type WordPress has no page for (venue).
func pluginTypeSite(t *testing.T, posts int) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		w.Header().Set("X-WP-TotalPages", "1")
		w.Header().Set("Content-Type", "application/json")
		item := func(id int, typ string) {
			fmt.Fprintf(w, `[{"id":%d,"slug":"%s-one","type":%q,"status":"publish","link":"%s/%s-one/","title":{"rendered":%q},"content":{"rendered":"<p>Text</p>"}}]`, id, typ, typ, srv.URL, typ, typ)
		}
		switch route {
		case "/", "":
			fmt.Fprint(w, `{"name":"Studio","url":"`+srv.URL+`","namespaces":["wp/v2","popup-maker/v2"]}`)
		case "/wp/v2/types":
			view := func(v bool) string {
				if r.URL.Query().Get("context") != "edit" {
					return ""
				}
				return fmt.Sprintf(`,"viewable":%v`, v)
			}
			fmt.Fprint(w, `{"post":{"slug":"post","rest_base":"posts","rest_namespace":"wp/v2"`+view(true)+`},
				"cta":{"slug":"cta","rest_base":"ctas","rest_namespace":"wp/v2"`+view(false)+`},
				"popup":{"slug":"popup","rest_base":"popups","rest_namespace":"popup-maker/v2"`+view(false)+`},
				"broken":{"slug":"broken","rest_base":"broken","rest_namespace":"broken/v1"`+view(true)+`},
				"venue":{"slug":"venue","rest_base":"venues"`+view(false)+`},
				"project":{"slug":"project","rest_base":"projects","rest_namespace":"wp/v2"`+view(true)+`}}`)
		case "/wp/v2/posts":
			if posts != http.StatusOK {
				w.WriteHeader(posts)
				return
			}
			item(1, "post")
		case "/popup-maker/v2/popups":
			item(2, "popup")
		case "/broken/v1/broken":
			fmt.Fprint(w, `{"items":"not a list"}`)
		case "/wp/v2/venues":
			item(3, "venue")
		case "/wp/v2/projects":
			item(4, "project")
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"code":"rest_no_route"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func loadPluginTypes(t *testing.T, posts int, authed bool) (*Dump, error) {
	t.Helper()
	o := RESTOptions{ClientOptions: ClientOptions{URL: pluginTypeSite(t, posts).URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}}
	if authed {
		o.User, o.AppPassword = "owner", "app pass"
	}
	src, err := NewRESTSource(o)
	if err != nil {
		t.Fatal(err)
	}
	return src.Load(context.Background())
}

func TestPluginTypesDoNotStopTheScan(t *testing.T) {
	t.Parallel()
	for _, authed := range []bool{true, false} {
		d, err := loadPluginTypes(t, http.StatusOK, authed)
		if err != nil {
			t.Fatalf("authed %v: %v", authed, err)
		}
		warnings := strings.Join(d.Warnings, "\n")
		for _, typ := range []string{"cta", "broken"} {
			if !strings.Contains(warnings, fmt.Sprintf("The content type %q could not be read and is left out", typ)) {
				t.Errorf("authed %v: nothing said about %s: %s", authed, typ, warnings)
			}
		}
		rep := Scan(d, "rest")
		if rep.CustomTypes["popup"] != 1 || rep.CustomTypes["venue"] != 1 || rep.CustomTypes["project"] != 1 {
			t.Errorf("authed %v: custom types %v", authed, rep.CustomTypes)
		}
		// Without the application password WordPress does not say that a venue has no page.
		if want := map[bool][]string{true: {"popup", "venue"}, false: {"popup"}}[authed]; !slices.Equal(rep.OffTypes, want) {
			t.Errorf("authed %v: left out by default %v, want %v", authed, rep.OffTypes, want)
		}
		AllSelected().Apply(d)
		for _, it := range d.Items {
			if it.Type == "popup" || authed && it.Type == "venue" {
				t.Errorf("authed %v: %s would become a page", authed, it.Type)
			}
		}
	}
}

// Posts and pages are the site: their errors still stop the scan.
func TestUnreadablePostsStillStopTheScan(t *testing.T) {
	t.Parallel()
	if _, err := loadPluginTypes(t, http.StatusNotFound, false); err == nil {
		t.Fatal("a scan without posts passed")
	}
}
