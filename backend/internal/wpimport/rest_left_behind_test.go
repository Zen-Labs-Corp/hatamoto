package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// leftWP is a WordPress with comments and Advanced Custom Fields. acfInREST
// shows the field group in the REST API; otherwise only the plugin list tells.
func leftWP(t *testing.T, acfInREST bool) *httptest.Server {
	return leftWPComments(t, acfInREST, 8)
}

// leftWPComments is leftWP with n published comments.
func leftWPComments(t *testing.T, acfInREST bool, comments int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := r.URL.Query().Get("rest_route")
		if route == "" {
			route = strings.TrimPrefix(r.URL.Path, "/wp-json")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "1")
		switch route {
		case "/", "":
			fmt.Fprint(w, `{"name":"Left","url":"http://x","namespaces":["wp/v2"],"authentication":{"application-passwords":{}}}`)
		case "/wp/v2/users/me":
			fmt.Fprint(w, `{"id":1}`)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","name":"Posts","rest_base":"posts"}}`)
		case "/wp/v2/posts":
			acf := `[]`
			if acfInREST {
				acf = `{"subtitle":"A five minute check","reading_minutes":4}`
			}
			fmt.Fprintf(w, `[{"id":1,"slug":"a","status":"publish","link":"http://x/a/","title":{"rendered":"A"},"content":{"rendered":"<p>x</p>"},"acf":%s},`+
				`{"id":2,"slug":"b","status":"publish","link":"http://x/b/","title":{"rendered":"B"},"content":{"rendered":"<p>x</p>"},"acf":[]}]`, acf)
		case "/wp/v2/comments":
			w.Header().Set("X-WP-Total", fmt.Sprint(comments))
			fmt.Fprint(w, `[{"id":3}]`)
		case "/wp/v2/plugins":
			fmt.Fprint(w, `[{"plugin":"advanced-custom-fields/acf","status":"active"},{"plugin":"akismet/akismet","status":"inactive"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func leftWarnings(t *testing.T, srv *httptest.Server, user, pass string) string {
	t.Helper()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, User: user, AppPassword: pass, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := src.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(Scan(d, "test").Warnings, "\n")
}

// An import from the site's address brings no comments and no ACF values (an
// export file brings both), and neither the scan nor the report said so: a site
// with 8 comments and custom fields scanned as "100% import without changes".
func TestRESTScanSaysCommentsAndACFStayBehind(t *testing.T) {
	w := leftWarnings(t, leftWP(t, true), "", "")
	for _, want := range []string{"8 published comments are not read", "Advanced Custom Fields: 1 item has custom field values", "export file"} {
		if !strings.Contains(w, want) {
			t.Errorf("warnings %q lack %q", w, want)
		}
	}
	// A field group not shown in the REST API: the plugin list tells.
	w = leftWarnings(t, leftWP(t, false), "owner", "abcd efgh")
	if !strings.Contains(w, "Advanced Custom Fields is active") {
		t.Errorf("warnings %q lack the ACF plugin line", w)
	}
}

// One comment is "1 published comment is", not "1 published comments are".
func TestRESTScanOneCommentWording(t *testing.T) {
	w := leftWarnings(t, leftWPComments(t, false, 1), "", "")
	if !strings.Contains(w, "1 published comment is not read over the site's address: to keep it, import an export file") {
		t.Errorf("warnings %q", w)
	}
}
