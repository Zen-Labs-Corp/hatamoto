package server

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/cache"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/render"
)

func typeFeedSnapshot(t *testing.T) *entity.URLSnapshot {
	t.Helper()
	return fixtureSnapshot(t, map[string]string{
		"changelog": `{"url_pattern":"/changelog/{slug}","archive_path":"/changelog/","feed":true}`,
		"notes":     `{"url_pattern":"/notes/{slug}","archive_path":"/notes/"}`,
		"loose":     `{"url_pattern":"/loose/{slug}","feed":true}`,
	})
}

func TestTypeFeedConfig(t *testing.T) {
	snap := typeFeedSnapshot(t)
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/changelog/feed.xml", "changelog"},
		{"/changelog/atom.xml", "changelog"},
		{"/fr/changelog/feed.xml", ""},
		{"/changelog/feed.xml/", ""},
		{"/changelog/rss.xml", ""},
		{"/other/feed.xml", ""},
		{"/notes/feed.xml", ""},
		{"/loose/feed.xml", ""},
		{"/feed.xml", ""},
	} {
		got := ""
		if c := typeFeedConfig(snap, tc.path); c != nil {
			got = c.SchemaSlug
		}
		if got != tc.want {
			t.Errorf("typeFeedConfig(%q) = %q, want %q", tc.path, got, tc.want)
		}
		if isTypeFeedPath(snap, tc.path) != (tc.want != "") {
			t.Errorf("isTypeFeedPath(%q) disagrees", tc.path)
		}
	}
}

func TestTypeFeedPaths(t *testing.T) {
	got := typeFeedPaths(typeFeedSnapshot(t))
	want := []string{"/changelog/feed.xml", "/changelog/atom.xml"}
	if !slices.Equal(got, want) {
		t.Errorf("typeFeedPaths = %v, want %v", got, want)
	}
}

func TestTypeFeedLinksClone(t *testing.T) {
	in := make([]render.FeedLink, 1, 4)
	in[0] = render.FeedLink{Title: "Site", Type: "application/rss+xml", Href: "/feed.xml"}
	cfg := typeFeedSnapshot(t).Configs()
	var c *entity.SchemaURLConfig
	for _, x := range cfg {
		if x.SchemaSlug == "changelog" {
			c = x
		}
	}
	out := typeFeedLinks(in, "Site", c)
	if len(out) != 3 {
		t.Fatalf("len = %d, want 3", len(out))
	}
	if want := "Site: " + pluralLabel(c.Name); out[1].Title != want || out[2].Title != want+" (Atom)" {
		t.Errorf("titles = %q, %q", out[1].Title, out[2].Title)
	}
	if out[1].Href != "/changelog/feed.xml" || out[2].Href != "/changelog/atom.xml" {
		t.Errorf("hrefs = %q, %q", out[1].Href, out[2].Href)
	}
	if extra := in[:cap(in)][1]; extra != (render.FeedLink{}) {
		t.Errorf("input backing array written: %+v", extra)
	}
}

func TestTypeFeedCacheKeyDroppedOnPublish(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	c := cache.New(log)
	key := cache.RenderedPageKey("feed:https://example.test", "/changelog/feed.xml")
	if err := c.Set(ctx, key, []byte("<rss/>"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, key); err != nil {
		t.Fatalf("stored feed missing: %v", err)
	}
	if err := cache.NewCacheInvalidator(c, log).InvalidateEntity(ctx, uuid.New(), "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(ctx, key); err == nil {
		t.Error("type feed kept after an entity change")
	}
}
