package admin

import (
	"net/url"
	"strconv"
	"testing"
	"time"

	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestBulkDeletePageFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	fg, ff, _, fm, s1 := submissionRig(t)
	pseudoDefault(t, fg)
	s2 := ff.addSub(fm, form.SubmissionStatusNew, time.Now(), map[string]any{"name": "Bob"})
	lg, fl, target, _ := newLinkRig(t)
	pseudoDefault(t, lg)
	r1, r2 := fl.add("a", target, "manual"), fl.add("b", target, "manual")
	rg, fr := newRedirectRig(t)
	pseudoDefault(t, rg)
	d1, d2 := fr.add("/a", "/x", 301), fr.add("/b", "/y", 301)

	for _, c := range []struct {
		noun, path, pageTitle string
		g                     *rig
		ids                   []string
		title, body, button   string
	}{
		{"submissions", "/admin/forms/submissions/bulk?form=" + fm.ID.String(), "Delete submissions", fg, []string{s1.ID.String(), s2.ID.String()}, msgFormsBulkDeleteTitle, msgFormsBulkDeleteBody, msgFormsBulkDeleteButton},
		{"rules", "/admin/settings/linking/rules/bulk", "Delete rules", lg, []string{r1.ID.String(), r2.ID.String()}, msgLinkingBulkDeleteTitle, msgLinkingBulkDeleteBody, msgLinkingBulkDeleteButton},
		{"redirects", redirectsBase + "/bulk", "Delete redirects", rg, []string{d1.ID.String(), d2.ID.String()}, msgRedirBulkDeleteTitle, msgRedirBulkDeleteBody, msgRedirBulkDeleteButton},
	} {
		for n := 1; n <= 2; n++ {
			t.Run(c.noun+" "+strconv.Itoa(n), func(t *testing.T) {
				body := c.g.do("POST", c.path, "owner-token", url.Values{"action": {"delete"}, "id": c.ids[:n]}, nil).Body.String()
				wantRaw(t, body, `<title>`+P(c.pageTitle)+` · `)
				wantEsc(t, body, `<div class="hm-pageheader__title"><h1>`, pl.Plural(c.title, n), `</h1>`)
				wantEsc(t, body, `hm-callout__title">`, P("This cannot be undone"), `</`)
				wantEsc(t, body, `hm-callout__body">`, pl.Plural(c.body, n), `</`)
				wantAt(t, body, `"><span>`, "Cancel", `</span></a><button type="submit" class="hm-btn hm-btn--danger">`)
				wantEsc(t, body, `hm-btn--danger"><span>`, pl.Plural(c.button, n), `</span>`)
			})
		}
	}
}
