package entity

import (
	"encoding/json/jsontext"
	"errors"
	"maps"
	"testing"

	"github.com/google/uuid"
)

const feedTestPattern = `"url_pattern":"/changelog/{slug}"`

// seedFeedEntry puts an entry of a typed schema at the given slug into the mock.
func seedFeedEntry(t *testing.T, sr *mockSchemaRepository, er *mockEntityRepository, slug string) {
	t.Helper()
	typ := seedSchema(t, sr, func(s *EntitySchema) {
		s.Name, s.Slug = "Entry", "entry"
		s.Settings = jsontext.Value(`{` + feedTestPattern + `}`)
	})
	er.addEntity(&Entity{ID: uuid.New(), SchemaID: typ.ID, Schema: typ, Slug: slug, Name: slug, Status: StatusPublished})
}

func feedInput(settings string) *CreateSchemaInput {
	return &CreateSchemaInput{Name: "Log", Slug: "log", Schema: validSchemaJSON, Settings: jsontext.Value(settings)}
}

func TestCreateSchemaFeedRefusedWhenEntryAtFeedPath(t *testing.T) {
	t.Parallel()
	for _, file := range TypeFeedFiles {
		svc, sr, er := newTestService()
		seedFeedEntry(t, sr, er, file)
		_, err := svc.CreateSchema(t.Context(), feedInput(`{`+feedTestPattern+`,"archive_path":"/changelog","feed":true}`))
		var se *SettingsError
		if !errors.As(err, &se) || se.Field != "feed" {
			t.Errorf("%s: err = %v, want a feed SettingsError", file, err)
			continue
		}
		if want := map[string]string{"path": "/changelog/" + file}; se.Code != SettingsFeedClashEntry || !maps.Equal(se.Args, want) {
			t.Errorf("%s: code %q args %v, want %q %v", file, se.Code, se.Args, SettingsFeedClashEntry, want)
		}
	}
}

func TestCreateSchemaFeedAtRootIsCoded(t *testing.T) {
	t.Parallel()
	svc, _, _ := newTestService()
	_, err := svc.CreateSchema(t.Context(), feedInput(`{`+feedTestPattern+`,"archive_path":"/","feed":true}`))
	var se *SettingsError
	if !errors.As(err, &se) || se.Code != SettingsFeedRoot || se.Args != nil {
		t.Errorf("err = %v, want code %q", err, SettingsFeedRoot)
	}
}

func TestCreateSchemaFeedAllowedWithoutCollision(t *testing.T) {
	t.Parallel()
	svc, sr, er := newTestService()
	seedFeedEntry(t, sr, er, "hello")
	if _, err := svc.CreateSchema(t.Context(), feedInput(`{"url_pattern":"/log/{slug}","archive_path":"/log","feed":true}`)); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateSchemaFeedNotRecheckedWhenUnchanged(t *testing.T) {
	t.Parallel()
	svc, sr, er := newTestService()
	seedFeedEntry(t, sr, er, "feed.xml")
	on := jsontext.Value(`{` + feedTestPattern + `,"archive_path":"/changelog","feed":true}`)
	typ := seedSchema(t, sr, func(s *EntitySchema) {
		s.Name, s.Slug, s.Settings = "Log", "log", on
	})
	name := "Renamed"
	if _, err := svc.UpdateSchema(t.Context(), typ.ID, &UpdateSchemaInput{Name: &name, Settings: &on}); err != nil {
		t.Fatalf("unchanged feed settings were rechecked: %v", err)
	}

	// Turning it on is checked.
	off := jsontext.Value(`{` + feedTestPattern + `,"archive_path":"/changelog"}`)
	other := seedSchema(t, sr, func(s *EntitySchema) {
		s.Name, s.Slug, s.Settings = "Other", "other", off
	})
	_, err := svc.UpdateSchema(t.Context(), other.ID, &UpdateSchemaInput{Settings: &on})
	var se *SettingsError
	if !errors.As(err, &se) || se.Field != "feed" {
		t.Errorf("turning feed on: err = %v, want a feed SettingsError", err)
	}
}

func TestNormalizeSlugCannotProduceFeedFiles(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"feed.xml": "feed-xml", "atom.xml": "atom-xml"} {
		if got := normalizeSlug(in); got != want {
			t.Errorf("normalizeSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTypeFeedPath(t *testing.T) {
	t.Parallel()
	if got := TypeFeedPath("/changelog/", "feed.xml"); got != "/changelog/feed.xml" {
		t.Errorf("TypeFeedPath = %q", got)
	}
}

func TestCreateSchemaFeedRefusedForRootArchive(t *testing.T) {
	t.Parallel()
	for _, archive := range []string{"/", "//"} {
		svc, _, _ := newTestService()
		_, err := svc.CreateSchema(t.Context(), feedInput(`{"url_pattern":"/{slug}","archive_path":"`+archive+`","feed":true}`))
		var se *SettingsError
		if !errors.As(err, &se) || se.Field != "feed" {
			t.Errorf("archive %q: err = %v, want a feed SettingsError", archive, err)
		}
	}
}

func TestSchemaFeedRefusedWhenAnotherTypeFeedsSameArchive(t *testing.T) {
	t.Parallel()
	svc, sr, _ := newTestService()
	seedSchema(t, sr, func(s *EntitySchema) {
		s.Name, s.Slug = "First", "first"
		s.Settings = jsontext.Value(`{"url_pattern":"/changelog/{slug}","archive_path":"/changelog","feed":true}`)
	})
	_, err := svc.CreateSchema(t.Context(), feedInput(`{"url_pattern":"/other/{slug}","archive_path":"/changelog/","feed":true}`))
	var se *SettingsError
	if !errors.As(err, &se) || se.Field != "feed" {
		t.Fatalf("create: err = %v, want a feed SettingsError", err)
	}

	// The same type re-saving its own feed is not a collision.
	mine := seedSchema(t, sr, func(s *EntitySchema) {
		s.Name, s.Slug = "Mine", "mine"
		s.Settings = jsontext.Value(`{"url_pattern":"/mine/{slug}","archive_path":"/mine"}`)
	})
	on := jsontext.Value(`{"url_pattern":"/mine/{slug}","archive_path":"/mine","feed":true}`)
	if _, err := svc.UpdateSchema(t.Context(), mine.ID, &UpdateSchemaInput{Settings: &on}); err != nil {
		t.Fatalf("own feed refused: %v", err)
	}
	clash := jsontext.Value(`{"url_pattern":"/mine/{slug}","archive_path":"/changelog","feed":true}`)
	_, err = svc.UpdateSchema(t.Context(), mine.ID, &UpdateSchemaInput{Settings: &clash})
	if !errors.As(err, &se) || se.Field != "feed" {
		t.Errorf("update: err = %v, want a feed SettingsError", err)
	}
}

func TestCreateSchemaFeedCollisionSeesEveryRowWithTheSlug(t *testing.T) {
	t.Parallel()
	svc, sr, er := newTestService()
	seedFeedEntry(t, sr, er, "feed.xml") // the page that matters
	// A legacy row of another type sharing the slug must not hide it.
	other := seedSchema(t, sr, func(s *EntitySchema) { s.Name, s.Slug = "Other", "other" })
	er.addEntity(&Entity{ID: uuid.New(), SchemaID: other.ID, Schema: other, Slug: "feed.xml", Name: "x", Status: StatusPublished})
	_, err := svc.CreateSchema(t.Context(), feedInput(`{`+feedTestPattern+`,"archive_path":"/changelog","feed":true}`))
	var se *SettingsError
	if !errors.As(err, &se) || se.Field != "feed" {
		t.Errorf("err = %v, want a feed SettingsError", err)
	}
}

func TestCreateSchemaFeedIgnoresDraftAtFeedPath(t *testing.T) {
	t.Parallel()
	svc, sr, er := newTestService()
	seedFeedEntry(t, sr, er, "feed.xml")
	for _, e := range er.entities {
		e.Status = StatusDraft
	}
	if _, err := svc.CreateSchema(t.Context(), feedInput(`{`+feedTestPattern+`,"archive_path":"/changelog","feed":true}`)); err != nil {
		t.Fatalf("a draft refused the feed: %v", err)
	}
}
