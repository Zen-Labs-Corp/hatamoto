package admin

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	linkingv2 "hatamoto.dev/core/internal/linking/v2"
)

// linkingBroken is the fake linking store with error knobs for the rule pages.
type linkingBroken struct {
	*fakeLinking
	get, update, del, delAll, delSrc, create, preview error
	result                                            *linkingv2.RulePreviewResult
}

func (f *linkingBroken) GetRule(ctx context.Context, id uuid.UUID) (*linkingv2.LinkRule, error) {
	if f.get != nil {
		return nil, f.get
	}
	return f.fakeLinking.GetRule(ctx, id)
}

func (f *linkingBroken) UpdateRule(ctx context.Context, id uuid.UUID, in *linkingv2.UpdateRuleInput) (*linkingv2.LinkRule, error) {
	if f.update != nil {
		return nil, f.update
	}
	return f.fakeLinking.UpdateRule(ctx, id, in)
}

func (f *linkingBroken) DeleteRules(ctx context.Context, ids []uuid.UUID) (int, error) {
	if f.del != nil {
		return 0, f.del
	}
	return f.fakeLinking.DeleteRules(ctx, ids)
}

func (f *linkingBroken) DeleteAllRules(ctx context.Context) (int, error) {
	if f.delAll != nil {
		return 0, f.delAll
	}
	return f.fakeLinking.DeleteAllRules(ctx)
}

func (f *linkingBroken) DeleteRulesBySource(ctx context.Context, src string) (int, error) {
	if f.delSrc != nil {
		return 0, f.delSrc
	}
	return f.fakeLinking.DeleteRulesBySource(ctx, src)
}

func (f *linkingBroken) CreateRule(ctx context.Context, in *linkingv2.CreateRuleInput) (*linkingv2.LinkRule, error) {
	if f.create != nil {
		return nil, f.create
	}
	return f.fakeLinking.CreateRule(ctx, in)
}

func (f *linkingBroken) PreviewRule(ctx context.Context, phrase string, target uuid.UUID) (linkingv2.RulePreviewResult, error) {
	if f.preview != nil {
		return linkingv2.RulePreviewResult{}, f.preview
	}
	if f.result != nil {
		return *f.result, nil
	}
	return f.fakeLinking.PreviewRule(ctx, phrase, target)
}

// pseudoLinkRig is the linking rig in the pseudo language over a store with error knobs.
func pseudoLinkRig(t *testing.T) (*rig, *linkingBroken, uuid.UUID) {
	t.Helper()
	g, fl, target, _ := newLinkRig(t)
	pseudoDefault(t, g)
	lb := &linkingBroken{fakeLinking: fl}
	g.a.deps.Growth.Linking = lb
	return g, lb, target
}

func TestLinkingRuleRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	boom := errors.New("boom")

	g, lb, target := pseudoLinkRig(t)
	rl := lb.add("a<b", target, "manual")
	ruleURL := linkingURL + "/rules/" + rl.ID.String()

	for _, path := range []string{"/rules/not-a-uuid", "/rules/" + uuid.New().String()} {
		rec := g.do("GET", linkingURL+path, "owner-token", nil, nil)
		if rec.Code != 404 {
			t.Fatalf("%s = %d", path, rec.Code)
		}
		body := rec.Body.String()
		wantErrorPage(t, body, "Rule not found", "That linking rule does not exist.")
		wantAt(t, body, `<div class="hm-row"><a class="hm-btn hm-btn--primary" href="`+linkingURL+`"><span>`, "Back to the rules", `</span></a></div>`)
	}

	lb.get = boom
	for _, req := range []struct{ method, path string }{{"GET", ""}, {"POST", "/toggle"}} {
		rec := g.do(req.method, ruleURL+req.path, "owner-token", url.Values{}, nil)
		if rec.Code != 500 {
			t.Fatalf("GetRule failure on %s = %d", req.path, rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", "The rule could not be loaded.")
	}
	lb.get = nil

	for _, want := range []string{"Rule turned off.", "Rule turned on."} {
		rec := g.do("POST", ruleURL+"/toggle", "owner-token", url.Values{}, nil)
		if got := flashOfRedirect(t, g.a, rec); got != P(want) {
			t.Errorf("toggle flash = %q, want %q", got, P(want))
		}
	}
	lb.update = boom
	rec := g.do("POST", ruleURL+"/toggle", "owner-token", url.Values{}, nil)
	if rec.Code != 500 {
		t.Fatalf("toggle failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The rule could not be changed.")
	lb.update = nil

	body := g.do("GET", ruleURL+"/delete", "owner-token", nil, nil).Body.String()
	title := pseudoL(t).T(msgLinkingDeleteRuleTitle, i18n.A("phrase", "a<b"))
	wantEsc(t, body, "<title>", title, " · Hatamoto</title>")
	wantEsc(t, body, `<div class="hm-pageheader__title"><h1>`, title, `</h1>`)
	wantAt(t, body, `<div class="hm-card__body"><p>`, "Links already in your content stay.", `</p></div>`)
	wantAt(t, body, `hm-btn hm-btn--danger"><span>`, "Delete rule", `</span></button>`)

	lb.del = boom
	rec = g.do("POST", ruleURL+"/delete", "owner-token", url.Values{}, nil)
	if rec.Code != 500 {
		t.Fatalf("delete failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The rule could not be deleted.")
	lb.del = nil
	rec = g.do("POST", ruleURL+"/delete", "owner-token", url.Values{}, nil)
	if got := flashOfRedirect(t, g.a, rec); got != P("Rule deleted.") {
		t.Errorf("delete flash = %q", got)
	}
}

func TestLinkingCleanupRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	boom := errors.New("boom")
	bulk, source, all := linkingURL+"/rules/bulk", linkingURL+"/rules/delete-source", linkingURL+"/rules/delete-all"

	g, lb, target := pseudoLinkRig(t)
	a, b := lb.add("a", target, "manual"), lb.add("b", target, "manual")

	rec := g.do("POST", bulk, "owner-token", url.Values{"action": {"delete"}}, nil)
	if got := flashOfRedirect(t, g.a, rec); got != P("Tick at least one rule first.") {
		t.Errorf("tick flash = %q", got)
	}
	rec = g.do("POST", bulk, "owner-token", url.Values{"action": {"nope"}, "id": {a.ID.String()}}, nil)
	if rec.Code != 400 {
		t.Fatalf("not a bulk action = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Bad request", "That is not a bulk action.")
	confirmed := url.Values{"action": {"delete"}, "confirm": {"1"}, "id": {a.ID.String(), b.ID.String()}}
	lb.del = boom
	rec = g.do("POST", bulk, "owner-token", confirmed, nil)
	if rec.Code != 500 {
		t.Fatalf("bulk failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The rules could not be deleted.")
	lb.del = nil
	rec = g.do("POST", bulk, "owner-token", confirmed, nil)
	if got := flashOfRedirect(t, g.a, rec); got != pl.Plural(msgLinkingRulesDeleted, 2) || got == pl.Plural(msgLinkingRulesDeleted, 1) {
		t.Errorf("bulk 2 flash = %q", got)
	}
	c := lb.add("c", target, "manual")
	rec = g.do("POST", bulk, "owner-token", url.Values{"action": {"delete"}, "confirm": {"1"}, "id": {c.ID.String()}}, nil)
	if got := flashOfRedirect(t, g.a, rec); got != pl.Plural(msgLinkingRulesDeleted, 1) {
		t.Errorf("bulk 1 flash = %q", got)
	}

	body := g.do("GET", all, "owner-token", nil, nil).Body.String()
	wantAt(t, body, "<title>", "Delete every linking rule?", " · Hatamoto</title>")
	wantAt(t, body, `<div class="hm-pageheader__title"><h1>`, "Delete every linking rule?", `</h1>`)
	wantAt(t, body, `<div class="hm-card__body"><p>`, "All rules are deleted, whatever their source. Links already in your content stay. This cannot be undone.", `</p></div>`)
	wantAt(t, body, `hm-btn hm-btn--danger"><span>`, "Delete all rules", `</span></button>`)
	lb.delAll = boom
	rec = g.do("POST", all, "owner-token", url.Values{}, nil)
	if rec.Code != 500 {
		t.Fatalf("delete-all failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The rules could not be deleted.")
	lb.delAll = nil
	lb.add("d", target, "manual")
	rec = g.do("POST", all, "owner-token", url.Values{}, nil)
	if got := flashOfRedirect(t, g.a, rec); got != pl.Plural(msgLinkingRulesDeleted, 1) {
		t.Errorf("delete-all 1 flash = %q", got)
	}
	lb.add("e", target, "manual")
	lb.add("f", target, "manual")
	rec = g.do("POST", all, "owner-token", url.Values{}, nil)
	if got := flashOfRedirect(t, g.a, rec); got != pl.Plural(msgLinkingRulesDeleted, 2) {
		t.Errorf("delete-all 2 flash = %q", got)
	}

	rec = g.do("POST", source, "owner-token", url.Values{"source": {"nope"}, "confirm": {"1"}}, nil)
	if got := flashOfRedirect(t, g.a, rec); got != P("Choose which source to delete.") {
		t.Errorf("choose-source flash = %q", got)
	}
	lb.add("g", target, "auto_tag")
	lb.add("h", target, "auto_tag")
	body = g.do("POST", source, "owner-token", url.Values{"source": {"auto_tag"}}, nil).Body.String()
	wantEsc(t, body, "<title>", pl.T(msgLinkingDeleteSourceTitle, i18n.A("source", P("Auto (tag)"))), " · Hatamoto</title>")
	wantEsc(t, body, `<div class="hm-pageheader__title"><h1>`, pl.T(msgLinkingDeleteSourceTitle, i18n.A("source", P("Auto (tag)"))), `</h1>`)
	wantAt(t, body, `<div class="hm-card__body"><p>`, "Links already in your content stay. This cannot be undone.", `</p></div>`)
	wantAt(t, body, `hm-btn hm-btn--danger"><span>`, "Delete these rules", `</span></button>`)
	lb.delSrc = boom
	rec = g.do("POST", source, "owner-token", url.Values{"source": {"auto_tag"}, "confirm": {"1"}}, nil)
	if rec.Code != 500 {
		t.Fatalf("delete-source failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The rules could not be deleted.")
	lb.delSrc = nil
	rec = g.do("POST", source, "owner-token", url.Values{"source": {"auto_tag"}, "confirm": {"1"}}, nil)
	if got := flashOfRedirect(t, g.a, rec); got != pl.Plural(msgLinkingRulesDeleted, 2) {
		t.Errorf("delete-source 2 flash = %q", got)
	}
	lb.add("i", target, "auto_city")
	rec = g.do("POST", source, "owner-token", url.Values{"source": {"auto_city"}, "confirm": {"1"}}, nil)
	if got := flashOfRedirect(t, g.a, rec); got != pl.Plural(msgLinkingRulesDeleted, 1) {
		t.Errorf("delete-source 1 flash = %q", got)
	}
}
