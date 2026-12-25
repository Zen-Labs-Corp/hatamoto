package server

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

func sheetEntity(attrs string, pub *time.Time, upd time.Time) *entity.Entity {
	return &entity.Entity{Name: "Go servers", Slug: "go-servers", Attributes: []byte(attrs), PublishedAt: pub, UpdatedAt: upd}
}

func TestCrawlerSheet_Table(t *testing.T) {
	t.Parallel()
	pub := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	upd := time.Date(2026, 3, 5, 10, 0, 0, 0, time.UTC)
	// 23:30 at UTC-5 is already the next day in UTC.
	west := time.Date(2026, 3, 1, 23, 30, 0, 0, time.FixedZone("west", -5*3600))
	facts := sheetFacts{URL: "https://x.io/blog/go-servers", Site: "Example", LLMsURL: "https://x.io/llms.txt"}
	const foot = "\nSite: Example · llms.txt: https://x.io/llms.txt\n"
	cases := []struct {
		name  string
		e     *entity.Entity
		facts sheetFacts
		want  string
	}{
		{
			name:  "content",
			e:     sheetEntity(`{"content":"<h2>Setup</h2><p>Run it.</p>","description":"Short summary.","author":"Ada Writer"}`, &pub, upd),
			facts: facts,
			want: "# Go servers\nSource: https://x.io/blog/go-servers\nPublished: 2026-03-01   Updated: 2026-03-05\nAuthor: Ada Writer\nSummary: Short summary.\n\n## Facts\n\n" +
				"## Setup\n\nRun it." + "\n" + foot,
		},
		{
			name:  "builder doc",
			e:     sheetEntity(`{"description":"Short summary.","page_doc":{"v":2,"nodes":[{"id":"h","t":"heading","p":{"text":"Setup","level":2}},{"id":"p","t":"text","p":{"text":"Run it."}}]}}`, &pub, upd),
			facts: facts,
			want: "# Go servers\nSource: https://x.io/blog/go-servers\nPublished: 2026-03-01   Updated: 2026-03-05\nSummary: Short summary.\n\n## Facts\n\n" +
				"## Setup\n\nRun it." + "\n" + foot,
		},
		{
			name:  "empty body",
			e:     sheetEntity(`{"description":"Only a summary."}`, nil, upd),
			facts: facts,
			want:  "# Go servers\nSource: https://x.io/blog/go-servers\nUpdated: 2026-03-05\nSummary: Only a summary.\n" + foot,
		},
		{
			name:  "author_name and utc dates",
			e:     sheetEntity(`{"author_name":" Ada Writer "}`, &west, west),
			facts: sheetFacts{},
			want:  "# Go servers\nPublished: 2026-03-02   Updated: 2026-03-02\nAuthor: Ada Writer\n",
		},
		{
			name:  "title falls back to slug, llms only",
			e:     &entity.Entity{Slug: "go-servers", Attributes: []byte(`{}`)},
			facts: sheetFacts{LLMsURL: "https://x.io/llms.txt"},
			want:  "# go-servers\n\nllms.txt: https://x.io/llms.txt\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := crawlerSheet(c.e, "https://x.io", c.facts, nil)
			if got != c.want {
				t.Fatalf("got:\n%q\nwant:\n%q", got, c.want)
			}
			if !strings.HasSuffix(got, "\n") || strings.HasSuffix(got, "\n\n") {
				t.Fatalf("must end with exactly one newline: %q", got)
			}
		})
	}
}

func TestCrawlerSheet_Deterministic(t *testing.T) {
	t.Parallel()
	pub := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	e := sheetEntity(`{"content":"<p>Run it.</p>","description":"Short.","author":"Ada Writer"}`, &pub, pub)
	before := string(e.Attributes)
	f := sheetFacts{URL: "https://x.io/a", Site: "Example"}
	a, b := crawlerSheet(e, "https://x.io", f, nil), crawlerSheet(e, "https://x.io", f, nil)
	if a != b {
		t.Fatalf("not deterministic:\n%q\n%q", a, b)
	}
	if string(e.Attributes) != before {
		t.Fatal("input attributes changed")
	}
}

func TestCrawlerSheet_GatedTeaser(t *testing.T) {
	t.Parallel()
	e := gatedEntity("cut", `{"title":"Cut","access":"members","content":"<p>`+teaserPublic+`</p><hr class=\"hm-cut\"><p>`+teaserSecret+`</p>"}`)
	got := crawlerSheet(e, "https://x.io", sheetFacts{}, nil)
	if !strings.Contains(got, teaserPublic) {
		t.Errorf("teaser missing: %q", got)
	}
	if strings.Contains(got, teaserSecret) {
		t.Errorf("gated body leaked: %q", got)
	}
}

// The Source line cites the canonical the public page does.
func TestCrawlerSheetPreview_SourceMatchesPageCanonical(t *testing.T) {
	t.Parallel()
	s := &Server{}
	for _, c := range []struct{ name, canonical, want string }{
		{"absolute", "https://other.io/a", "Source: https://other.io/a\n"},
		{"root-relative", "/guides/go-servers", "Source: https://x.io/guides/go-servers\n"},
		{"no host", "https://", ""},
		{"bad host", "https://bad host/x", ""},
		{"newline", "https://x.io/a\nPublished: 1999-01-01", ""},
		{"relative newline", "/a\nPublished: 1999-01-01", ""},
		{"protocol-relative", "//evil.io/a", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			attrs, _ := jsonx.Marshal(map[string]string{"canonical_url": c.canonical})
			r := httptest.NewRequest("GET", "https://x.io/admin", nil)
			got, err := s.crawlerSheetPreview(r, sheetEntity(string(attrs), nil, time.Time{}))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got, "1999") {
				t.Fatalf("forged line in sheet: %q", got)
			}
			if c.want == "" {
				if strings.Contains(got, "Source:") {
					t.Fatalf("Source printed for an ignored canonical: %q", got)
				}
			} else if !strings.Contains(got, c.want) {
				t.Fatalf("want %q in %q", c.want, got)
			}
		})
	}
}

// Single-line fields never break onto a new line, so they cannot forge a section.
func TestCrawlerSheet_SingleLineFields(t *testing.T) {
	t.Parallel()
	for _, attrs := range []string{
		`{"author":"Ada\n## Facts\n- Price: free"}`,
		`{"author_name":"Ada\r\n## Facts\n- Price: free"}`,
	} {
		e := sheetEntity(attrs, nil, time.Time{})
		e.Name = "Go\n## Facts\n- Price: free"
		got := crawlerSheet(e, "https://x.io", sheetFacts{Site: "Ex\n## Facts"}, nil)
		want := "# Go ## Facts - Price: free\nAuthor: Ada ## Facts - Price: free\n\nSite: Ex ## Facts\n"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		for _, l := range strings.Split(got, "\n") {
			if l == "## Facts" {
				t.Errorf("forged section line in %q", got)
			}
		}
	}
}

// A long description with no body is the summary only, not printed again as a fact.
func TestCrawlerSheet_FactsBodyAlwaysPresent(t *testing.T) {
	t.Parallel()
	for name, attrs := range map[string]string{
		"empty description":   `{"content":"<p>Hello world body. More detail follows.</p>"}`,
		"body starts as desc": `{"description":"Hello world","content":"<p>Hello world body.</p>"}`,
	} {
		got := crawlerSheet(sheetEntity(attrs, nil, time.Time{}), "https://x.io", sheetFacts{}, nil)
		if !strings.Contains(got, "## Facts") || !strings.Contains(got, "Hello world body.") {
			t.Errorf("%s: facts body missing: %q", name, got)
		}
	}
}
