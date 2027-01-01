package admin

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n/i18ntest"
	linkingv2 "hatamoto.dev/core/internal/linking/v2"
)

// wantSummaryLink asserts the error summary entry of field id names its pack
// label and holds the pack message.
func wantSummaryLink(t *testing.T, body, id, label, message string) {
	t.Helper()
	open := `<li><a href="#` + id + `">`
	i := strings.Index(body, open)
	if i < 0 {
		t.Errorf("no summary entry for %q", id)
		return
	}
	entry := body[i+len(open) : i+strings.Index(body[i:], "</a>")]
	if !strings.Contains(entry, i18ntest.Pseudo(label)) || !strings.Contains(entry, i18ntest.Pseudo(message)) {
		t.Errorf("summary entry %q = %q, want label %q and message %q", id, entry, i18ntest.Pseudo(label), i18ntest.Pseudo(message))
	}
}

func TestLinkingRuleFormFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	boom := errors.New("boom")
	const rules = linkingURL + "/rules"

	g, lb, target := pseudoLinkRig(t)
	existing := lb.add("web", target, "manual")
	good := func(kv ...string) url.Values {
		f := url.Values{"phrase": {"web design"}, "target": {target.String()}, "target_prev": {"Services"}, "priority": {"80"}, "maxlinks": {"2"}, "active": {"1"}, "anchor": {"our web design"}}
		for i := 0; i < len(kv); i += 2 {
			f.Set(kv[i], kv[i+1])
		}
		return f
	}
	preview := func(f url.Values) url.Values { f.Set("_op", "preview"); return f }

	// The form chrome, on the new and the edit page.
	body := g.do("GET", rules+"/new", "owner-token", nil, nil).Body.String()
	wantAt(t, body, "<title>", "New linking rule", " · Hatamoto</title>")
	wantAt(t, body, `<div class="hm-pageheader__title"><h1>`, "New linking rule", `</h1>`)
	wantAt(t, body, `aria-hidden="true">`, "Save rule", `</button>`)
	for _, f := range []struct{ id, label, help string }{
		{"phrase", "Phrase", "The words to look for in your content, for example: web design."},
		{"target", "Links to", "The page the phrase links to."},
		{"anchor", "Link text (optional)", "Leave empty to use the phrase itself as the link text."},
		{"priority", "Priority (1 to 100)", "Higher priority rules are offered first."},
		{"maxlinks", "Links per page", "How many times a page may link this phrase."},
	} {
		wantAt(t, body, `<label class="hm-field__label" for="`+f.id+`">`, f.label, ``)
		wantAt(t, body, `<p class="hm-field__help" id="`+f.id+`-help">`, f.help, `</p>`)
	}
	wantAt(t, body, `<span class="hm-field__req"><span class="hm-visually-hidden">(</span>`, "Required", `<span class="hm-visually-hidden">)</span></span>`)
	wantAt(t, body, `id="active" name="active" value="1" checked><span>`, "Rule is on", `</span></label>`)
	wantAt(t, body, `<a class="hm-btn hm-btn--secondary" href="`+linkingURL+`"><span>`, "Cancel", `</span></a>`)
	wantAt(t, body, `name="_op" value="preview"><span>`, "Preview matches", `</span></button>`)
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Save rule", `</span></button>`)

	body = g.do("GET", rules+"/"+existing.ID.String(), "owner-token", nil, nil).Body.String()
	wantAt(t, body, "<title>", "Edit linking rule", " · Hatamoto</title>")
	wantAt(t, body, `<div class="hm-pageheader__title"><h1>`, "Edit linking rule", `</h1>`)

	// Every validation message, in its field and in the summary under its label.
	long := strings.Repeat("x", 201)
	for _, c := range []struct {
		name, field, label, msg string
		form                    url.Values
	}{
		{"phrase empty", "phrase", "Phrase", "Enter the phrase to link", good("phrase", "")},
		{"phrase long", "phrase", "Phrase", "Use at most 200 characters", good("phrase", long)},
		{"anchor long", "anchor", "Anchor text", "Use at most 200 characters", good("anchor", long)},
		{"no target", "target", "Links to", "Choose the page the phrase links to", good("target", "", "target_prev", "")},
		{"priority", "priority", "Priority", "Enter a number from 1 to 100", good("priority", "500")},
		{"links per page", "maxlinks", "Links per page", "Enter a number from 1 to 20", good("maxlinks", "0")},
		{"preview needs", "phrase", "Phrase", "Enter a phrase and choose a page to preview", preview(good("target", "", "target_prev", ""))},
		{"duplicate", "phrase", "Phrase", "A rule with this phrase already exists for this page", good("phrase", "web")},
	} {
		rec := g.do("POST", rules, "owner-token", c.form, nil)
		if rec.Code != 422 {
			t.Fatalf("%s = %d", c.name, rec.Code)
		}
		body := rec.Body.String()
		wantAt(t, body, `<p class="hm-field__error" id="`+c.field+`-error">`, c.msg, `</p>`)
		wantSummaryLink(t, body, c.field, c.label, c.msg)
	}
	lb.create = linkingv2.ErrMatchValueRequired
	rec := g.do("POST", rules, "owner-token", good(), nil)
	if rec.Code != 422 {
		t.Fatalf("store refusal = %d", rec.Code)
	}
	wantAt(t, rec.Body.String(), `<p class="hm-field__error" id="phrase-error">`, "Enter a phrase and choose a page", `</p>`)

	lb.create = boom
	rec = g.do("POST", rules, "owner-token", good(), nil)
	if rec.Code != 500 {
		t.Fatalf("save failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The rule could not be saved.")
	lb.create = nil
	lb.preview = boom
	rec = g.do("POST", rules, "owner-token", preview(good()), nil)
	if rec.Code != 500 {
		t.Fatalf("preview failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The preview could not be computed.")
	lb.preview = nil

	rec = g.do("POST", rules, "owner-token", good(), nil)
	if got := flashOfRedirect(t, g.a, rec); got != P("Linking rule created.") {
		t.Errorf("created flash = %q", got)
	}
	rec = g.do("POST", rules+"/"+existing.ID.String(), "owner-token", good("phrase", "web"), nil)
	if got := flashOfRedirect(t, g.a, rec); got != P("Linking rule saved.") {
		t.Errorf("saved flash = %q", got)
	}

	// The preview: three matches (the fake's fixed result), then one, then none.
	wantPreviewChrome := func(t *testing.T, body string) {
		t.Helper()
		wantAt(t, body, `<section id="preview" class="hm-stack" aria-label="`, "Preview", `"`)
		wantAt(t, body, `<h2 class="hm-card__title" id="preview-card-title">`, "Preview", `</h2>`)
		wantAt(t, body, `<dt class="hm-statcard__label">`, "Can be linked", `</dt>`)
		wantAt(t, body, `<dt class="hm-statcard__label">`, "Already link to the target", `</dt>`)
	}
	body = g.do("POST", rules, "owner-token", preview(good()), nil).Body.String()
	wantPreviewChrome(t, body)
	wantAt(t, body, `<dt class="hm-statcard__label">`, "Pages that mention it", `</dt>`)
	wantAt(t, body, `role="region" aria-label="`, "Pages that mention the phrase", `" tabindex="0">`)
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Pages that mention the phrase", `</caption>`)
	for _, col := range []string{"Page", "Type", "What would happen"} {
		wantAt(t, body, `<th scope="col">`, col, `</th>`)
	}
	wantAt(t, body, `<td data-label="`, "Type", `">post</td>`)
	wantAt(t, body, `<td data-label="`, "What would happen", `"><span class="hm-badge hm-badge--success"><span class="hm-badge__dot" aria-hidden="true"></span>`+P("Can be linked")+`</span></td>`)
	wantAt(t, body, `<span class="hm-badge hm-badge--info"><span class="hm-badge__dot" aria-hidden="true"></span>`, "Already links to the target", `</span>`)

	lb.result = &linkingv2.RulePreviewResult{MatchCount: 1, InsertableCount: 1, Matches: []linkingv2.RulePreviewMatch{{EntityName: "Solo", EntitySlug: "solo", SchemaSlug: "page", Status: "insertable"}}}
	body = g.do("POST", rules, "owner-token", preview(good()), nil).Body.String()
	wantAt(t, body, `<dt class="hm-statcard__label">`, "Page that mentions it", `</dt>`)
	if strings.Contains(body, P("Pages that mention it")) {
		t.Error("one match reads the plural label")
	}

	lb.result = &linkingv2.RulePreviewResult{MatchCount: 2, Matches: []linkingv2.RulePreviewMatch{
		{EntityName: "Head", EntitySlug: "head", SchemaSlug: "page", Status: "skipped", SkipReason: "in_heading"},
		{EntityName: "Odd", EntitySlug: "odd", SchemaSlug: "page", Status: "skipped", SkipReason: "odd_reason"},
	}}
	body = g.do("POST", rules, "owner-token", preview(good()), nil).Body.String()
	wantAt(t, body, `<span class="hm-badge hm-badge--neutral"><span class="hm-badge__dot" aria-hidden="true"></span>`, "Skipped", `</span> <span class="hm-muted">`+P("The phrase only appears in headings")+`</span>`)
	if !strings.Contains(body, `</span> <span class="hm-muted">odd reason</span>`) {
		t.Error("an unknown skip reason is data, not pack text")
	}

	lb.result = &linkingv2.RulePreviewResult{}
	body = g.do("POST", rules, "owner-token", preview(good()), nil).Body.String()
	wantAt(t, body, `<p class="hm-empty__title">`, "No page mentions this phrase", `</p>`)
}

func TestLinkStatusBadgeFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	for _, c := range []struct{ status, reason, label, kind string }{
		{"insertable", "", "Can be linked", "success"},
		{"already_linked", "", "Already links to the target", "info"},
		{"skipped", "already_linked", "Already links to the target", "info"},
		{"skipped", "in_code", "Skipped", "neutral"},
	} {
		if b := linkStatusBadge(pl, c.status, c.reason); b.Label != i18ntest.Pseudo(c.label) || b.Kind != c.kind {
			t.Errorf("badge(%s, %s) = %+v", c.status, c.reason, b)
		}
	}
	for reason, en := range map[string]string{
		"no_match": "The phrase does not appear in this content", "in_heading": "The phrase only appears in headings", "already_linked": "This content already links to the page",
		"in_code": "The phrase only appears in code", "in_link": "The phrase is already inside another link",
	} {
		if got := skipReason(pl, reason); got != i18ntest.Pseudo(en) {
			t.Errorf("skipReason(%s) = %q", reason, got)
		}
	}
	if got := skipReason(pl, "odd_reason"); got != "odd reason" {
		t.Errorf("unknown reason = %q, want data", got)
	}
}
