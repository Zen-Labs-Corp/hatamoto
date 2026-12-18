package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Polylang (the free plugin) lists its languages over REST but sends no
// language with an item and ignores ?lang=, so every language came back
// untagged and a French page was published as an English one. Its address
// carries the language (/fr/...), and the import now reads it from there.
func TestRESTPolylangFreeLanguageFromAddress(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		switch route {
		case "/", "":
			fmt.Fprintf(w, `{"name":"Multi","url":%q,"namespaces":["wp/v2","pll/v1"]}`, srv.URL)
		case "/pll/v1/languages":
			fmt.Fprint(w, `[{"slug":"en","is_default":true},{"slug":"fr","is_default":false}]`)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","name":"Posts","rest_base":"posts"}}`)
		case "/wp/v2/posts": // the same answer whatever ?lang= says, and no lang field
			fmt.Fprintf(w, `[{"id":1,"slug":"replace-a-chain","status":"publish","link":"%[1]s/replace-a-chain/","title":{"rendered":"Chains"},"content":{"rendered":"<p>x</p>"}},`+
				`{"id":2,"slug":"changer-la-chaine","status":"publish","link":"%[1]s/fr/kette-wechseln/","title":{"rendered":"Chaine"},"content":{"rendered":"<p>x</p>"}},`+
				`{"id":3,"slug":"accueil","status":"publish","link":"%[1]s/fr/","title":{"rendered":"Accueil"},"content":{"rendered":"<p>x</p>"}},`+
				`{"id":4,"slug":"balade","status":"publish","link":"%[1]s/?p=4&lang=fr","title":{"rendered":"Balade"},"content":{"rendered":"<p>x</p>"}},`+
				`{"id":5,"slug":"design","status":"publish","link":"%[1]s/design/","title":{"rendered":"Design"},"content":{"rendered":"<p>x</p>"}}]`, srv.URL)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := langsByID(d)
	want := map[string]string{"1": "", "2": "fr", "3": "fr", "4": "fr", "5": ""}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("item %s: language %q, want %q (all: %v)", id, got[id], w, got)
		}
	}
	if w := strings.Join(Scan(d, "test").Warnings, "\n"); strings.Contains(w, "no item language was found") {
		t.Errorf("scan still says no language was found: %q", w)
	}
}
