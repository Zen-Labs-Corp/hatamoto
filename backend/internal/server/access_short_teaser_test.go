package server

import (
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// shortTeaserWords are n distinct words that appear in no fixture or layout.
func shortTeaserWords(n int) []string {
	words := make([]string, n)
	for i := range words {
		words[i] = fmt.Sprintf("alpha%02d", i+1)
	}
	return words
}

// shortTeaserEntity is a gated entry with no cut and no excerpt whose body is n words.
func shortTeaserEntity(slug string, n int) *entity.Entity {
	return gatedEntity(slug, `{"title":"Short","access":"members","content":"<p>`+strings.Join(shortTeaserWords(n), " ")+`</p>"}`)
}

func shortTeaserLeaks(out string, words []string) []string {
	var leaked []string
	for _, w := range words {
		if strings.Contains(out, w) {
			leaked = append(leaked, w)
		}
	}
	return leaked
}

func TestShortTeaser_NoBodyWords(t *testing.T) {
	t.Parallel()
	words := shortTeaserWords(30)
	e := shortTeaserEntity("short", 30)
	posts := []*entity.Entity{e}

	items := feedItems(posts, "https://x.io", func(e *entity.Entity) string { return "/blog/" + e.Slug }, nil, nil, nil)
	if len(items) != 1 {
		t.Fatalf("items %+v", items)
	}
	meta, _ := feedFixture()
	for name, out := range map[string]string{"rss": string(buildRSS(meta, items)), "atom": string(buildAtom(meta, items))} {
		if l := shortTeaserLeaks(out, words); len(l) > 0 {
			t.Errorf("%s leaked %v", name, l)
		}
		if !strings.Contains(out, "Short") {
			t.Errorf("%s: title missing", name)
		}
	}
	for _, c := range feedContents(posts) {
		if l := shortTeaserLeaks(c.(string), words); len(l) > 0 {
			t.Errorf("feedContents leaked %v", l)
		}
	}
	if l := shortTeaserLeaks(listItem(e, "/blog/short").Excerpt, words); len(l) > 0 {
		t.Errorf("listing card leaked %v", l)
	}
	if l := shortTeaserLeaks(describeEntity(e, nil).desc, words); len(l) > 0 {
		t.Errorf("llms description leaked %v", l)
	}
	if l := shortTeaserLeaks(llmsBody(e, "https://x.io", nil), words); len(l) > 0 {
		t.Errorf("llms body leaked %v", l)
	}
}

func TestShortTeaser_PageRender(t *testing.T) {
	words := shortTeaserWords(30)
	f := accessFixture(t, &fakeChecker{}, accessProviderInfo)
	f.next = func() (*routeResult, pageOutcome, error) {
		return &routeResult{Page: &PublicPageResponse{Entity: shortTeaserEntity("short", 30)}, Kind: resolveKindEntity}, pageOutcome{Status: 200}, nil
	}
	out := f.get(accessGatedPage, withCookies("hmp_club_s=bad")).Body.String()
	if l := shortTeaserLeaks(out, words); len(l) > 0 {
		t.Fatalf("page leaked %v: %s", l, out)
	}
	if !strings.Contains(out, `class="club-gate"`) {
		t.Errorf("the gate does not render: %s", out)
	}
}

func TestShortTeaser_LongBodyKeepsTeaser(t *testing.T) {
	t.Parallel()
	words := shortTeaserWords(80)
	e := shortTeaserEntity("long", 80)
	// The page's attribute JSON is built the same way for every surface.
	var attrs map[string]any
	_ = jsonx.Unmarshal(entity.TeaserAttributes(e.Attributes), &attrs, jsonx.Stored)
	if c, _ := attrs["content"].(string); !strings.Contains(c, words[0]) || strings.Contains(c, words[entity.TeaserWords]) {
		t.Errorf("teaser content %q", c)
	}
	card := listItem(e, "/blog/long").Excerpt
	if !strings.Contains(card, words[0]) || strings.Contains(card, words[entity.TeaserWords]) {
		t.Errorf("card %q", card)
	}
	for _, c := range feedContents([]*entity.Entity{e}) {
		if s := c.(string); !strings.Contains(s, words[0]) || strings.Contains(s, words[entity.TeaserWords]) {
			t.Errorf("feed content %q", s)
		}
	}
}
