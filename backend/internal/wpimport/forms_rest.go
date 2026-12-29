package wpimport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"encoding/json/jsontext"

	"hatamoto.dev/core/internal/jsonx"
)

// restFormPageSize is how many entries one request asks for.
const restFormPageSize = 100

// loadForms reads the form definitions the application password can see:
// Contact Form 7, Gravity Forms and WPForms. A failure is a warning, never
// fatal. Entries are not read here; Gravity Forms forms carry a loader that
// the run calls when the owner asked for entries.
func (s *RESTSource) loadForms(ctx context.Context, d *Dump, namespaces []string) {
	for _, ns := range namespaces {
		switch {
		case ns == "contact-form-7/v1":
			s.loadCF7(ctx, d)
		case ns == "gf/v2":
			s.loadGF(ctx, d)
		}
	}
	s.loadWPForms(ctx, d)
}

// formAccessDenied reports a 401 or 403 answer.
func formAccessDenied(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && (he.Status == http.StatusUnauthorized || he.Status == http.StatusForbidden)
}

// loadCF7 reads the Contact Form 7 forms: the list, then each form's detail
// for its template and mail settings, and whether the site's captcha guards
// them.
func (s *RESTSource) loadCF7(ctx context.Context, d *Dump) {
	const base = "/contact-form-7/v1/contact-forms"
	var raw jsontext.Value
	if _, err := s.c.JSON(ctx, base, nil, &raw); err != nil {
		d.Warnings = append(d.Warnings, "could not read the Contact Form 7 forms with the application password: "+err.Error())
		return
	}
	list, err := cf7ListFromREST(raw)
	if err != nil {
		d.Warnings = append(d.Warnings, "could not read the Contact Form 7 forms: "+err.Error())
		return
	}
	start := len(d.Forms)
	for i, item := range list {
		if i >= maxExportForms {
			d.Warnings = append(d.Warnings, fmt.Sprintf("only the first %d Contact Form 7 forms were read", maxExportForms))
			break
		}
		f := item
		var detail jsontext.Value
		if _, err := s.c.JSON(ctx, base+"/"+url.PathEscape(item.ID), nil, &detail); err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("could not read Contact Form 7 form %s: %v", item.ID, err))
			continue
		}
		if full, err := cf7FromREST(detail); err == nil {
			f = full
			if f.Slug == "" {
				f.Slug = item.Slug
			}
			if f.Hash == "" {
				f.Hash = item.Hash
			}
		}
		d.Forms = append(d.Forms, cf7SourceForm(f, ViaREST))
	}
	if len(d.Forms) > start && s.cf7SiteCaptcha(ctx, d) {
		for i := start; i < len(d.Forms); i++ {
			markCaptcha(&d.Forms[i].Mapped)
		}
	}
}

// cf7CaptchaRe finds what Contact Form 7 prints on every page of the site when
// its reCAPTCHA (v3) or Turnstile integration is on: the wpcf7_recaptcha
// settings and their script, or the line that resets Turnstile after a send.
var cf7CaptchaRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`var\s+wpcf7_recaptcha\s*=|id=["']?wpcf7-recaptcha-js\b|wpcf7submit["']\s*,\s*e\s*=>\s*turnstile\.reset`)
})

// cf7SiteCaptcha reports whether the site runs Contact Form 7's reCAPTCHA or
// Turnstile integration. It guards every form of the plugin but lives in the
// plugin's settings, which the REST API does not serve, so the home page is
// read for the scripts the plugin adds to every page. A page that cannot be
// read counts as no captcha.
func (s *RESTSource) cf7SiteCaptcha(ctx context.Context, d *Dump) bool {
	home := strings.TrimRight(firstNonEmpty(d.Site.URL, s.c.Base.String()), "/") + "/"
	body, _, err := s.c.Do(ctx, home, 2<<20)
	return err == nil && cf7CaptchaRe().Match(body)
}

// gfRESTSummary is one member of the /gf/v2/forms listing.
type gfRESTSummary struct {
	ID      jsonNumberOrString `json:"id"`
	Title   string             `json:"title"`
	Entries jsonNumberOrString `json:"entries"`
}

// loadGF reads the Gravity Forms forms. A refusal means the application
// password has no access to the plugin API: the owner then uploads an export.
func (s *RESTSource) loadGF(ctx context.Context, d *Dump) {
	var raw jsontext.Value
	if _, err := s.c.JSON(ctx, "/gf/v2/forms", nil, &raw); err != nil {
		if formAccessDenied(err) {
			d.FormNeedsExport = appendUnique(d.FormNeedsExport, PluginGF)
			d.Warnings = append(d.Warnings, "Gravity Forms did not allow the application password to read forms: upload a Gravity Forms export")
		} else {
			d.Warnings = append(d.Warnings, "could not read the Gravity Forms forms: "+err.Error())
		}
		return
	}
	var list jsonList[gfRESTSummary]
	_ = list.UnmarshalJSON(raw)
	for i, sum := range list {
		if sum.ID == "" {
			continue
		}
		if i >= maxExportForms {
			d.Warnings = append(d.Warnings, fmt.Sprintf("only the first %d Gravity Forms forms were read", maxExportForms))
			break
		}
		var detail jsontext.Value
		if _, err := s.c.JSON(ctx, "/gf/v2/forms/"+url.PathEscape(string(sum.ID)), nil, &detail); err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("could not read Gravity Forms form %s: %v", sum.ID, err))
			continue
		}
		f, err := decodeGFForm(detail)
		if err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("could not read Gravity Forms form %s: not a form", sum.ID))
			continue
		}
		if f.ID == "" {
			f.ID = sum.ID
		}
		if f.Title == "" {
			f.Title = sum.Title
		}
		sf := gfSourceForm(f, ViaREST)
		sf.EntryCount, _ = strconv.Atoi(string(sum.Entries))
		sf.LoadEntries = s.gfEntryLoader(sf.ID, sf.Mapped.FieldNames)
		d.Forms = append(d.Forms, sf)
	}
}

// gfEntryLoader returns the loader of one form's entries. The entries are
// read when it is called, never at scan time.
func (s *RESTSource) gfEntryLoader(id string, names map[string]string) func(context.Context) ([]MappedEntry, error) {
	return func(ctx context.Context) ([]MappedEntry, error) {
		var out []MappedEntry
		for page := 1; len(out) < maxFormEntries; page++ {
			q := url.Values{}
			q.Set("paging[page_size]", strconv.Itoa(restFormPageSize))
			q.Set("paging[current_page]", strconv.Itoa(page))
			var resp struct {
				Total   jsonNumberOrString `json:"total_count"`
				Entries []map[string]any   `json:"entries"`
			}
			if _, err := s.c.JSON(ctx, "/gf/v2/forms/"+url.PathEscape(id)+"/entries", q, &resp); err != nil {
				return nil, err
			}
			for _, raw := range resp.Entries {
				if e, ok := gfEntry(raw, names); ok && len(out) < maxFormEntries {
					out = append(out, e)
				}
			}
			total, _ := strconv.Atoi(string(resp.Total))
			if len(resp.Entries) == 0 || len(out) >= total {
				break
			}
		}
		return out, nil
	}
}

// loadWPForms reads the WPForms forms from the REST base of the "wpforms"
// post type, when the site lists one. The form definition is the JSON in the
// post's raw content.
func (s *RESTSource) loadWPForms(ctx context.Context, d *Dump) {
	var types map[string]struct {
		RESTBase string `json:"rest_base"`
	}
	if _, err := s.c.JSON(ctx, "/wp/v2/types", nil, &types); err != nil {
		return
	}
	base := types["wpforms"].RESTBase
	if base == "" {
		return
	}
	q := url.Values{"context": {"edit"}}
	err := s.c.Paged(ctx, "/wp/v2/"+strings.Trim(base, "/"), q, maxExportForms, func(v jsontext.Value) error {
		var p struct {
			ID      int         `json:"id"`
			Title   restContent `json:"title"`
			Content restContent `json:"content"`
		}
		if err := jsonx.Unmarshal(v, &p, remoteOpts); err != nil || p.Content.Raw == "" {
			return nil
		}
		sf, err := wpformsFromJSON([]byte(p.Content.Raw), ViaREST)
		if err != nil {
			d.Warnings = append(d.Warnings, fmt.Sprintf("could not read WPForms form %d: not a form", p.ID))
			return nil
		}
		if sf.ID == "" {
			sf.ID = strconv.Itoa(p.ID)
		}
		if sf.Title == "" {
			sf.Title = firstNonEmpty(p.Title.Raw, p.Title.Rendered)
		}
		d.Forms = append(d.Forms, sf)
		return nil
	})
	if err != nil {
		d.Warnings = append(d.Warnings, "could not read the WPForms forms with the application password: "+err.Error())
	}
}
