package wpimport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A running site keeps its redirects in memory for a minute: right after an
// import from the command line it answers 404 at addresses that forward a
// moment later. The audit must not report those as broken.
func TestAuditAsksARunningSiteAgain(t *testing.T) {
	t.Parallel()

	fresh := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/new", r.URL.Path == "/about":
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/old" && fresh:
			http.Redirect(w, r, "/new", http.StatusMovedPermanently)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	old := []string{"https://old.test/about", "https://old.test/old", "https://old.test/gone"}

	asked := 0
	res := Audit(context.Background(), "https://old.test", old, HTTPProber{Base: srv.URL, Again: func(_ context.Context, failed int) error {
		asked, fresh = failed, true
		return nil
	}})
	if asked != 2 {
		t.Errorf("asked again for %d addresses, want 2", asked)
	}
	if res.Checked != 3 || res.OK != 1 || res.Redirected != 1 || len(res.Failures) != 1 || res.Failures[0].URL != "/gone" {
		t.Errorf("result %+v", res)
	}

	// A stopped wait keeps the first answers.
	fresh = false
	res = Audit(context.Background(), "https://old.test", old, HTTPProber{Base: srv.URL, Again: func(context.Context, int) error { return errors.New("stopped") }})
	if res.Redirected != 0 || len(res.Failures) != 2 {
		t.Errorf("stopped wait: %+v", res)
	}

	// Nothing failed: nothing to wait for.
	Audit(context.Background(), "https://old.test", old[:1], HTTPProber{Base: srv.URL, Again: func(context.Context, int) error {
		t.Error("waited without a failure")
		return nil
	}})
}
