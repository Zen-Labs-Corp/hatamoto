package gallery

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// SeedTarget is what the seeder writes through. ServiceTarget implements it over the real
// services; tests use an in-memory fake. Every method acts on a throwaway site.
type SeedTarget interface {
	// CreateOwner creates the first user, with the owner's author profile when the seed has one.
	CreateOwner(ctx context.Context, o SeedOwner) (userID uuid.UUID, err error)
	// SetSite stores the site identity, points the homepage at homepage when it is set, and
	// completes setup.
	SetSite(ctx context.Context, s SeedSite, homepage *uuid.UUID) error
	// UploadMedia stores one library file and returns its public URL.
	UploadMedia(ctx context.Context, name string, data []byte, mime string) (url string, err error)
	// CreateTerm creates a category and returns its archive URL.
	CreateTerm(ctx context.Context, kind, slug, name string) (url string, err error)
	// CreatePerson creates an author profile and returns its id and public URL.
	CreatePerson(ctx context.Context, p SeedPerson) (id uuid.UUID, url string, err error)
	// CreateEntry creates a published entry and returns its id and public URL.
	CreateEntry(ctx context.Context, e EntryInput) (id uuid.UUID, url string, err error)
	// ArchivePath returns the archive path of a content type.
	ArchivePath(ctx context.Context, schema string) (string, error)
	// BindMenu replaces the menu at a location with items.
	BindMenu(ctx context.Context, location string, items []MenuItemInput) error
	// SaveThemeSettings stores settings for theme; a target that serves another theme ignores it.
	SaveThemeSettings(ctx context.Context, theme string, values map[string]any) error
}

// EntryInput is a page or post to create, already resolved: media URLs substituted, category
// and byline slugs checked.
type EntryInput struct {
	Schema        string
	Name          string
	Slug          string
	Attrs         map[string]any
	Author        uuid.UUID
	PublishedAt   time.Time // zero keeps the creation time
	CategorySlugs []string
	BylinePerson  *uuid.UUID
}

// MenuItemInput is one resolved menu item: a label and a URL, with optional children.
type MenuItemInput struct {
	Label    string
	URL      string
	Children []MenuItemInput
}

// EntryRef is a seeded public page: where it lives and a title its HTML must contain.
type EntryRef struct {
	URL   string
	Title string
}

// Seeded describes what ApplySeed created; the coverage probes read it.
type Seeded struct {
	SiteName      string
	Home          EntryRef
	FirstPost     EntryRef
	FirstPage     EntryRef
	FirstCategory EntryRef
	Author        EntryRef
	PostArchive   string
	SearchWord    string
	Warnings      []string
}

// ApplySeed writes s through t in a fixed order (owner, media, categories, people, pages,
// posts, site, menus, theme settings) so the result is deterministic. now fixes the publish
// dates: an entry with days_ago N is dated 09:00 UTC on the day N days before now.
func ApplySeed(ctx context.Context, s *Seed, t SeedTarget, now time.Time) (*Seeded, error) {
	now = now.UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, time.UTC)
	out := &Seeded{SiteName: s.Site.Name}
	for _, k := range s.Skipped {
		out.Warnings = append(out.Warnings, fmt.Sprintf("seed key %q is not applied", k))
	}

	owner, err := t.CreateOwner(ctx, s.Owner)
	if err != nil {
		return nil, fmt.Errorf("seed owner: %w", err)
	}

	urls := map[string]string{}
	for _, m := range s.Media {
		data, mime, err := s.MediaBytes(m)
		if err != nil {
			return nil, fmt.Errorf("seed media: %w", err)
		}
		u, err := t.UploadMedia(ctx, m.Name, data, mime)
		if err != nil {
			return nil, fmt.Errorf("seed media %q: %w", m.Name, err)
		}
		urls[m.Name] = u
	}
	sub := func(v string) string { return Substitute(v, urls).(string) }

	terms := map[string]bool{}
	for _, c := range s.Categories {
		u, err := t.CreateTerm(ctx, "category", c.Slug, c.Name)
		if err != nil {
			return nil, fmt.Errorf("seed category %q: %w", c.Slug, err)
		}
		terms[c.Slug] = true
		if out.FirstCategory.URL == "" {
			out.FirstCategory = EntryRef{URL: u, Title: c.Name}
		}
	}

	people := map[string]uuid.UUID{}
	for _, p := range s.People {
		p.Photo = sub(p.Photo)
		id, u, err := t.CreatePerson(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("seed person %q: %w", p.Name, err)
		}
		people[p.Slug] = id
		if out.Author.URL == "" {
			out.Author = EntryRef{URL: u, Title: p.Name}
		}
	}

	create := func(schema string, e SeedEntry) (uuid.UUID, EntryRef, error) {
		in, err := entryInput(schema, e, owner, urls, terms, people, day, now)
		if err != nil {
			return uuid.Nil, EntryRef{}, err
		}
		id, u, err := t.CreateEntry(ctx, in)
		if err != nil {
			return uuid.Nil, EntryRef{}, fmt.Errorf("seed %s %q: %w", schema, e.Name, err)
		}
		return id, EntryRef{URL: u, Title: e.Name}, nil
	}

	pageURLs := map[string]string{}
	var homepage *uuid.UUID
	for _, e := range s.Pages {
		if e.Home && e.Slug == "" {
			e.Slug = "home"
		}
		id, ref, err := create("page", e)
		if err != nil {
			return nil, err
		}
		pageURLs[e.Slug] = ref.URL
		if e.Home {
			homepage = &id
			out.Home = EntryRef{URL: "/", Title: s.Site.Name}
		} else if out.FirstPage.URL == "" {
			out.FirstPage = ref
		}
	}
	for _, e := range s.Posts {
		_, ref, err := create("post", e)
		if err != nil {
			return nil, err
		}
		pageURLs[e.Slug] = ref.URL
		if out.FirstPost.URL == "" {
			out.FirstPost = ref
		}
	}
	out.SearchWord = searchWord(out.FirstPost.Title)

	if err := t.SetSite(ctx, s.Site, homepage); err != nil {
		return nil, fmt.Errorf("seed site: %w", err)
	}

	if out.PostArchive, err = t.ArchivePath(ctx, "post"); err != nil {
		return nil, fmt.Errorf("seed archive path: %w", err)
	}
	for _, loc := range slices.Sorted(maps.Keys(s.Menus)) {
		items, err := resolveMenu(ctx, t, loc, s.Menus[loc], pageURLs)
		if err != nil {
			return nil, err
		}
		if err := t.BindMenu(ctx, loc, items); err != nil {
			return nil, fmt.Errorf("seed menu %q: %w", loc, err)
		}
	}

	for _, theme := range slices.Sorted(maps.Keys(s.ThemeSettings)) {
		values, ok := Substitute(s.ThemeSettings[theme], urls).(map[string]any)
		if !ok {
			return nil, fmt.Errorf("seed theme_settings %q: want an object", theme)
		}
		if err := t.SaveThemeSettings(ctx, theme, values); err != nil {
			return nil, fmt.Errorf("seed theme settings %q: %w", theme, err)
		}
	}
	return out, nil
}

// entryInput resolves one seed entry: attributes, media URLs, dates and slug references.
func entryInput(schema string, e SeedEntry, author uuid.UUID, urls map[string]string,
	terms map[string]bool, people map[string]uuid.UUID, day, now time.Time) (EntryInput, error) {
	attrs := map[string]any{}
	maps.Copy(attrs, e.Attributes)
	if len(e.Sections) > 0 {
		attrs["page_doc"] = PageDoc(e.Sections)
	}
	for k, v := range map[string]string{
		"content": e.Content, "excerpt": e.Excerpt, "description": e.Description,
		"featured_image": e.FeaturedImage, "category": e.Category,
	} {
		if v != "" {
			attrs[k] = v
		}
	}
	in := EntryInput{
		Schema: schema, Name: e.Name, Slug: e.Slug, Author: author,
		Attrs: Substitute(attrs, urls).(map[string]any),
	}
	if e.DaysAgo != nil {
		// A date later than now would leave the entry scheduled, not published.
		in.PublishedAt = day.AddDate(0, 0, -*e.DaysAgo)
		if in.PublishedAt.After(now) {
			in.PublishedAt = now
		}
	}
	if e.CategorySlug != "" {
		if !terms[e.CategorySlug] {
			return EntryInput{}, fmt.Errorf("seed %s %q: unknown category_slug %q", schema, e.Name, e.CategorySlug)
		}
		in.CategorySlugs = []string{e.CategorySlug}
	}
	if e.Byline != "" {
		id, ok := people[e.Byline]
		if !ok {
			return EntryInput{}, fmt.Errorf("seed %s %q: unknown byline %q", schema, e.Name, e.Byline)
		}
		in.BylinePerson = &id
	}
	return in, nil
}

func resolveMenu(ctx context.Context, t SeedTarget, loc string, items []SeedMenuItem, pageURLs map[string]string) ([]MenuItemInput, error) {
	out := make([]MenuItemInput, 0, len(items))
	for _, it := range items {
		m := MenuItemInput{Label: it.Label}
		switch {
		case it.Page != "":
			u, ok := pageURLs[it.Page]
			if !ok {
				return nil, fmt.Errorf("seed menu %q item %q: unknown page %q", loc, it.Label, it.Page)
			}
			m.URL = u
		case it.Archive != "":
			u, err := t.ArchivePath(ctx, it.Archive)
			if err != nil {
				return nil, fmt.Errorf("seed menu %q item %q: %w", loc, it.Label, err)
			}
			m.URL = u
		default:
			m.URL = it.URL
		}
		kids, err := resolveMenu(ctx, t, loc, it.Children, pageURLs)
		if err != nil {
			return nil, err
		}
		m.Children = kids
		out = append(out, m)
	}
	return out, nil
}

// searchWord returns the first word of title with at least four letters, which a search
// probe can look for.
func searchWord(title string) string {
	for _, w := range strings.FieldsFunc(title, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) >= 4 {
			return w
		}
	}
	return ""
}
