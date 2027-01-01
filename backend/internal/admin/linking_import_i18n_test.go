package admin

import (
	"errors"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
)

func TestLinkingImportFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	const importURL = linkingURL + "/import"
	line := func(n string) i18n.Arg { return i18n.A("line", n) }

	g, lb, target := pseudoLinkRig(t)
	lb.add("seo", target, "manual")
	post := func(text string) string {
		rec := g.do("POST", importURL, "owner-token", url.Values{"rules": {text}}, nil)
		return rec.Body.String()
	}

	body := g.do("GET", importURL, "owner-token", nil, nil).Body.String()
	wantAt(t, body, "<title>", "Bulk import linking rules", " · Hatamoto</title>")
	wantAt(t, body, `<nav class="hm-tabs" aria-label="`, "Internal linking sections", `"`)
	wantAt(t, body, `<label class="hm-field__label" for="rules">`, "Rules", ` <span class="hm-field__req">`)
	wantAt(t, body, `<span class="hm-visually-hidden">(</span>`, "Required", `<span class="hm-visually-hidden">)</span>`)
	wantAt(t, body, `placeholder="`, "web design, services/web-design, 80", `"`)
	wantAt(t, body, `<p class="hm-field__help" id="rules-help">`, "One rule per line: phrase, page slug, priority (priority is optional, default 50). Lines starting with # are skipped.", `</p>`)
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Import rules", `</span></button>`)

	rec := g.do("POST", importURL, "owner-token", url.Values{"rules": {""}}, nil)
	if rec.Code != 422 {
		t.Fatalf("empty import = %d", rec.Code)
	}
	wantAt(t, rec.Body.String(), `<p class="hm-field__error" id="rules-error">`, "Enter at least one line.", `</p>`)
	rec = g.do("POST", importURL, "owner-token", url.Values{"rules": {strings.Repeat("a, services\n", 501)}}, nil)
	if rec.Code != 422 {
		t.Fatalf("501 lines = %d", rec.Code)
	}
	wantAt(t, rec.Body.String(), `<p class="hm-field__error" id="rules-error">`, "Import at most 500 rules at a time.", `</p>`)

	// One created, one duplicate, a missing page and a broken line.
	body = post("# phrase, slug, priority\nweb design, services, 70\nseo, services\nmissing, nothing-here\nbroken line\n\n")
	wantEsc(t, body, `<div class="hm-flash hm-flash--success" role="status">`, pl.Plural(msgLinkingImportCreatedDup, 1, i18n.A("dup", "1")), `</div>`)
	wantEsc(t, body, `<div class="hm-flash hm-flash--error" role="alert">`, pl.Plural("admin.linking.import_skipped", 2, i18n.A("lines", strings.Join([]string{
		pl.T(msgLinkingImportBadLine, line("5")), pl.T(msgLinkingImportNoPage, line("4"), i18n.A("slug", "nothing-here"))}, "; "))), `</div>`)

	// One skipped line reads the singular; two created without a duplicate, then one.
	body = post("broken line")
	wantEsc(t, body, `role="alert">`, pl.Plural("admin.linking.import_skipped", 1, i18n.A("lines", pl.T(msgLinkingImportBadLine, line("1")))), `</div>`)
	body = post(" , services")
	wantEsc(t, body, `role="alert">`, pl.Plural("admin.linking.import_skipped", 1, i18n.A("lines", pl.T(msgLinkingImportEmptyLine, line("1")))), `</div>`)
	body = post("x1, services\nx2, services")
	wantEsc(t, body, `role="status">`, pl.Plural(msgLinkingImportCreated, 2), `</div>`)
	body = post("x3, services")
	wantEsc(t, body, `role="status">`, pl.Plural(msgLinkingImportCreated, 1), `</div>`)
	if pl.Plural(msgLinkingImportCreated, 1) == pl.Plural(msgLinkingImportCreated, 2) {
		t.Error("the pseudo pack reads one and many alike")
	}

	lb.create = errors.New("boom")
	body = post("x4, services")
	wantEsc(t, body, `role="alert">`, pl.Plural("admin.linking.import_skipped", 1, i18n.A("lines", pl.T(msgLinkingImportCreateFail, line("1")))), `</div>`)
}
