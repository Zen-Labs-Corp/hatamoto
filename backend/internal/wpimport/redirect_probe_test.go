package wpimport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

type probeRule struct {
	source, target string
	code           int
}

// probeRunner is a Runner for srv with /services and /team imported; written
// collects the rules the probe asks to write.
func probeRunner(srv *httptest.Server, links ...string) (*Runner, *[]probeRule) {
	u, _ := url.Parse(srv.URL)
	mk := func(path string) *entInfo {
		return &entInfo{ent: &entity.Entity{ID: uuid.New(), Locale: ""}, newPath: path}
	}
	var mu sync.Mutex
	written := &[]probeRule{}
	r := &Runner{
		opts:     Options{AllowPrivate: true, Progress: func(string, string) {}},
		dump:     &Dump{},
		res:      &Result{},
		hosts:    map[string]bool{u.Hostname(): true},
		oldPaths: map[string]*entInfo{"/services": mk("/our-services"), "/team": mk("/people")},
		writeRule: func(_ context.Context, rule RedirectRule, source, target string) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			*written = append(*written, probeRule{source, target, rule.Code})
			return outcomeAdded, nil
		},
	}
	r.dump.Site.URL = srv.URL
	r.noteUnresolved(links)
	return r, written
}

func TestProbeClassifiesAnswers(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/a":
			http.Redirect(w, q, "/services", http.StatusMovedPermanently)
		case "/b":
			http.Redirect(w, q, "/team", http.StatusPermanentRedirect)
		case "/c":
			http.NotFound(w, q)
		case "/d":
			select {
			case <-done:
			case <-q.Context().Done():
			}
		}
	}))
	defer srv.Close()
	defer close(done)
	r, written := probeRunner(srv, "/a", "/b", "/c", "/d")
	r.probe = probeLimits{PerRequest: 200 * time.Millisecond}
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	pr := r.res.RedirectRules.Probe
	if pr == nil || pr.Added != 2 || pr.NotFound != 1 || pr.Unreachable != 1 || pr.Checked != 4 {
		t.Fatalf("probe = %+v", pr)
	}
	if len(*written) != 2 || r.res.RedirectRules.ByOrigin[OriginOldSite] != 2 {
		t.Errorf("written = %v", *written)
	}
	for _, w := range *written {
		if (w.source == "/a" && (w.target != "/our-services" || w.code != 301)) || (w.source == "/b" && (w.target != "/people" || w.code != 308)) {
			t.Errorf("rule %+v", w)
		}
	}
}

func TestProbeRetriesGetWhenHeadNotAllowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		http.Redirect(w, q, "/services", http.StatusMovedPermanently)
	}))
	defer srv.Close()
	r, written := probeRunner(srv, "/a")
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 1 || r.res.RedirectRules.Probe.Added != 1 {
		t.Fatalf("written = %v, probe = %+v", *written, r.res.RedirectRules.Probe)
	}
}

func TestProbeOffSwitchSendsNothing(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { n.Add(1) }))
	defer srv.Close()
	r, _ := probeRunner(srv, "/a")
	r.opts.NoProbeRedirects = true
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 0 || r.res.RedirectRules != nil {
		t.Errorf("requests = %d, rules = %+v", n.Load(), r.res.RedirectRules)
	}
}

func TestProbeLimitsMaxAndWorkers(t *testing.T) {
	var total, inflight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		total.Add(1)
		n := inflight.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(30 * time.Millisecond)
		inflight.Add(-1)
		http.NotFound(w, q)
	}))
	defer srv.Close()
	r, _ := probeRunner(srv, "/1", "/2", "/3", "/4", "/5")
	r.probe = probeLimits{Max: 2}
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if total.Load() != 2 {
		t.Errorf("Max 2: %d requests", total.Load())
	}
	total.Store(0)
	peak.Store(0)
	paths := make([]string, 20)
	for i := range paths {
		paths[i] = "/w" + string(rune('a'+i))
	}
	r, _ = probeRunner(srv, paths...)
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if total.Load() != 20 || peak.Load() > 4 || peak.Load() < 2 {
		t.Errorf("requests %d, peak in flight %d (want <= 4)", total.Load(), peak.Load())
	}
}

func TestProbeTotalDeadlineLeavesRestNotChecked(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		select {
		case <-done:
		case <-q.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(done)
	r, _ := probeRunner(srv, "/1", "/2", "/3", "/4", "/5", "/6")
	r.probe = probeLimits{Total: 300 * time.Millisecond, PerRequest: 5 * time.Second}
	start := time.Now()
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	if pr := r.res.RedirectRules.Probe; pr.NotChecked != 6 || pr.Checked != 0 {
		t.Errorf("probe = %+v", pr)
	}
}

func TestProbeExternalLocationIsNotImported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/a":
			http.Redirect(w, q, "https://elsewhere.example.test/services", http.StatusMovedPermanently)
		case "/b":
			http.Redirect(w, q, "/services", http.StatusFound)
		default:
			http.Redirect(w, q, "/unknown", http.StatusMovedPermanently)
		}
	}))
	defer srv.Close()
	r, written := probeRunner(srv, "/a", "/b", "/c")
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pr := r.res.RedirectRules.Probe; len(*written) != 0 || pr.NotImported != 3 || pr.Added != 0 {
		t.Errorf("written %v, probe %+v", *written, pr)
	}
}

func TestProbeRefusesUnsafeMappedTarget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		http.Redirect(w, q, "/services", http.StatusMovedPermanently)
	}))
	defer srv.Close()
	r, written := probeRunner(srv, "/a")
	r.oldPaths["/services"].newPath = "/%2Fevil.example"
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 0 {
		t.Errorf("unsafe target written: %v", *written)
	}
}

func TestProbeAsksForTheLinkAsWritten(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		mu.Lock()
		asked = append(asked, q.URL.Path)
		mu.Unlock()
		http.NotFound(w, q)
	}))
	defer srv.Close()
	r, _ := probeRunner(srv, "/old-services/", "/old-services")
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != "/old-services/" {
		t.Errorf("asked %v, want one request for /old-services/", asked)
	}
}

// With the trailing slash on, a probed redirect points at the page's public
// address.
func TestProbeTargetUsesTheTrailingSlash(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		http.Redirect(w, q, "/services", http.StatusMovedPermanently)
	}))
	defer srv.Close()
	r, written := probeRunner(srv, "/a")
	r.slash = true
	if err := r.probeRedirects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(*written) != 1 || (*written)[0].target != "/our-services/" {
		t.Errorf("written = %v", *written)
	}
}
