package wpimport

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

const (
	// maxFormPages is how many public pages the fallback fetches per run.
	maxFormPages = 20
	// maxFormPageBytes is the size cap of one fetched page.
	maxFormPageBytes = 2 << 20
)

// pageFormNote is the report note of a form that has no fields on the page.
const pageFormNote = "could not rebuild from the page: upload the export file"

// ninjaUnboundNote is the note of a Ninja Forms reference that stays unresolved
// although an export file was uploaded: the file has no form id to match.
const ninjaUnboundNote = "the shortcode stays unresolved: the uploaded Ninja Forms export has no form id, so it cannot be matched to this form; replace the shortcode with [form slug=...] by hand"

// pageForms rebuilds the forms that bodies reference but no other source
// supplied. A rendered body (REST) is read as it is; otherwise the public
// page of the item is fetched once, from the site's own host only and without
// credentials. Notes report pages that could not be read.
func (r *Runner) pageForms(ctx context.Context, have map[string]bool) (forms []SourceForm, notes []string) {
	if r.dump == nil {
		return nil, nil
	}
	// add takes the forms found on the page of pageTitle; a form without a
	// heading is named after that page, else after its plugin and id.
	add := func(list []SourceForm, pageTitle string) {
		for _, sf := range list {
			if k := formKey(sf.Plugin, sf.ID); !have[k] {
				have[k] = true
				if sf.Title == "" {
					sf.Title = pluginName(sf.Plugin) + " form " + sf.ID
					if t := oneLine(pageTitle); t != "" {
						sf.Title = "Form on " + t
					}
				}
				forms = append(forms, sf)
			}
		}
	}
	var client *Client
	fetched, failed := 0, 0
	for _, it := range r.dump.Items {
		missing := missingFormRefs(it.Content, have)
		if len(missing) == 0 {
			continue
		}
		add(FormsFromHTML(it.Content), it.Title)
		if len(missingFormRefs(it.Content, have)) == 0 || !r.pageFetchable(it.Link) || fetched >= maxFormPages {
			continue
		}
		if client == nil {
			c, err := NewClient(ClientOptions{URL: r.dump.Site.URL, AllowPrivate: r.opts.AllowPrivate})
			if err != nil {
				return forms, append(notes, "Forms on public pages were not read: "+err.Error())
			}
			client = c
		}
		fetched++
		body, _, final, err := client.doFinal(ctx, it.Link, maxFormPageBytes)
		if err == nil && !strings.EqualFold(final.Hostname(), r.siteHost) {
			err = fmt.Errorf("the page moved to another site")
		}
		if err != nil {
			failed++
			continue
		}
		add(FormsFromHTML(string(body)), it.Title)
	}
	if failed > 0 {
		notes = append(notes, fmt.Sprintf("%s could not be read to rebuild forms", plural(failed, "public page", "public pages")))
	}
	return forms, notes
}

// missingFormRefs lists the form references of a body that have no source yet.
func missingFormRefs(body string, have map[string]bool) []formRef {
	var out []formRef
	for _, ref := range scanFormRefs(body) {
		if !have[ref.Key()] {
			out = append(out, ref)
		}
	}
	return out
}

// pageFetchable tells whether link is an http(s) page on the site's own host.
func (r *Runner) pageFetchable(link string) bool {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return r.siteHost != "" && strings.EqualFold(u.Hostname(), r.siteHost)
}
