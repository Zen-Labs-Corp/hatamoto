package wpimport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/safefetch"
)

// A source the address guard refuses says why, and names the command-line
// way for a copy of the site on the owner's own network.
func TestRESTLoadBlockedAddressSaysWhy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"name":"x"}`) }))
	defer srv.Close()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = src.Load(context.Background())
	if !errors.Is(err, safefetch.ErrBlocked) {
		t.Fatalf("err = %v, want a blocked fetch", err)
	}
	msg := err.Error()
	for _, want := range []string{"private or reserved network address", "--allow-private-hosts"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, "is the URL right") {
		t.Errorf("error %q still blames the URL", msg)
	}
}

// authSite is a WordPress index plus /wp/v2/users/me answering status.
func authSite(t *testing.T, offered bool, status int, hits *[]string) *httptest.Server {
	t.Helper()
	auth := `[]`
	if offered {
		auth = `{"application-passwords":{"endpoints":{"authorization":"x"}}}`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits = append(*hits, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/wp-json/", "/wp-json":
			fmt.Fprintf(w, `{"name":"Site","url":"http://x","namespaces":["wp/v2"],"authentication":%s}`, auth)
		case "/wp-json/wp/v2/users/me":
			if status != http.StatusOK {
				w.WriteHeader(status)
				fmt.Fprint(w, `{"code":"rest_not_logged_in","message":"You are not currently logged in.","data":{"status":401}}`)
				return
			}
			fmt.Fprint(w, `{"id":1,"name":"owner"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func authSource(t *testing.T, srv *httptest.Server) *RESTSource {
	t.Helper()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, User: "owner", AppPassword: "abcd efgh", AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// WordPress answers as for a visitor when it does not accept the password. The
// scan stops there with the reason, before any route that needs the password.
func TestRESTLoadRefusedAppPassword(t *testing.T) {
	for _, tc := range []struct {
		name    string
		offered bool
		status  int
		want    []string
		not     string
	}{
		{"not offered", false, http.StatusUnauthorized, []string{"did not accept", "HTTP 401", "does not offer application passwords", "only over HTTPS", "left empty"}, "Authorization header"},
		{"offered", true, http.StatusUnauthorized, []string{"did not accept", "Authorization header", "left empty"}, "does not offer"},
		{"forbidden", true, http.StatusForbidden, []string{"did not accept", "HTTP 403"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits []string
			src := authSource(t, authSite(t, tc.offered, tc.status, &hits))
			_, err := src.Load(context.Background())
			if err == nil {
				t.Fatal("scan went on with a refused password")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
			if tc.not != "" && strings.Contains(err.Error(), tc.not) {
				t.Errorf("error %q mentions %q", err, tc.not)
			}
			if last := hits[len(hits)-1]; last != "/wp-json/wp/v2/users/me" {
				t.Errorf("read %v after the refused password", hits)
			}
		})
	}
}

// An accepted password, or a site without the users route, lets the scan go on.
func TestRESTCheckAuthAcceptsOrIgnores(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusNotFound, http.StatusInternalServerError} {
		var hits []string
		src := authSource(t, authSite(t, true, status, &hits))
		if err := src.checkAuth(context.Background(), true); err != nil {
			t.Errorf("status %d: %v", status, err)
		}
	}
}
