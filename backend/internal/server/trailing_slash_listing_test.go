package server

import (
	"context"
	"net/url"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/render"
	"hatamoto.dev/core/internal/taxonomy"
)

func slashLocaleSnapshot(t *testing.T, on bool) (*entity.URLSnapshot, *entity.LocaleSet) {
	t.Helper()
	set := altSet(t, "")
	reg := entity.NewURLRegistry(pageSchemaLister{}, nil)
	reg.SetLocales(func(context.Context) (*entity.LocaleSet, error) { return set, nil })
	reg.SetTrailingSlash(func(context.Context) (bool, error) { return on, nil })
	snap, err := reg.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return snap, set
}

func TestSlashHomeAlternates(t *testing.T) {
	t.Parallel()
	for on, want := range map[bool][3]string{
		true:  {"https://x.io/", "https://x.io/fr/", "https://x.io/nl/"},
		false: {"https://x.io/", "https://x.io/fr", "https://x.io/nl"},
	} {
		snap, set := slashLocaleSnapshot(t, on)
		alts, xdef := homeAlternates(snap, set, "https://x.io", "fr")
		for i, a := range alts {
			if a.Href != want[i] {
				t.Errorf("on=%v alt %s = %q, want %q", on, a.Locale, a.Href, want[i])
			}
		}
		if xdef != "https://x.io/" {
			t.Errorf("on=%v x-default = %q", on, xdef)
		}
	}
}

// The listing builders format at the href boundary with the snapshot: the term
// URL, the pager (so the page-2 canonical and prev/next follow) and a
// query-carrying pager.
func TestSlashListingHrefs(t *testing.T) {
	t.Parallel()
	for on, want := range map[bool]struct{ term, page2, search string }{
		true:  {"/tag/foo/", "/blog/?page=2", "/search/?q=x&page=2"},
		false: {"/tag/foo", "/blog?page=2", "/search?q=x&page=2"},
	} {
		snap, _ := slashLocaleSnapshot(t, on)
		tv := termView(&taxonomy.Term{Kind: "tag", Slug: "foo"}, nil)
		if got := snap.Public(tv.URL); got != want.term {
			t.Errorf("on=%v term = %q, want %q", on, got, want.term)
		}
		pg := render.NewPagination(snap.Public("/blog"), url.Values{}, 2, 10, 30)
		if got := pg.URL(2); got != want.page2 {
			t.Errorf("on=%v page 2 = %q, want %q", on, got, want.page2)
		}
		q := render.NewPagination(snap.Public("/search"), url.Values{"q": {"x"}}, 2, 10, 30)
		if got := q.URL(2); got != want.search {
			t.Errorf("on=%v search page 2 = %q, want %q", on, got, want.search)
		}
	}
}

// A capped archive's group links are formatted through the localize closure.
func TestSlashArchiveViewLinks(t *testing.T) {
	t.Parallel()
	cfg := &entity.SchemaURLConfig{ArchivePath: "/events"}
	cfg.ArchiveGroups = entity.ArchiveGroupsSettings{Attribute: "sort", Divisor: 1000, Path: "v{n}"}
	for on, want := range map[bool][2]string{true: {"/fr/events/", "/fr/events/v1/"}, false: {"/fr/events", "/fr/events/v1"}} {
		snap, _ := slashLocaleSnapshot(t, on)
		v, ok := archiveView(cfg, func(p string) string { return snap.Public(snap.WithLocale("fr", p)) }, nil,
			[]entity.GroupBucket{{N: 1, Count: 2}})
		if !ok || v.Path != want[0] || len(v.Groups) != 1 || v.Groups[0].URL != want[1] {
			t.Errorf("on=%v: %+v", on, v)
		}
	}
}
