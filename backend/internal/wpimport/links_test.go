package wpimport

import (
	"net/url"
	"slices"
	"testing"

	"github.com/google/uuid"
)

func unresolvedRewriter(entity bool) *Rewriter {
	rw := &Rewriter{
		Hosts: map[string]bool{"old.example.test": true},
		Media: func(*url.URL) (string, bool) { return "/media/a.pdf", true },
		Path: func(p string) (string, bool) {
			if p == "/category/news" {
				return "/topics/news", true
			}
			return "", false
		},
	}
	if entity {
		rw.Entity = func(p string, q url.Values) (EntityRef, bool) {
			if p == "/known/" {
				return EntityRef{ID: uuid.New(), Path: "/new-known"}, true
			}
			return EntityRef{}, false
		}
	}
	return rw
}

func TestRewriterRecordsUnresolvedLinks(t *testing.T) {
	body := `<a href="/old-services/">a</a><a href="https://old.example.test/old-services/#x">b</a>` +
		`<a href="/missing?x=1">q</a><a href="/">home</a><a href="/wp-admin/x">adm</a>` +
		`<a href="https://other.example.test/zzz">ext</a><a href="mailto:a@b.c">m</a>` +
		`<a href="/wp-content/uploads/a.pdf">pdf</a><a href="/known/">k</a><a href="/category/news">t</a>`
	out, st := unresolvedRewriter(true).Rewrite(body)
	if want := []string{"/old-services/", "/old-services/"}; !slices.Equal(st.UnresolvedLinks, want) {
		t.Errorf("UnresolvedLinks = %v, want %v", st.UnresolvedLinks, want)
	}
	_, first := unresolvedRewriter(false).Rewrite(body)
	if len(first.UnresolvedLinks) != 0 {
		t.Errorf("first pass recorded %v", first.UnresolvedLinks)
	}
	if out == "" || st.LinksRewritten == 0 {
		t.Errorf("rewrite output changed: %q, %d", out, st.LinksRewritten)
	}
}

func TestRunnerNoteUnresolvedDedupesAndCaps(t *testing.T) {
	r := &Runner{}
	r.noteUnresolved([]string{"/a/", "/a", "/b"})
	if want := []string{"/a", "/b"}; !slices.Equal(r.unresolvedOrder, want) {
		t.Errorf("order = %v, want %v", r.unresolvedOrder, want)
	}
	for i := range maxProbeURLs + 10 {
		r.noteUnresolved([]string{"/p" + string(rune('a'+i%26)) + url.PathEscape(string(rune('0'+i%10))) + "/" + uuid.NewString()})
	}
	if len(r.unresolvedOrder) != maxProbeURLs {
		t.Errorf("len = %d, want %d", len(r.unresolvedOrder), maxProbeURLs)
	}
}
