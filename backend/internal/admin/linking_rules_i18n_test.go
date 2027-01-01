package admin

import (
	"context"
	"errors"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	linkingv2 "hatamoto.dev/core/internal/linking/v2"
)

// linkingFailing is the fake linking store with an error knob for the rules list.
type linkingFailing struct {
	*fakeLinking
	list error
}

func (f *linkingFailing) ListRules(ctx context.Context, fl *linkingv2.RuleFilter) (*linkingv2.PaginatedRulesResult, error) {
	if f.list != nil {
		return nil, f.list
	}
	return f.fakeLinking.ListRules(ctx, fl)
}

const linkingURL = "/admin/settings/linking"

func TestLinkingRulesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	g, fl, target, _ := newLinkRig(t)
	pseudoDefault(t, g)
	anchor := "Anch"
	fl.add("alpha", target, "manual")
	fl.add("beta", target, "bulk_import").IsActive = false
	fl.add("gamma", target, "auto_city").AnchorText = &anchor
	body := g.do("GET", linkingURL, "owner-token", nil, nil).Body.String()

	wantAt(t, body, "<title>", "Internal linking", " · Hatamoto")
	wantAt(t, body, `<nav class="hm-tabs" aria-label="`, "Internal linking sections", `"`)
	wantAt(t, body, `href="`+linkingURL+`" aria-current="page">`, "Rules", `</a>`)
	wantAt(t, body, `href="`+linkingURL+`/suggestions">`, "Suggestions", `</a>`)
	wantAt(t, body, `href="`+linkingURL+`/equity">`, "Link equity", `</a>`)
	wantAt(t, body, `href="`+linkingURL+`/import">`, "Bulk import", `</a>`)
	wantAt(t, body, `</svg><span>`, "New rule", `</span></a>`)
	wantAt(t, body, `href="`+linkingURL+`/rules/delete-all">`, "Delete all rules", `</a>`)

	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Linking rules", `</caption>`)
	for _, col := range []string{"Links to", "Source", "State"} {
		wantAt(t, body, `<th scope="col">`, col, `</th>`)
	}
	wantAt(t, body, `sort=match_value">`, "Phrase", `<svg`)
	wantAt(t, body, `sort=priority">`, "Priority", `<svg`)
	wantAt(t, body, `sort=link_count">`, "Links to target", `<svg`)
	wantAt(t, body, `<label class="hm-visually-hidden" for="rules-q">`, "Search phrases and targets", `</label>`)
	wantAt(t, body, `for="rules-f0">`, "Source", `</label>`)
	wantAt(t, body, `for="rules-f1">`, "State", `</label>`)
	wantAt(t, body, `<option value="" selected>`, "All sources", `</option>`)
	for value, label := range map[string]string{"auto_city": "Auto (city)", "auto_partial": "Auto (partial)", "auto_sibling": "Auto (sibling)", "auto_tag": "Auto (tag)", "bulk_import": "Bulk import", "manual": "Manual"} {
		wantAt(t, body, `<option value="`+value+`">`, label, `</option>`)
	}
	wantAt(t, body, `<option value="" selected>`, "On and off", `</option>`)
	wantAt(t, body, `<option value="on">`, "On", `</option>`)
	wantAt(t, body, `<option value="off">`, "Off", `</option>`)

	wantAt(t, body, `data-label="`, "Source", `">`+P("Manual")+`</td>`)
	wantAt(t, body, `data-label="`+P("State")+`"><span class="hm-badge hm-badge--success"><span class="hm-badge__dot" aria-hidden="true"></span>`, "On", `</span>`)
	wantAt(t, body, `data-label="`+P("State")+`"><span class="hm-badge hm-badge--muted"><span class="hm-badge__dot" aria-hidden="true"></span>`, "Off", `</span>`)
	wantEsc(t, body, `">`, pl.T(msgLinkingPhraseAnchor, i18n.A("phrase", "gamma"), i18n.A("anchor", "Anch")), `</a></th>`)
	wantEsc(t, body, `aria-label="`, pl.T(msgLinkingPriorityBar, i18n.A("priority", "50")), `" focusable="false"`)
	wantEsc(t, body, `aria-label="`, pl.T(msgLinkingRowLabel, i18n.A("phrase", "alpha")), `"`)
	wantAt(t, body, `">`, "Edit", `</a>`)
	wantAt(t, body, `<button type="submit" role="menuitem">`, "Turn off", `</button>`)
	wantAt(t, body, `<button type="submit" role="menuitem">`, "Turn on", `</button>`)
	wantEsc(t, body, `data-hm-confirm="`, pl.T(msgLinkingDeleteConfirm, i18n.A("phrase", "alpha")), `" data-hm-confirm-label="`+P("Delete rule")+`"`)
	wantAt(t, body, `data-hm-danger>`, "Delete", `</a>`)
	wantAt(t, body, `<summary>`, "Clean up rules", `</summary>`)
	wantAt(t, body, `for="del-source">`, "Delete every rule from a source", `</label>`)
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--danger"><span>`, "Delete these rules", `</span></button>`)

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		g, _, _, _ := newLinkRig(t)
		pseudoDefault(t, g)
		body := g.do("GET", linkingURL+"?q=nope", "owner-token", nil, nil).Body.String()
		wantAt(t, body, `<p class="hm-empty__title">`, "No linking rules", `</p>`)
		wantAt(t, body, `<p class="hm-muted">`, "A rule names a phrase and the page it should link to. Suggestions then offer the link wherever the phrase appears.", `</p>`)
		wantAt(t, body, `<div class="hm-row"><a class="hm-btn hm-btn--primary" href="`+linkingURL+`/rules/new"><span>`, "New rule", `</span></a></div>`)
	})
}

func TestLinkingRulesRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	g, fl, _, _ := newLinkRig(t)
	pseudoDefault(t, g)
	ff := &linkingFailing{fakeLinking: fl, list: errors.New("boom")}
	g.a.deps.Growth.Linking = ff
	rec := g.do("GET", linkingURL, "owner-token", nil, nil)
	if rec.Code != 500 {
		t.Fatalf("list failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The rules could not be loaded.")
	ff.list = nil

	for _, page := range []struct{ path, tab string }{{"/suggestions", "Suggestions"}, {"/equity", "Link equity"}} {
		body := g.do("GET", linkingURL+page.path, "owner-token", nil, nil).Body.String()
		wantAt(t, body, `href="`+linkingURL+page.path+`" aria-current="page">`, page.tab, `</a>`)
		wantAt(t, body, `href="`+linkingURL+`">`, "Rules", `</a>`)
		wantAt(t, body, `/import">`, "Bulk import", `</a>`)
	}

	g.a.deps.Growth.Linking = nil
	rec = g.do("GET", linkingURL, "owner-token", nil, nil)
	if rec.Code != 503 {
		t.Fatalf("no store = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Not available", "Internal linking is not available on this server.")
}
