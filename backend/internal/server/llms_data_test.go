package server

import (
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/llmstxt"
)

func TestFallbackDescriptionBuilderDocIsPlain(t *testing.T) {
	var attrs map[string]any
	doc := `{"page_doc":{"v":2,"nodes":[
		{"id":"a","t":"heading","p":{"text":"Work","level":2}},
		{"id":"b","t":"text","p":{"html":"<p>Three <strong>shops</strong> and a <a href=\"https://acme.example/p\">portfolio</a> in snake_case.</p>"}}]}}`
	if err := jsonx.Unmarshal([]byte(doc), &attrs, jsonx.StoredLoose); err != nil {
		t.Fatal(err)
	}
	const want = "Three shops and a portfolio in snake_case."
	if got := fallbackDescription(attrs, nil); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLLMsLocaleResolverSingleLocale(t *testing.T) {
	// No locales configured: the default tag is empty, entries carry "en".
	resolve := llmsLocaleResolver(&entity.LocaleSet{})
	for _, loc := range []string{"en", "", entity.LocaleShared, "fr"} {
		if got := resolve(&entity.SitemapEntry{Locale: loc}); got != "" {
			t.Errorf("single-locale entry %q resolves to %q, want the default bucket", loc, got)
		}
	}
}

func TestLLMsLocaleResolverMulti(t *testing.T) {
	set, err := entity.NewLocaleSet("en", []entity.LocaleEntry{{Tag: "en"}, {Tag: "fr", Segment: "fr"}}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	resolve := llmsLocaleResolver(set)
	for loc, want := range map[string]string{"en": "en", "fr": "fr", "": "en", entity.LocaleShared: "en"} {
		if got := resolve(&entity.SitemapEntry{Locale: loc}); got != want {
			t.Errorf("entry %q resolves to %q, want %q", loc, got, want)
		}
	}
}

func TestLLMsDescriptionsArePlainText(t *testing.T) {
	long := strings.Repeat("growth ", 60)
	cases := []struct {
		name, attrs, want string
	}{
		{"literal markup content", `{"content":"<section class=\"x\"><h2>Hi</h2><p>there  friend</p></section>"}`, "Hi there friend"},
		{"escaped markup content", `{"content":"&lt;section class=\"x\"&gt;Hi there&lt;/section&gt;"}`, "Hi there"},
		{"markup description", `{"description":"<p>Para <b>bold</b></p>"}`, "Para bold"},
		{"escaped markup description", `{"description":"&lt;p&gt;Para &lt;b&gt;bold&lt;/b&gt;&lt;/p&gt;"}`, "Para bold"},
		{"entities excerpt", `{"excerpt":"digestible &#038; actionable &amp; growth"}`, "digestible & actionable & growth"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := gatedEntity("g", c.attrs)
			e.Name = "G"
			if got := describeEntity(e, nil).desc; got != c.want {
				t.Errorf("llms.txt desc = %q, want %q", got, c.want)
			}
			if strings.HasPrefix(c.name, "literal") || strings.HasPrefix(c.name, "escaped markup content") {
				return // body comes from content, not the description fallback
			}
			w := llmstxt.NewFullWriter(llmstxt.Site{Name: "x", BaseURL: "https://x.io"}, 1<<20)
			w.Add(llmstxt.Page{Name: "G", Path: "/g", Updated: "2026-01-01", Body: llmsBody(e, "https://x.io", nil)})
			out, _ := w.Finish(0)
			if strings.ContainsAny(string(out), "<>") || strings.Contains(string(out), "&#") || strings.Contains(string(out), "&amp;") {
				t.Errorf("llms-full not plain: %s", out)
			}
			if !strings.Contains(string(out), c.want) {
				t.Errorf("llms-full missing %q: %s", c.want, out)
			}
		})
	}

	t.Run("cap at word boundary", func(t *testing.T) {
		e := gatedEntity("g", `{"description":"<p>`+long+`</p>"}`)
		got := describeEntity(e, nil).desc
		if !strings.HasSuffix(got, "growth…") || strings.Contains(got, "<") {
			t.Errorf("desc %q", got)
		}
	})
	t.Run("llms-full body is not truncated", func(t *testing.T) {
		desc := strings.TrimSpace(strings.Repeat("growth ", 200))
		e := gatedEntity("g", `{"description":"<p>`+desc+`</p>"}`)
		if got := llmsBody(e, "https://x.io", nil); got != desc {
			t.Errorf("body len %d, want %d", len(got), len(desc))
		}
	})
	t.Run("job title", func(t *testing.T) {
		e := gatedEntity("g", `{"job_title":"Head of <b>R&amp;D</b>"}`)
		if got := describeEntity(e, nil).job; got != "Head of R&D" {
			t.Errorf("job %q", got)
		}
	})
}
