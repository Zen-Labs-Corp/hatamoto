package wpimport

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/taxonomy"
)

// maxTermSEO caps the category and tag pages read for their SEO values.
const maxTermSEO = 300

// loadTermSEO reads the head of the term archives and keeps what the owner set
// there. No plugin offers these values over REST in a common form, but each
// prints them.
func (s *RESTSource) loadTermSEO(ctx context.Context, d *Dump, plugin string) {
	if home, err := s.headSEO(ctx, d.Site.URL+"/", plugin); err != nil || home.NoIndex {
		return // the whole site is hidden, or cannot be read: nothing here is the terms' own
	}
	heads := make([]SEO, len(d.Terms))
	sem := make(chan struct{}, s.opts.Concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	read, over, failed := 0, 0, 0
	for i := range d.Terms {
		link := d.Terms[i].Link
		u, err := url.Parse(link)
		if err != nil || link == "" || u.RawQuery != "" {
			continue
		}
		if read++; read > maxTermSEO {
			over++
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			h, err := s.headSEO(ctx, link, plugin)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed++
				return
			}
			heads[i] = h
		}()
	}
	wg.Wait()
	ownTermSEO(d, heads)
	if over > 0 || failed > 0 {
		d.Warnings = append(d.Warnings, fmt.Sprintf("SEO data of %d category and tag pages was not read: check the ones you gave a title, a description or noindex", over+failed))
	}
}

// ownTermSEO sets Term.SEO from the heads of the term pages. A page prints a
// title either way, so a value counts as the owner's only when it is not what
// the plugin's template makes: a title shape that other terms of the taxonomy
// share, a description that is the term's own, the site's tagline or shared.
func ownTermSEO(d *Dump, heads []SEO) {
	shape := func(i int) string {
		return d.Terms[i].Taxonomy + "\x00" + strings.ReplaceAll(heads[i].Title, d.Terms[i].Name, "\x00")
	}
	shapes, descs, inTax := map[string]int{}, map[string]int{}, map[string]int{}
	for i, h := range heads {
		if h.Title != "" {
			shapes[shape(i)]++
			descs[h.Description]++
			inTax[d.Terms[i].Taxonomy]++
		}
	}
	for i, h := range heads {
		t := &d.Terms[i]
		if h.Title == "" {
			continue
		}
		named := t.Name != "" && strings.Contains(h.Title, t.Name)
		shared := shapes[shape(i)] > 1
		if shared && !named {
			continue // the same page for several terms, as a coming soon page is
		}
		var own taxonomy.TermSEO
		// The only term of a taxonomy has nothing to compare with: its name in
		// the title reads as the template.
		if !shared && (!named || inTax[t.Taxonomy] > 1) {
			own.MetaTitle = h.Title
			own.MetaTitle = withoutSiteName(h.Title, d.Site.Title)
			if own.MetaTitle == t.Name {
				own.MetaTitle = ""
			}
		}
		desc := strings.TrimSpace(h.Description)
		if desc != "" && descs[h.Description] == 1 && desc != strings.TrimSpace(d.Site.Tagline) && !strings.HasPrefix(termText(t.Description), strings.TrimRight(desc, ".\u2026 ")) {
			own.MetaDescription = desc
		}
		own.NoIndex = h.NoIndex
		if !own.IsZero() {
			t.SEO = &own
		}
	}
}

// withoutSiteName is the title without " - Site name" at its end, which the site
// adds itself.
func withoutSiteName(title, site string) string {
	for _, sep := range seo.Separators {
		if head, ok := strings.CutSuffix(title, " "+sep+" "+strings.TrimSpace(site)); ok && strings.TrimSpace(site) != "" {
			return strings.TrimSpace(head)
		}
	}
	return title
}

// termText is s without tags and with single spaces.
func termText(s string) string { return strings.Join(strings.Fields(stripTags(s)), " ") }

// setTermSEO stores the values on a term that has none yet, so a re-sync never
// replaces what the owner entered here.
func (r *Runner) setTermSEO(ctx context.Context, t Term, term *taxonomy.Term) {
	if t.SEO == nil || !term.SEO.IsZero() {
		return
	}
	if _, err := r.d.Taxonomy.UpdateTerm(ctx, taxonomy.UpdateTermInput{ID: term.ID, Name: term.Name, Slug: term.Slug, SEO: t.SEO}); err != nil {
		r.res.Warnings = append(r.res.Warnings, fmt.Sprintf("SEO values of %q (%s) not imported: %v", t.Name, t.Taxonomy, err))
	}
}
