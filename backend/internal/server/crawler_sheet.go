package server

import (
	"net/http"
	"strings"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/llmstxt"
	"hatamoto.dev/core/internal/seo"
)

// sheetFacts are the facts of a crawler sheet the entity row does not carry.
type sheetFacts struct {
	URL     string // absolute address of the page; "" omits Source
	Site    string // site name; "" omits it from the footer
	LLMsURL string // absolute /llms.txt; "" when the file is off
}

// crawlerSheet is the Markdown fact sheet of one entity: title, source, dates,
// author, summary, then the body as llms-full.txt has it. Pure and deterministic.
func crawlerSheet(e *entity.Entity, base string, f sheetFacts, resolve llmstxt.RefResolver) string {
	d := describeEntity(e, resolve)
	title := llmstxt.OneLine(d.name, 0)
	if title == "" {
		title = e.Slug
	}
	var b strings.Builder
	line := func(s string) {
		b.WriteString(s)
		b.WriteByte('\n')
	}
	line("# " + title)
	if f.URL != "" {
		line("Source: " + f.URL)
	}
	var dates []string
	if e.PublishedAt != nil {
		dates = append(dates, "Published: "+e.PublishedAt.UTC().Format("2006-01-02"))
	}
	if !e.UpdatedAt.IsZero() {
		dates = append(dates, "Updated: "+e.UpdatedAt.UTC().Format("2006-01-02"))
	}
	if len(dates) > 0 {
		line(strings.Join(dates, "   "))
	}
	attrs := entityAttrs(e)
	author := llmstxt.OneLine(strAttr(attrs, "author"), 0)
	if author == "" {
		author = llmstxt.OneLine(strAttr(attrs, "author_name"), 0)
	}
	if author != "" {
		line("Author: " + author)
	}
	if d.desc != "" {
		line("Summary: " + d.desc)
	}
	if body := strings.TrimSpace(llmsBody(e, base, resolve)); body != "" && !strings.HasPrefix(body, strings.TrimSuffix(d.desc, "…")) {
		line("")
		line("## Facts")
		line("")
		line(body)
	}
	var foot []string
	if site := llmstxt.OneLine(f.Site, 0); site != "" {
		foot = append(foot, "Site: "+site)
	}
	if f.LLMsURL != "" {
		foot = append(foot, "llms.txt: "+f.LLMsURL)
	}
	if len(foot) > 0 {
		line("")
		line(strings.Join(foot, " · "))
	}
	return b.String()
}

// crawlerSheetPreview builds the sheet of e as the server would serve it (admin preview).
func (s *Server) crawlerSheetPreview(r *http.Request, e *entity.Entity) (string, error) {
	ctx := r.Context()
	base := s.publicBaseURL(r)
	cp := *e // rows are shared; applyAuthorNameFrom replaces Attributes on the copy only
	s.applyAuthorNameFrom(ctx, &cp, nil)
	var set seo.AIFiles
	if st := s.seoSettings(ctx); st != nil {
		set = st.AIFiles
	}
	site, _ := s.llmsSite(ctx, base, set)
	f := sheetFacts{Site: site.Name}
	if !set.LLMsOff {
		f.LLMsURL = base + "/llms.txt"
	}
	if c := canonicalFromAttribute(strAttr(entityAttrs(&cp), "canonical_url"), base); c != "" {
		f.URL = c
	} else if s.db != nil {
		f.URL = base + s.entityPublicPath(ctx, &cp)
	}
	return crawlerSheet(&cp, base, f, s.llmsResolver(ctx)), nil
}
