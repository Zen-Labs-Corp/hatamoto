package gallery

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeTarget records every call and answers with predictable ids and URLs.
type fakeTarget struct {
	calls    []string
	site     SeedSite
	homepage *uuid.UUID
	entries  []EntryInput
	ids      map[string]uuid.UUID
	media    map[string][]byte
	menus    map[string][]MenuItemInput
	theme    map[string]map[string]any
}

func newFake() *fakeTarget {
	return &fakeTarget{ids: map[string]uuid.UUID{}, media: map[string][]byte{}, menus: map[string][]MenuItemInput{},
		theme: map[string]map[string]any{}}
}

func (f *fakeTarget) rec(format string, a ...any) {
	f.calls = append(f.calls, fmt.Sprintf(format, a...))
}

func (f *fakeTarget) CreateOwner(_ context.Context, o SeedOwner) (uuid.UUID, error) {
	f.rec("owner %s", o.Email)
	return uuid.MustParse("00000000-0000-0000-0000-0000000000aa"), nil
}

func (f *fakeTarget) SetSite(_ context.Context, s SeedSite, h *uuid.UUID) error {
	f.rec("site")
	f.site, f.homepage = s, h
	return nil
}

func (f *fakeTarget) UploadMedia(_ context.Context, name string, data []byte, _ string) (string, error) {
	f.rec("media %s", name)
	f.media[name] = data
	return "/media/" + name, nil
}

func (f *fakeTarget) CreateTerm(_ context.Context, kind, slug, _ string) (string, error) {
	f.rec("term %s", slug)
	return "/category/" + slug, nil
}

func (f *fakeTarget) CreatePerson(_ context.Context, p SeedPerson) (uuid.UUID, string, error) {
	f.rec("person %s photo=%q", p.Slug, p.Photo)
	id := uuid.New()
	f.ids[p.Slug] = id
	return id, "/author/" + p.Slug, nil
}

func (f *fakeTarget) CreateEntry(_ context.Context, e EntryInput) (uuid.UUID, string, error) {
	f.rec("entry %s %s", e.Schema, e.Name)
	f.entries = append(f.entries, e)
	id := uuid.New()
	f.ids[e.Slug] = id
	slug := e.Slug
	if slug == "" {
		slug = strings.ToLower(strings.ReplaceAll(e.Name, " ", "-"))
	}
	if e.Schema == "post" {
		return id, "/blog/" + slug, nil
	}
	return id, "/" + slug, nil
}

func (f *fakeTarget) ArchivePath(_ context.Context, schema string) (string, error) {
	if schema != "post" {
		return "", errors.New("no archive for " + schema)
	}
	return "/journal", nil
}

func (f *fakeTarget) BindMenu(_ context.Context, loc string, items []MenuItemInput) error {
	f.rec("menu %s", loc)
	f.menus[loc] = items
	return nil
}

func (f *fakeTarget) SaveThemeSettings(_ context.Context, theme string, v map[string]any) error {
	f.rec("theme %s", theme)
	f.theme[theme] = v
	return nil
}

func applyFixture(t *testing.T, mutate func(*Seed)) (*fakeTarget, *Seeded, error) {
	t.Helper()
	s, err := LoadSeed("testdata/seed")
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(s)
	}
	f := newFake()
	now := time.Date(2026, 12, 16, 15, 30, 0, 0, time.UTC)
	got, err := ApplySeed(context.Background(), s, f, now)
	return f, got, err
}

func TestSeederOrderAndHomepage(t *testing.T) {
	f, got, err := applyFixture(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"owner owner@example.test", "media cover.png", "media photo.png", "term notes", "term guides",
		`person sam-writer photo=""`, "entry page Home", "entry page About",
		"entry post First harvest notes", "entry post Second garden guide", "entry post Third winter plan",
		"site", "menu header", "theme fixture-ok",
	}
	if strings.Join(f.calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls =\n%v\nwant\n%v", f.calls, want)
	}
	if f.homepage == nil || *f.homepage != f.ids["home"] {
		t.Errorf("homepage = %v, want id of the home entry %v", f.homepage, f.ids["home"])
	}
	if f.site.Name != "Sample Journal" {
		t.Errorf("site = %+v", f.site)
	}
	if got.Home.URL != "/" || got.Home.Title != "Sample Journal" || got.FirstPage.URL != "/about" ||
		got.FirstPost.URL != "/blog/first-harvest-notes" || got.FirstCategory.URL != "/category/notes" ||
		got.Author.URL != "/author/sam-writer" || got.PostArchive != "/journal" || got.SearchWord != "First" {
		t.Errorf("Seeded = %+v", got)
	}
	if len(got.Warnings) != 2 {
		t.Errorf("warnings = %v, want the skipped schemas and comments keys", got.Warnings)
	}
}

func TestSeederDatesAndRelations(t *testing.T) {
	f, _, err := applyFixture(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	var first EntryInput
	for _, e := range f.entries {
		if e.Name == "First harvest notes" {
			first = e
		}
	}
	if want := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC); !first.PublishedAt.Equal(want) {
		t.Errorf("PublishedAt = %v, want %v", first.PublishedAt, want)
	}
	if len(first.CategorySlugs) != 1 || first.CategorySlugs[0] != "notes" {
		t.Errorf("categories = %v", first.CategorySlugs)
	}
	if first.BylinePerson == nil || *first.BylinePerson != f.ids["sam-writer"] {
		t.Errorf("byline = %v", first.BylinePerson)
	}
	if first.Author == uuid.Nil || first.Attrs["excerpt"] != "What grew first." {
		t.Errorf("author/attrs = %v %v", first.Author, first.Attrs)
	}
}

func TestSeederMediaSubstitutedInAttrsAndSections(t *testing.T) {
	f, _, err := applyFixture(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.media["cover.png"]) == 0 || len(f.media["photo.png"]) == 0 {
		t.Fatal("media not uploaded")
	}
	by := map[string]EntryInput{}
	for _, e := range f.entries {
		by[e.Name] = e
	}
	if got := by["First harvest notes"].Attrs["featured_image"]; got != "/media/cover.png" {
		t.Errorf("featured_image = %v", got)
	}
	if got := by["Second garden guide"].Attrs["content"]; got != `<p><img src="/media/photo.png"></p>` {
		t.Errorf("content = %v", got)
	}
	doc := by["Home"].Attrs["page_doc"].(map[string]any)
	hero := doc["nodes"].([]any)[0].(map[string]any)["c"].([]any)[0].(map[string]any)["p"].(map[string]any)["content"].(map[string]any)
	if hero["image"] != "/media/cover.png" {
		t.Errorf("section image = %v", hero["image"])
	}
}

func TestSeederMenuResolution(t *testing.T) {
	f, _, err := applyFixture(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	items := f.menus["header"]
	if len(items) != 2 || items[0].URL != "/about" || items[1].URL != "/journal" {
		t.Fatalf("menu = %+v", items)
	}
	if len(items[1].Children) != 1 || items[1].Children[0].URL != "https://example.test/" {
		t.Errorf("children = %+v", items[1].Children)
	}
	if f.theme["fixture-ok"]["accent"] != "blue" {
		t.Errorf("theme settings = %v", f.theme)
	}
}

func TestSeederErrorsNameTheEntry(t *testing.T) {
	cases := map[string]struct {
		mutate func(*Seed)
		want   string
	}{
		"byline":   {func(s *Seed) { s.Posts[0].Byline = "nobody" }, `post "First harvest notes": unknown byline "nobody"`},
		"category": {func(s *Seed) { s.Posts[1].CategorySlug = "nope" }, `post "Second garden guide": unknown category_slug "nope"`},
		"menu":     {func(s *Seed) { s.Menus["header"][0].Page = "missing" }, `menu "header" item "About": unknown page "missing"`},
	}
	for name, c := range cases {
		_, _, err := applyFixture(t, c.mutate)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want it to contain %q", name, err, c.want)
		}
	}
}

func TestSeederFutureDaysAgoIsClampedToNow(t *testing.T) {
	zero := 0
	f, _, err := applyFixture(t, func(s *Seed) { s.Posts[0].DaysAgo = &zero })
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range f.entries {
		if e.Name == "First harvest notes" && e.PublishedAt.After(time.Date(2026, 12, 16, 15, 30, 0, 0, time.UTC)) {
			t.Errorf("PublishedAt %v is after now", e.PublishedAt)
		}
	}
}
