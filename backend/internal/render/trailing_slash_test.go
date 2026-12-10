package render

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// slashHeadView is the head fixture on a slashless path with no editor
// canonical, so the canonical comes from the fallback.
func slashHeadView(t *testing.T, slash bool) *PageView {
	t.Helper()
	v := loadFixtureView(t, "head")
	v.Path = "/fixture"
	v.TrailingSlash = slash
	return v
}

func TestHeadSlash(t *testing.T) {
	got := renderHead(t, buildHeadView(context.Background(), slashHeadView(t, true), nil))
	path := filepath.Join("testdata", "golden", "head-slash.html")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("golden mismatch (run with -update)\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	for _, w := range []string{`rel="canonical" href="https://hatamoto.dev/fixture/"`, `property="og:url" content="https://hatamoto.dev/fixture/"`} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q", w)
		}
	}
}

func TestHeadSlashOffKeepsPath(t *testing.T) {
	off := renderHead(t, buildHeadView(context.Background(), slashHeadView(t, false), nil))
	if !strings.Contains(off, `href="https://hatamoto.dev/fixture"`) || strings.Contains(off, "/fixture/") {
		t.Errorf("flag off changed the canonical:\n%s", off)
	}
	// the same view as the head golden, flag explicitly false
	v := loadFixtureView(t, "head")
	v.TrailingSlash = false
	want, err := os.ReadFile(filepath.Join("testdata", "golden", "head.html"))
	if err != nil {
		t.Fatal(err)
	}
	if got := renderHead(t, buildHeadView(context.Background(), v, nil)); got != string(want) {
		t.Errorf("flag off differs from head.html:\n%s", got)
	}
}

func TestLoopPaginationSlash(t *testing.T) {
	ds := &loopData{n: 4, pages: 3}
	n := loopNode(map[string]any{"schema": "post", "paging": "pages", "limit": float64(4)}, itemKids()...)
	for _, tc := range []struct {
		slash bool
		want  string
	}{{true, `<a href="/fixture/?page=2"`}, {false, `<a href="/fixture?page=2"`}} {
		v := minimalView()
		v.Path, v.TrailingSlash = "/fixture", tc.slash
		if got := renderLoop(t, ds, v, n, false); !strings.Contains(got, tc.want) {
			t.Errorf("slash=%v: missing %q in %s", tc.slash, tc.want, got)
		}
	}
}
