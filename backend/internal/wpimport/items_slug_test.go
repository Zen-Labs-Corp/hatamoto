package wpimport

import (
	"testing"

	"github.com/google/uuid"
)

// A draft WordPress has not given a slug yet (post_name empty) and that has the
// same title as a published page must not take the published page's slug, even
// when it comes first in the export: the live page keeps its slug and its URL.
func TestItemSlugDraftGivesWayToPublished(t *testing.T) {
	r := &Runner{
		schemaOf: map[string]string{"page": "page", "post": "post"},
		dump: &Dump{Items: []Item{
			{ID: "20", Type: "page", Status: "draft", Title: "Our Services"},
			{ID: "21", Type: "page", Status: wpPublish, Slug: "our-services", Title: "Our Services"},
			{ID: "30", Type: "page", Status: wpPublish, Slug: "about", Title: "About"},
			{ID: "31", Type: "page", Status: wpPublish, Slug: "about-2", Title: "About us"},
			{ID: "32", Type: "page", Status: "draft", Slug: "about", Title: "About (old)"},
			{ID: "33", Type: "page", Status: "draft", Title: "Pricing"},
			{ID: "34", Type: "post", Status: "draft", Title: "About"},
			{ID: "35", Type: "page", Status: wpFuture, Slug: "launch", Title: "Launch"},
			{ID: "36", Type: "page", Status: "pending", Title: "Launch"},
		}},
	}
	cases := []struct {
		id, want, why string
	}{
		{"20", "our-services-2", "empty draft gives way to the published page"},
		{"21", "our-services", "published page keeps its WordPress slug"},
		{"32", "about-3", "a draft's own slug gives way too, skipping slugs published items hold"},
		{"33", "pricing", "no clash: the title slug is kept"},
		{"34", "about", "only the same schema counts: a post may be called about"},
		{"36", "launch-2", "scheduled items hold their slug like published ones"},
	}
	byID := map[string]*Item{}
	for i := range r.dump.Items {
		byID[r.dump.Items[i].ID] = &r.dump.Items[i]
	}
	for _, c := range cases {
		it := byID[c.id]
		if got := r.itemSlug(it, it.Title); got != c.want {
			t.Errorf("%s (%s): slug %q, want %q", c.id, c.why, got, c.want)
		}
	}
}

// A re-sync leaves an item an earlier run imported to the old rule: renaming it
// now would clash with the slug the published page was given back then.
func TestItemSlugResyncKeepsEarlierImport(t *testing.T) {
	r := &Runner{
		schemaOf: map[string]string{"page": "page"},
		prior:    map[string]uuid.UUID{"20": uuid.New()},
		dump: &Dump{Items: []Item{
			{ID: "20", Type: "page", Status: "draft", Title: "Our Services"},
			{ID: "21", Type: "page", Status: wpPublish, Slug: "our-services", Title: "Our Services"},
			{ID: "22", Type: "page", Status: "draft", Title: "Our Services"},
		}},
	}
	if got := r.itemSlug(&r.dump.Items[0], "Our Services"); got != "our-services" {
		t.Errorf("earlier import: slug %q, want our-services (unchanged)", got)
	}
	if got := r.itemSlug(&r.dump.Items[2], "Our Services"); got != "our-services-2" {
		t.Errorf("new draft on a re-sync: slug %q, want our-services-2", got)
	}
}
