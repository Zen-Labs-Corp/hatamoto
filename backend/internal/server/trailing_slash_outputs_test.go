package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

// slashMultiSnapshot is a two-locale (en, fr) snapshot with the trailing-slash
// setting on or off.
func slashMultiSnapshot(t *testing.T, on bool) *entity.URLSnapshot {
	t.Helper()
	set, err := entity.NewLocaleSet("en", []entity.LocaleEntry{{Tag: "en"}, {Tag: "fr", Segment: "fr"}}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	reg := entity.NewURLRegistry(slashSchemas{
		{Slug: "page", Name: "Page"},
		{Slug: "doc", Name: "Doc", Settings: []byte(`{"url_pattern":"/docs/{slug}","archive_path":"/docs"}`)},
	}, nil)
	reg.SetLocales(func(context.Context) (*entity.LocaleSet, error) { return set, nil })
	reg.SetTrailingSlash(func(context.Context) (bool, error) { return on, nil })
	snap, err := reg.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestSlashSitemapLocsAndAlternates(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{true, false} {
		sl := func(p string) string { // the expected form of a path
			if on {
				return p + "/"
			}
			return p
		}
		g, home := uuid.New(), uuid.New()
		homeEntry := localeEntry("landing", "en", nil)
		homeEntry.ID = home
		in := sitemapInput{
			Snap: slashMultiSnapshot(t, on), BaseURL: "https://x.io", Today: testToday, HomepageID: home,
			Entries: []*entity.SitemapEntry{
				homeEntry, localeEntry("about", "en", &g), localeEntry("a-propos", "fr", &g),
				{ID: uuid.New(), Slug: "intro", SchemaSlug: "doc", Locale: "en", UpdatedAt: "2029-12-01", Priority: 0.5, ChangeFreq: "monthly"},
			},
		}
		plan := planSitemap(in)
		misc, _ := plan.GroupURLs("misc")
		if len(misc) != 2 || misc[0].Loc != "https://x.io/" || misc[1].Loc != "https://x.io"+sl("/about") {
			t.Fatalf("on=%v misc = %+v", on, misc)
		}
		var hl []string
		for _, l := range misc[1].Links {
			hl = append(hl, l.HrefLang+"="+l.Href)
		}
		want := "en=https://x.io" + sl("/about") + " fr=https://x.io" + sl("/fr/a-propos") + " x-default=https://x.io" + sl("/about")
		if strings.Join(hl, " ") != want {
			t.Errorf("on=%v alternates = %v, want %s", on, hl, want)
		}
		docs, _ := plan.GroupURLs("docs")
		if len(docs) != 2 || docs[0].Loc != "https://x.io"+sl("/docs") || docs[1].Loc != "https://x.io"+sl("/docs/intro") {
			t.Errorf("on=%v docs = %+v", on, docs)
		}
	}
}

func TestSlashLLMsItemPaths(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{true, false} {
		snap := slashMultiSnapshot(t, on)
		home := uuid.New()
		in := sitemapInput{Snap: snap, BaseURL: "https://x.io", Today: testToday, HomepageID: home}
		h := localeEntry("landing", "en", nil)
		h.ID = home
		a := localeEntry("about", "en", nil)
		refs := []llmsRef{{entry: h, path: "/"}, {entry: a, path: "/about"}}
		secs := llmsSections(planSitemap(in), in, refs, nil, nil, func(llmsRef) bool { return false }, "", "")
		var got []string
		for _, s := range secs {
			for _, it := range s.Items {
				got = append(got, it.Path)
			}
		}
		want := []string{"/", "/about"}
		if on {
			want[1] = "/about/"
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("on=%v llms paths = %v, want %v", on, got, want)
		}
	}
}

func TestSlashFeedItemLink(t *testing.T) {
	t.Parallel()
	pub := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	post := &entity.Entity{ID: uuid.New(), Name: "a", Slug: "a", Status: entity.StatusPublished, Attributes: []byte(`{"title":"Alpha"}`), PublishedAt: &pub}
	for _, on := range []bool{true, false} {
		snap := slashSnapshot(t, on, map[string]string{"page": "", "post": ""})
		locate := relatedLocator(context.Background(), snap, nil, "post")
		got := feedItems([]*entity.Entity{post}, "https://x.io", locate, nil, nil, nil)
		want := "https://x.io/blog/a"
		if on {
			want += "/"
		}
		if len(got) != 1 || got[0].URL != want {
			t.Fatalf("on=%v item = %+v, want %s", on, got, want)
		}
		// the id is the entity id, never the address
		if got[0].ID != "urn:uuid:"+post.ID.String() {
			t.Errorf("on=%v id = %q", on, got[0].ID)
		}
	}
}

// BuildEntityURLForJSONLD reads the process-wide registry, so this test is
// serial and puts it back.
func TestSlashJSONLDEntityURL(t *testing.T) {
	t.Cleanup(func() { entity.SetURLRegistry(nil) })
	ent := &entity.Entity{Slug: "about", Schema: &entity.EntitySchema{Slug: "page"}}
	for _, on := range []bool{true, false} {
		reg := entity.NewURLRegistry(slashSchemas{{Slug: "page", Name: "Page"}}, nil)
		reg.SetTrailingSlash(func(context.Context) (bool, error) { return on, nil })
		entity.SetURLRegistry(reg)
		want := "https://x.io/about"
		if on {
			want += "/"
		}
		if got := entity.BuildEntityURLForJSONLD(ent, "https://x.io"); got != want {
			t.Errorf("on=%v url = %q, want %q", on, got, want)
		}
	}
}
