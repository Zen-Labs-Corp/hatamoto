package wpimport

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/safefetch"
)

// The old site went away during an import: every file failed with a line such
// as "dial tcp: lookup old.test: no such host", under a green "Completed".
func TestMediaErrorSaysTheOldSiteDidNotAnswer(t *testing.T) {
	t.Parallel()
	gone := httptest.NewServer(http.NotFoundHandler())
	goneURL := gone.URL
	gone.Close()
	answers := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down.jpg" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/slow.jpg" {
			<-r.Context().Done()
			return
		}
		http.NotFound(w, r)
	}))
	defer answers.Close()
	noHost := func(context.Context, string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: "no such host", Name: "old.test", IsNotFound: true}
	}
	for name, c := range map[string]struct {
		url    string
		lookup safefetch.Lookup
		want   string // "" when the site did answer
	}{
		"server gone":    {goneURL + "/a.jpg", nil, "did not take the connection"},
		"name gone":      {"http://old.test/a.jpg", noHost, "old.test did not answer: its address was not found"},
		"site down":      {answers.URL + "/down.jpg", nil, "not available (HTTP 503)"},
		"too slow":       {answers.URL + "/slow.jpg", nil, "it took too long"},
		"file not there": {answers.URL + "/a.jpg", nil, ""},
	} {
		cl, err := NewClient(ClientOptions{URL: answers.URL, AllowPrivate: true, RatePerSec: 1000, MaxRetries: 1, Sleep: noSleep, Lookup: c.lookup, Timeout: 300 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, err = cl.Download(context.Background(), c.url, t.TempDir(), 1<<20)
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		e := mediaError("1", c.url, err)
		if e.Unreachable != (c.want != "") || !strings.Contains(e.Err, c.want) || strings.Contains(e.Err, "dial tcp") {
			t.Errorf("%s: %+v (from %v)", name, e, err)
		}
	}
}

func TestRetryClearsUnreachable(t *testing.T) {
	t.Parallel()
	prev := &Result{MediaFailed: 2, Errors: []ItemError{{Kind: "media", ID: "1", Unreachable: true}, {Kind: "media", ID: "2", Title: "http://x/a.jpg", Unreachable: true}}}
	if prev.Unreachable() != 2 || (*Result)(nil).Unreachable() != 0 {
		t.Fatalf("unreachable = %d", prev.Unreachable())
	}
	res := applyRetry(prev, []retryOutcome{{idx: 0, library: true, tried: true}, {idx: 1, library: true, tried: true, err: &HTTPError{Status: 404, URL: "http://x/a.jpg"}}})
	if res.Unreachable() != 0 || len(res.Errors) != 1 {
		t.Errorf("after the retry: %+v", res.Errors)
	}
}
