package staticexport

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
)

// markedSource answers the render.page marker header for the listed paths.
type markedSource struct {
	*fakeSource
	marked map[string]bool
}

func (m markedSource) Fetch(ctx context.Context, p string, w io.Writer) (Response, error) {
	resp, err := m.fakeSource.Fetch(ctx, p, w)
	if err == nil && m.marked[p] {
		resp.Header.Set(RenderPageHeader, "1")
	}
	return resp, err
}

func buildMarked(t *testing.T, f *fakeSource, marked ...string) (Manifest, Report) {
	t.Helper()
	ms := markedSource{f, map[string]bool{}}
	for _, p := range marked {
		ms.marked[p] = true
	}
	m, r, err := Build(context.Background(), ms, f.site, t.TempDir(), BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return m, r
}

func renderPageWarnings(r Report) (page, more int) {
	for _, w := range r.Warnings {
		switch {
		case strings.Contains(w, "needs a plugin's render.page"):
			page++
		case strings.Contains(w, "need render.page"):
			more++
		}
	}
	return
}

func TestBuild_RenderPageWarned(t *testing.T) {
	f := newFake("/k3x9-admin", "/")
	f.html("/", `<a href="/about">a</a>`)
	f.html("/about", "<p>about</p>")
	m, r := buildMarked(t, f, "/about")
	mustHave(t, m, "about/index.html")
	if page, _ := renderPageWarnings(r); page != 1 {
		t.Fatalf("warnings = %v, want one render.page warning", r.Warnings)
	}
}

func TestBuild_RenderPageWarningsCapped(t *testing.T) {
	f := newFake("/k3x9-admin", "/")
	var marked []string
	var links strings.Builder
	for i := 0; i < 25; i++ {
		p := fmt.Sprintf("/p%d", i)
		marked = append(marked, p)
		f.html(p, "<p>x</p>")
		fmt.Fprintf(&links, `<a href="%s">x</a>`, p)
	}
	f.html("/", links.String())
	_, r := buildMarked(t, f, marked...)
	page, more := renderPageWarnings(r)
	if page != 20 || more != 1 {
		t.Fatalf("page warnings = %d, summary lines = %d, want 20 and 1: %v", page, more, r.Warnings)
	}
	found := false
	for _, w := range r.Warnings {
		found = found || strings.Contains(w, "... and 5 more pages")
	}
	if !found {
		t.Fatalf("no 5-more line: %v", r.Warnings)
	}
}

func TestBuild_NoMarkerNoWarning(t *testing.T) {
	f := newFake("/k3x9-admin", "/")
	f.html("/", `<a href="/about">a</a>`)
	f.html("/about", "<p>about</p>")
	_, r := buildMarked(t, f)
	if page, more := renderPageWarnings(r); page+more != 0 {
		t.Fatalf("unexpected warnings: %v", r.Warnings)
	}
}
