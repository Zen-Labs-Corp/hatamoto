package gallery

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/staticexport"
)

// fakeSource serves canned pages; it is shared by the coverage and build tests.
type fakeSource struct {
	site  staticexport.Site
	seeds []string
	mu    sync.Mutex
	pages map[string]fakePage
}

type fakePage struct {
	status int
	ct     string
	body   string
}

func newFakeSource() *fakeSource {
	base, _ := url.Parse("https://demo.example.test")
	return &fakeSource{
		site:  staticexport.Site{Base: base, AdminPrefix: "/admin"},
		pages: map[string]fakePage{},
	}
}

func (f *fakeSource) html(p, body string) {
	f.pages[p] = fakePage{200, "text/html; charset=utf-8", body}
}

func (f *fakeSource) put(p, ct, body string) { f.pages[p] = fakePage{200, ct, body} }

func (f *fakeSource) Site(context.Context) (staticexport.Site, error) { return f.site, nil }

func (f *fakeSource) Seeds(context.Context) ([]string, error) { return f.seeds, nil }

func (f *fakeSource) Redirects(context.Context) ([]*redirect.Redirect, error) { return nil, nil }

func (f *fakeSource) Fetch(_ context.Context, p string, w io.Writer) (staticexport.Response, error) {
	f.mu.Lock()
	pg, ok := f.pages[p]
	f.mu.Unlock()
	if !ok {
		pg = fakePage{404, "text/html; charset=utf-8", "<p>not found</p>"}
	}
	h := http.Header{"Content-Type": {pg.ct}}
	if _, err := w.Write([]byte(pg.body)); err != nil {
		return staticexport.Response{}, err
	}
	return staticexport.Response{Status: pg.status, Header: h}, nil
}

func limitFixture() *fakeSource {
	f := newFakeSource()
	f.html("/a", strings.Repeat("a", 100))
	f.html("/b", strings.Repeat("b", 100))
	return f
}

func TestLimit_UnderLimitPasses(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	l := Limit(limitFixture(), Limits{MaxFiles: 2, MaxBytes: 1000}, cancel)
	for _, p := range []string{"/a", "/b"} {
		if _, err := l.Fetch(ctx, p, &strings.Builder{}); err != nil {
			t.Fatalf("Fetch(%s): %v", p, err)
		}
	}
	if files, bytes := l.Counts(); files != 2 || bytes != 200 {
		t.Errorf("Counts = %d, %d; want 2, 200", files, bytes)
	}
	if ctx.Err() != nil {
		t.Errorf("context cancelled without a breach: %v", context.Cause(ctx))
	}
}

func TestLimit_FilesBreach(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	l := Limit(limitFixture(), Limits{MaxFiles: 1, MaxBytes: 1000}, cancel)
	if _, err := l.Fetch(ctx, "/a", &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	_, err := l.Fetch(ctx, "/b", &strings.Builder{})
	var le *LimitError
	if !errors.As(err, &le) || le.What != "files" || le.Got != 2 || le.Max != 1 {
		t.Fatalf("err = %v, want files breach 2 > 1", err)
	}
	if !errors.As(context.Cause(ctx), &le) || le.What != "files" {
		t.Errorf("Cause = %v, want *LimitError", context.Cause(ctx))
	}
	if got := err.Error(); got != "limit: files 2 > 1" {
		t.Errorf("Error() = %q", got)
	}
}

func TestLimit_BytesBreachMidBody(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	l := Limit(limitFixture(), Limits{MaxFiles: 10, MaxBytes: 50}, cancel)
	var sink strings.Builder
	_, err := l.Fetch(ctx, "/a", &sink)
	var le *LimitError
	if !errors.As(err, &le) || le.What != "bytes" || le.Max != 50 {
		t.Fatalf("err = %v, want bytes breach", err)
	}
	if sink.Len() != 0 {
		t.Errorf("breaching chunk was written: %d bytes", sink.Len())
	}
	if !errors.As(context.Cause(ctx), &le) {
		t.Errorf("Cause = %v, want *LimitError", context.Cause(ctx))
	}
}
