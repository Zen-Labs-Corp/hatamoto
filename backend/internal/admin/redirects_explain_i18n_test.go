package admin

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/redirect"
)

// explainFailing is an explainer that always fails.
type explainFailing struct{ err error }

func (f explainFailing) ExplainURL(context.Context, string) (URLExplanation, error) {
	return URLExplanation{}, f.err
}

const explainURL = redirectsBase + "/explain"

func TestRedirectExplainFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	title := `<p class="hm-callout__title">`

	g, _ := newRedirectRig(t)
	pseudoDefault(t, g)
	get := func(g *rig, path string) string {
		t.Helper()
		return g.do("GET", explainURL+"?path="+url.QueryEscape(path), "owner-token", nil, nil).Body.String()
	}

	empty := g.do("GET", explainURL, "owner-token", nil, nil).Body.String()
	wantAt(t, empty, "<title>", "Explain a URL", " · Hatamoto")
	wantAt(t, empty, `<nav class="hm-tabs" aria-label="`, "Redirect tools", `"`)
	wantAt(t, empty, `<label class="hm-field__label" for="path">`, "Address path", ` <span class="hm-field__req">`)
	wantAt(t, empty, `<span class="hm-visually-hidden">(</span>`, "Required", `<span class="hm-visually-hidden">)</span>`)
	wantAt(t, empty, `<p class="hm-field__help" id="path-help">`, "The path of an address on your site, starting with /.", `</p>`)
	wantAt(t, empty, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Explain", `</span></button>`)

	body := get(g, "/old")
	wantAt(t, body, `<h2 class="hm-card__title" id="explain-result-title">`, "Result", `</h2>`)
	wantAt(t, body, title, "Redirected", `</p>`)
	wantEsc(t, body, `<div class="hm-callout__body">`, pl.T(msgRedirExplainVerdictRedirect, i18n.A("path", "/old"), i18n.A("target", "/new"), i18n.A("status", "301"), i18n.A("provider", pl.T(msgRedirProviderRules))), `</div>`)
	wantAt(t, body, `aria-label="`, "How each step answered", `" tabindex="0"`)
	if want := `<caption class="hm-visually-hidden">` + escaped("How each redirect step answered for {path}", i18n.A("path", "/old")) + `</caption>`; !strings.Contains(body, want) {
		t.Errorf("missing the steps caption %q", want)
	}
	wantAt(t, body, `<th scope="col">`, "Step", `</th>`)
	wantAt(t, body, `<th scope="col">`, "Answer", `</th>`)
	wantAt(t, body, `<th scope="col">`, "Rule", `</th>`)
	wantAt(t, body, `<th scope="row" class="hm-table__rowhead">`, "Your redirect rules", `</th>`)
	wantAt(t, body, `data-label="`, "Answer", `"`)
	wantAt(t, body, `data-label="`, "Rule", `"`)
	wantAt(t, body, `hm-badge__dot" aria-hidden="true"></span>`, "Matched", `</span>`)
	wantEsc(t, body, `<span>`, pl.T(msgRedirExplainMatched, i18n.A("target", "/new"), i18n.A("status", "301")), ` (exact)</span>`)
	wantAt(t, body, `<p class="hm-muted">`, "Address checked as", ` <code>/old</code> `+P("(repeated slashes and a trailing slash are ignored).")+`</p>`)

	body = get(g, "/about")
	wantAt(t, body, title, "Page found", `</p>`)
	wantEsc(t, body, `<div class="hm-callout__body">`, pl.T(msgRedirExplainVerdictPage, i18n.A("path", "/about"), i18n.A("name", "About us")), `</div>`)
	wantAt(t, body, `<p class="hm-muted">`, "Canonical address", ` <code>/about</code> · page</p>`)
	wantAt(t, body, `hm-badge__dot" aria-hidden="true"></span>`, "No match", `</span>`)
	wantAt(t, body, `<th scope="row" class="hm-table__rowhead">`, "Built-in WordPress addresses", `</th>`)

	body = get(g, "/nothing")
	wantAt(t, body, title, "Nothing answers this address", `</p>`)
	wantEsc(t, body, `<div class="hm-callout__body">`, pl.T(msgRedirExplainVerdictNone, i18n.A("path", "/nothing")), `</div>`)
	wantAt(t, body, `<span>`, "Create a redirect for it", `</span></a>`)

	h, _ := newRedirectRig(t)
	pseudoDefault(t, h)
	h.a.deps.Growth.Explain = fakeExplainer{answers: map[string]URLExplanation{
		"/":     {Page: PageAnswer{Kind: "home", Name: "Home", Path: "/"}},
		"/blog": {Page: PageAnswer{Kind: "archive", Name: "Blog", Path: "/blog"}},
		"/slug": {Redirects: &redirect.Answer{Path: "/slug", Normalised: "/slug", MatchedBy: "bare_slug_to_blog", Redirect: &redirect.Match{Target: "/blog/slug", Status: 301},
			Stages: []redirect.Stage{{Provider: "bare_slug_to_blog", Matched: true, Target: "/blog/slug", Status: 301}, {Provider: "custom"}}}},
	}}
	wantEsc(t, get(h, "/"), `<div class="hm-callout__body">`, pl.T(msgRedirExplainVerdictHome, i18n.A("path", "/")), `</div>`)
	wantEsc(t, get(h, "/blog"), `<div class="hm-callout__body">`, pl.T(msgRedirExplainVerdictArchive, i18n.A("path", "/blog"), i18n.A("name", "Blog")), `</div>`)
	body = get(h, "/slug")
	wantAt(t, body, `<th scope="row" class="hm-table__rowhead">`, "Bare post address to blog", `</th>`)
	if !strings.Contains(body, `<th scope="row" class="hm-table__rowhead">custom</th>`) {
		t.Error("an unknown provider name must stay as it is")
	}
	if want := pl.T(msgRedirProviderBareSlug); want == "Bare post address to blog" {
		t.Fatalf("pack did not translate the provider: %q", want)
	}
}

func TestRedirectExplainRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	g, _ := newRedirectRig(t)
	pseudoDefault(t, g)

	rec := g.do("GET", explainURL+"?path=nope", "owner-token", nil, nil)
	if rec.Code != 422 {
		t.Fatalf("bad path = %d", rec.Code)
	}
	wantEsc(t, rec.Body.String(), `<p class="hm-field__error" id="path-error">`, pl.T(msgRedirExplainBadPath), `</p>`)

	rec = g.do("GET", explainURL+"?path=nope", "owner-token", nil, map[string]string{"HX-Request": "true"})
	if rec.Code != 200 {
		t.Fatalf("htmx bad path = %d", rec.Code)
	}
	wantEsc(t, rec.Body.String(), `<p class="hm-callout__title">`, pl.T(msgRedirExplainBadPath), `</p>`)

	g.a.deps.Growth.Explain = explainFailing{err: errors.New("boom")}
	rec = g.do("GET", explainURL+"?path=/old", "owner-token", nil, nil)
	if rec.Code != 500 {
		t.Fatalf("explain failure = %d", rec.Code)
	}
	wantEsc(t, rec.Body.String(), `<p class="hm-field__error" id="path-error">`, pl.T(msgRedirExplainCheckFail), `</p>`)

	g.a.deps.Growth.Explain = nil
	rec = g.do("GET", explainURL+"?path=/old", "owner-token", nil, nil)
	wantEsc(t, rec.Body.String(), `<p class="hm-field__error" id="path-error">`, pl.T(msgRedirExplainUnavailable), `</p>`)
	wantAt(t, rec.Body.String(), "<title>", "Explain a URL", " · Hatamoto")
}
