package staticexport

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

// gatedSource answers 403 for the paths in gated, with the marker header when
// marked is set.
type gatedSource struct {
	*fakeSource
	gated  map[string]bool
	marked bool
}

func (g *gatedSource) Fetch(ctx context.Context, p string, w io.Writer) (Response, error) {
	if !g.gated[p] {
		return g.fakeSource.Fetch(ctx, p, w)
	}
	h := http.Header{"Content-Type": {"text/html; charset=utf-8"}}
	if g.marked {
		h.Set(GatedHeader, "media")
	}
	io.WriteString(w, "no access")
	return Response{Status: http.StatusForbidden, Header: h}, nil
}

func TestBuild_GatedMediaIsSkipped(t *testing.T) {
	f := newFake("/admin", "/")
	f.html("/", `<img src="/media/g.png">`)
	g := &gatedSource{fakeSource: f, gated: map[string]bool{"/media/g.png": true}, marked: true}
	dir := t.TempDir()
	m, rep, err := Build(context.Background(), g, f.site, dir, BuildOptions{})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if rep.Skipped != 1 {
		t.Errorf("skipped = %d, want 1", rep.Skipped)
	}
	if _, ok := m.Files["/media/g.png"]; ok {
		t.Errorf("gated file is in the manifest: %v", keys(m))
	}
	found := false
	for _, w := range rep.Warnings {
		found = found || strings.Contains(w, "gated media")
	}
	if !found {
		t.Errorf("no gated media warning: %v", rep.Warnings)
	}
}

func TestBuild_ForbiddenWithoutMarkerStillFails(t *testing.T) {
	f := newFake("/admin", "/")
	f.html("/", `<img src="/media/g.png">`)
	g := &gatedSource{fakeSource: f, gated: map[string]bool{"/media/g.png": true}}
	_, _, err := Build(context.Background(), g, f.site, t.TempDir(), BuildOptions{})
	if err == nil || !strings.Contains(err.Error(), "render 403") {
		t.Fatalf("err = %v", err)
	}
}
