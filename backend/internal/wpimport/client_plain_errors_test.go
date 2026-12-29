package wpimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// apache404 is the page Apache answers for a file it does not have.
const apache404 = `<!DOCTYPE HTML PUBLIC "-//IETF//DTD HTML 2.0//EN">
<html><head>
<title>404 Not Found</title>
</head><body>
<h1>Not Found</h1>
<p>The requested URL was not found on this server.</p>
<hr>
<address>Apache/2.4.65 (Debian) Server at old.example.test Port 80</address>
</body></html>`

func plainErrorSite(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/wp-json/wp/v2/users", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"code":"rest_user_cannot_view","message":"Sorry, you are not allowed to list users.","data":{"status":401}}`))
	})
	mux.HandleFunc("/wp-json/wp/v2/pages", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<!DOCTYPE html><html><head><title>Down for maintenance</title></head><body><p>Back soon.</p></body></html>`))
	})
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(apache404))
	})
	mux.HandleFunc("/blocked/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`<html><head><title>Your access to this site has been limited by the site owner</title></head><body><h1>403</h1></body></html>`))
	})
	mux.HandleFunc("/broken/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`<html><body><p>There has been a critical error on this website.</p></body></html>`))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(liveHome)) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// An error answer of the old site reaches the scan and the report as a
// sentence that says what happened, quoting only WordPress's own message or
// the title of an error page. On main the whole answer was appended: the JSON
// of a refused REST request, or the HTML of a web server's error page.
func TestHTTPErrorsReadAsSentences(t *testing.T) {
	srv := plainErrorSite(t)
	c, err := NewClient(ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep, MaxRetries: 0})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var out []any
	_, usersErr := c.JSON(ctx, "/wp/v2/users", nil, &out)
	_, pagesErr := c.JSON(ctx, "/wp/v2/pages", nil, &out)
	_, _, blockedErr := c.Do(ctx, srv.URL+"/blocked/", 1<<20)
	_, _, brokenErr := c.Do(ctx, srv.URL+"/broken/", 1<<20)
	_, _, robotsErr := c.Do(ctx, srv.URL+"/robots.txt", 1<<20)
	for _, tc := range []struct {
		err  error
		want []string
	}{
		{usersErr, []string{"the old site refused to show " + srv.URL + "/wp-json/wp/v2/users (HTTP 401)", `it said "Sorry, you are not allowed to list users."`}},
		{pagesErr, []string{"the old site sent a web page instead of data for /wp/v2/pages"}},
		{blockedErr, []string{"refused to show", "(HTTP 403)", `"Your access to this site has been limited by the site owner"`}},
		{brokenErr, []string{"the old site failed to answer " + srv.URL + "/broken/ (HTTP 500, a server error)"}},
		{robotsErr, []string{"the old site has nothing at " + srv.URL + "/robots.txt (HTTP 404)"}},
	} {
		if tc.err == nil {
			t.Fatalf("no error for %v", tc.want)
		}
		msg := tc.err.Error()
		for _, w := range tc.want {
			if !strings.Contains(msg, w) {
				t.Errorf("error %q lacks %q", msg, w)
			}
		}
		for _, raw := range []string{"<", "{", "rest_user_cannot_view", "Apache/"} {
			if strings.Contains(msg, raw) {
				t.Errorf("error %q still holds the raw answer (%q)", msg, raw)
			}
		}
	}
}

// A site without a robots.txt has none to carry over: the SEO read says
// nothing. On main the warning held the web server's whole 404 page.
func TestSEOLiveMissingRobotsTxtIsQuiet(t *testing.T) {
	srv := plainErrorSite(t)
	c, err := NewClient(ClientOptions{URL: srv.URL, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep, MaxRetries: 0})
	if err != nil {
		t.Fatal(err)
	}
	live := readSEOLive(context.Background(), c, srv.URL+"/", "", "")
	if len(live.Warnings) != 0 {
		t.Errorf("warnings %q", live.Warnings)
	}
	live = readSEOLive(context.Background(), c, srv.URL+"/", srv.URL+"/broken/", "")
	if len(live.Warnings) != 1 || live.Warnings[0] != "SEO live read: the old site failed to answer "+srv.URL+"/broken/ (HTTP 500, a server error)" {
		t.Errorf("warnings %q", live.Warnings)
	}
}
