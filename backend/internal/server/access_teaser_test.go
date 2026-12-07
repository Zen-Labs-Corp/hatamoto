package server

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/entity"
)

const (
	teaserPublic = "Public opening sentence."
	teaserSecret = "Secret gated sentence."
)

func gatedEntity(slug, attrs string) *entity.Entity {
	pub := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	return &entity.Entity{ID: uuid.New(), Name: slug, Slug: slug, Status: entity.StatusPublished, Attributes: []byte(attrs), PublishedAt: &pub}
}

func TestAccessTeaser_Feed(t *testing.T) {
	t.Parallel()
	cut := gatedEntity("cut", `{"title":"Cut","access":"members","content":"<p>`+teaserPublic+`</p><hr class=\"hm-cut\"><p>`+teaserSecret+`</p>"}`)
	nocut := gatedEntity("nocut", `{"title":"NoCut","access":{"level":"paid"},"excerpt":"Just the excerpt.","content":"<p>`+teaserSecret+`</p>"}`)
	origCut := string(cut.Attributes)
	posts := []*entity.Entity{cut, nocut}
	items := feedItems(posts, "https://x.io", func(e *entity.Entity) string { return "/blog/" + e.Slug }, nil, nil, nil)
	if len(items) != 2 {
		t.Fatalf("items %+v", items)
	}
	meta, _ := feedFixture()
	for name, out := range map[string]string{"rss": string(buildRSS(meta, items)), "atom": string(buildAtom(meta, items))} {
		if !strings.Contains(out, teaserPublic) {
			t.Errorf("%s: teaser missing", name)
		}
		if strings.Contains(out, teaserSecret) {
			t.Errorf("%s: gated sentence leaked", name)
		}
		if !strings.Contains(out, "Just the excerpt.") {
			t.Errorf("%s: excerpt missing for the entry without a cut", name)
		}
	}
	if string(cut.Attributes) != origCut {
		t.Error("feedItems mutated the entity")
	}
	for _, c := range feedContents(posts) {
		if strings.Contains(c.(string), teaserSecret) {
			t.Error("feedContents leaked the body")
		}
	}
}

func TestAccessTeaser_LlmsTxt(t *testing.T) {
	t.Parallel()
	e := gatedEntity("g", `{"title":"G","access":"members","content":"<p>`+teaserPublic+`</p><hr class=\"hm-cut\"><p>`+teaserSecret+`</p>"}`)
	e.Name = "G"
	if d := describeEntity(e, nil).desc; d != teaserPublic {
		t.Errorf("description %q", d)
	}
	body := llmsBody(e, "https://x.io", nil)
	if !strings.Contains(body, teaserPublic) || strings.Contains(body, teaserSecret) {
		t.Errorf("body %q", body)
	}
	pub := gatedEntity("p", `{"content":"<p>`+teaserPublic+`</p><p>`+teaserSecret+`</p>"}`)
	if !strings.Contains(llmsBody(pub, "https://x.io", nil), teaserSecret) {
		t.Error("public body changed")
	}
}

func TestAccessTeaser_ListingCard(t *testing.T) {
	t.Parallel()
	e := gatedEntity("g", `{"title":"G","access":"paid","content":"<p>`+teaserPublic+`</p><hr class=\"hm-cut\"><p>`+teaserSecret+`</p>"}`)
	it := listItem(e, "/blog/g")
	if !strings.Contains(it.Excerpt, "Public opening") || strings.Contains(it.Excerpt, "Secret") {
		t.Errorf("excerpt %q", it.Excerpt)
	}
	long := gatedEntity("l", `{"access":"members","content":"<p>`+strings.Repeat("word ", 60)+`</p><p>`+teaserSecret+`</p>"}`)
	if got := listItem(long, "/blog/l").Excerpt; strings.Contains(got, "Secret") {
		t.Errorf("excerpt %q", got)
	}
}
