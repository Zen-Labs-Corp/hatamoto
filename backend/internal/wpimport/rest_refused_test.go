package wpimport

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// refusingWP answers like a WordPress with a security plugin: index is the
// status of the REST index, posts the status of /wp/v2/posts, each with body.
func refusingWP(t *testing.T, index, posts int, body string) *httptest.Server {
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
			if index != http.StatusOK {
				w.WriteHeader(index)
				fmt.Fprint(w, body)
				return
			}
			fmt.Fprint(w, `{"name":"Locked","url":"http://x","namespaces":["wp/v2"],"authentication":{"application-passwords":{}}}`)
		case "/wp/v2/users/me":
			fmt.Fprint(w, `{"id":1}`)
		case "/wp/v2/types":
			fmt.Fprint(w, `{"post":{"slug":"post","name":"Posts","rest_base":"posts"}}`)
		case "/wp/v2/posts":
			if posts != http.StatusOK {
				w.WriteHeader(posts)
				fmt.Fprint(w, body)
				return
			}
			fmt.Fprint(w, `[]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func scanErr(t *testing.T, srv *httptest.Server, user, pass string) string {
	t.Helper()
	src, err := NewRESTSource(RESTOptions{ClientOptions: ClientOptions{URL: srv.URL, User: user, AppPassword: pass, AllowPrivate: true, RatePerSec: 1000, Sleep: noSleep}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = src.Load(context.Background())
	if err == nil {
		t.Fatal("scan succeeded, want an error")
	}
	return err.Error()
}

// A security plugin that lets only signed-in users read the REST API (Disable
// REST API, Solid Security) refused a scan without a password. The owner was
// asked "is the URL right and the REST API enabled?", or shown the raw JSON of
// a failed posts request, though the URL was right and the API on.
func TestScanRefusedWithoutPasswordSaysToSignIn(t *testing.T) {
	dra := `{"code":"rest_cannot_access","message":"DRA: You don't have access to this REST API endpoint.","data":{"status":401}}`
	solid := `{"code":"itsec_rest_api_access_restricted","message":"Access to REST API requests is restricted by Solid Security settings.","data":{"status":401}}`
	for name, srv := range map[string]*httptest.Server{
		"index refused": refusingWP(t, http.StatusUnauthorized, http.StatusOK, dra),
		"posts refused": refusingWP(t, http.StatusOK, http.StatusUnauthorized, solid),
	} {
		msg := scanErr(t, srv, "", "")
		for _, want := range []string{"refused", "application password", "export file", "WordPress said:"} {
			if !strings.Contains(msg, want) {
				t.Errorf("%s: %q lacks %q", name, msg, want)
			}
		}
		if strings.Contains(msg, "is the URL right") || strings.Contains(msg, `{"code"`) {
			t.Errorf("%s: %q points at the URL or shows raw JSON", name, msg)
		}
	}
}

// All-In-One Security's "Disallow unauthorized REST requests" refuses the REST
// API even to a valid application password.
func TestScanRefusedWithPasswordNamesTheSecuritySetting(t *testing.T) {
	aios := `{"code":"wp_die","message":"You are not authorized to perform this action.","data":{"status":403},"additional_errors":[]}`
	msg := scanErr(t, refusingWP(t, http.StatusForbidden, http.StatusOK, aios), "owner", "abcd efgh ijkl mnop")
	for _, want := range []string{"even with your application password", "security plugin", "Switch that setting off", "export file"} {
		if !strings.Contains(msg, want) {
			t.Errorf("%q lacks %q", msg, want)
		}
	}
}

// A wrong password is not a security plugin: the message is left as it was.
func TestScanRefusedWrongPasswordIsNotBlamedOnAPlugin(t *testing.T) {
	wrong := `{"code":"incorrect_password","message":"The provided password is an invalid application password.","data":{"status":401}}`
	msg := scanErr(t, refusingWP(t, http.StatusUnauthorized, http.StatusOK, wrong), "owner", "wrong")
	if strings.Contains(msg, "security plugin") {
		t.Errorf("%q blames a security plugin for a wrong password", msg)
	}
}
