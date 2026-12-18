package wpimport

import (
	"strings"
	"testing"
)

// WordPress keeps a title in another script as a percent-encoded slug. A
// Hatamoto slug holds only a-z, 0-9 and hyphens, so such an item used to fail
// with "slug is empty" and its content was lost. It now gets its type and id.
func TestItemSlugNonLatinScripts(t *testing.T) {
	r := &Runner{
		schemaOf: map[string]string{"post": "post", "page": "page", "group_ride": "group-ride"},
		dump: &Dump{Items: []Item{
			{ID: "54", Type: "post", Status: wpPublish, Slug: "%e8%87%aa%e8%a1%8c%e8%bd%a6%e7%bb%b4%e4%bf%ae%e6%8c%87%e5%8d%97", Title: "自行车维修指南"},
			{ID: "7", Type: "page", Status: wpPublish, Slug: "%d0%bf%d1%80%d0%b8%d0%b2%d0%b5%d1%82-%d0%bc%d0%b8%d1%80", Title: "Привет мир"},
			{ID: "8", Type: "group_ride", Status: wpPublish, Slug: "%ce%b2%cf%8c%cf%81%ce%b5%ce%b9%ce%b1", Title: "Βόρεια"},
			{ID: "9", Type: "post", Status: "draft", Title: "مرحبا"},
			{ID: "55", Type: "post", Status: wpPublish, Slug: "ride-day-%f0%9f%9a%b4-and-coffee", Title: "Ride day 🚴 and coffee"},
			{ID: "56", Type: "post", Status: wpPublish, Slug: "cafe-racer", Title: "Café racer"},
		}},
	}
	want := map[string]string{
		"54": "post-54",
		"7":  "page-7",
		"8":  "group-ride-8",
		"9":  "post-9",
		"55": "ride-day-🚴-and-coffee", // the entity service drops the emoji, the words stay
		"56": "cafe-racer",
	}
	for i := range r.dump.Items {
		it := &r.dump.Items[i]
		if got := r.itemSlug(it, it.Title); got != want[it.ID] {
			t.Errorf("item %s (%s): slug %q, want %q", it.ID, it.Title, got, want[it.ID])
		}
	}
}

// A term whose name has no ASCII letter used to get "author-<hash>" as its slug,
// so a tag called 维修 lived at /tag/author-fede1630.
func TestTermSlugNonLatinNameUsesTheKind(t *testing.T) {
	for _, c := range []struct {
		t      Term
		prefix string
	}{
		{Term{Taxonomy: "post_tag", Slug: "%e7%bb%b4%e4%bf%ae", Name: "维修"}, "tag-"},
		{Term{Taxonomy: "category", Slug: "%d0%bd%d0%be%d0%b2%d0%be%d1%81%d1%82%d0%b8", Name: "Новости"}, "category-"},
		{Term{Taxonomy: "ride_region", Slug: "%e5%8c%97", Name: "北"}, "ride-region-"},
	} {
		got := termSlug(c.t)
		if !strings.HasPrefix(got, c.prefix) || strings.HasPrefix(got, "author-") || !nonSlug.MatchString(got) {
			t.Errorf("termSlug(%s %q) = %q, want a valid slug starting %q", c.t.Taxonomy, c.t.Name, got, c.prefix)
		}
	}
	if got := termSlug(Term{Taxonomy: "post_tag", Slug: "chains", Name: "Chains"}); got != "chains" {
		t.Errorf("ASCII tag: %q, want chains", got)
	}
}
