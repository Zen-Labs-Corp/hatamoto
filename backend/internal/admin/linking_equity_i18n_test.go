package admin

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	linkingv2 "hatamoto.dev/core/internal/linking/v2"
)

// linkingEquityBroken is the fake linking store with error knobs and report
// overrides for the link equity and inbound pages.
type linkingEquityBroken struct {
	*fakeLinking
	equity, inbound error
	report          *linkingv2.EquityReport
	rows            []linkingv2.EquityDetailRow
}

func (f *linkingEquityBroken) Equity(ctx context.Context) (*linkingv2.EquityReport, error) {
	if f.equity != nil {
		return nil, f.equity
	}
	if f.report != nil {
		return f.report, nil
	}
	return f.fakeLinking.Equity(ctx)
}

// Inbound returns rows when it is non-nil, so an empty slice is an override too.
func (f *linkingEquityBroken) Inbound(ctx context.Context, id uuid.UUID) ([]linkingv2.EquityDetailRow, error) {
	if f.inbound != nil {
		return nil, f.inbound
	}
	if f.rows != nil {
		return f.rows, nil
	}
	return f.fakeLinking.Inbound(ctx, id)
}

func pseudoEquityRig(t *testing.T) (*rig, *linkingEquityBroken, uuid.UUID) {
	t.Helper()
	g, fl, target, _ := newLinkRig(t)
	pseudoDefault(t, g)
	lb := &linkingEquityBroken{fakeLinking: fl}
	g.a.deps.Growth.Linking = lb
	return g, lb, target
}

func TestLinkingEquityFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	equity := linkingURL + "/equity"

	g, lb, _ := pseudoEquityRig(t)
	main := uuid.New()
	lb.report = &linkingv2.EquityReport{LinksTotal: 5, UniqueSources: 3, Targets: []linkingv2.EquityTargetRow{
		{TargetEntityID: uuid.New(), TargetName: "Solo", TargetSlug: "solo", TargetSchema: "page", InboundTotal: 1, InboundBySourceSchema: map[string]int{"post": 1}, Tier: "secondary"},
		{TargetEntityID: uuid.New(), TargetName: "Big", TargetSlug: "big", TargetSchema: "post", InboundTotal: 3, InboundBySourceSchema: map[string]int{"page": 3}, Tier: "cluster"},
		{TargetEntityID: main, TargetName: "Main", TargetSlug: "main", TargetSchema: "page", InboundTotal: 5, Tier: "primary"},
		{TargetEntityID: uuid.New(), TargetName: "Nobody", TargetSlug: "nobody", TargetSchema: "page"},
	}}

	body := g.do("GET", equity, "owner-token", nil, nil).Body.String()
	wantAt(t, body, "<title>", "Link equity", " · Hatamoto</title>")
	wantAt(t, body, `<nav class="hm-tabs" aria-label="`, "Internal linking sections", `"`)
	wantAt(t, body, `<dt class="hm-statcard__label">`, "Internal links", `</dt>`)
	wantAt(t, body, `<dt class="hm-statcard__label">`, "Pages with links", `</dt>`)
	wantAt(t, body, `id="equity-top-title">`, "Most linked pages", `</h2>`)
	wantAt(t, body, `<p class="hm-barlist__head" aria-hidden="true"><span>`, "Page", `</span><span>`+P("Links in")+`</span></p><ul class="hm-barlist__list" aria-label="`+P("Most linked pages")+`">`)
	wantAt(t, body, `id="equity-tiers-title">`, "Tier mix", `</h2>`)
	wantAt(t, body, `<figure class="hm-catbar" aria-label="`, "Pages by link equity tier", `"`)
	for _, seg := range []struct{ kind, label string }{{"info", "Primary"}, {"success", "Secondary"}, {"warning", "Cluster"}, {"neutral", "No tier"}} {
		wantAt(t, body, `hm-viz--`+seg.kind+`" aria-hidden="true"></span>`, seg.label, ` <span class="hm-catbar__value">1</span>`)
	}
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Pages and the links pointing at them", `</caption>`)
	wantAt(t, body, `<th scope="col" class="hm-col-title">`, "Page", `</th>`)
	wantAt(t, body, `</th><th scope="col">`, "Type", `</th>`)
	wantAt(t, body, `</th><th scope="col">`, "Tier", `</th>`)
	wantAt(t, body, `<th scope="col" class="hm-table__right">`, "Links in", `</th>`)
	wantAt(t, body, `</th><th scope="col">`, "Coming from", `</th>`)
	wantAt(t, body, `<label class="hm-visually-hidden" for="equity-q">`, "Search pages", `</label>`)
	wantAt(t, body, `<label class="hm-visually-hidden" for="equity-f0">`, "Tier", `</label>`)
	wantAt(t, body, `<label class="hm-visually-hidden" for="equity-f1">`, "Page type", `</label>`)
	wantAt(t, body, `<option value="" selected>`, "All tiers", `</option>`)
	wantAt(t, body, `<option value="" selected>`, "All types", `</option>`)
	for value, tier := range map[string]string{"primary": "Primary", "secondary": "Secondary", "cluster": "Cluster", "none": "No tier"} {
		wantEsc(t, body, `<option value="`+value+`">`, pl.T(msgLinkingTierCount, i18n.A("tier", P(tier)), i18n.A("n", "1")), `</option>`)
	}
	for _, badge := range []struct{ kind, label string }{{"info", "Primary"}, {"success", "Secondary"}, {"warning", "Cluster"}, {"neutral", "None"}} {
		wantAt(t, body, `hm-badge--`+badge.kind+`"><span class="hm-badge__dot" aria-hidden="true"></span>`, badge.label, `</span></td>`)
	}
	for n, label := range map[int]string{1: pl.Plural(msgLinkingLinksInBar, 1), 3: pl.Plural(msgLinkingLinksInBar, 3)} {
		if !strings.Contains(body, `role="img" aria-label="`+label+`" focusable`) {
			t.Errorf("missing the cell bar label %q for %d", label, n)
		}
	}
	if pl.Plural(msgLinkingLinksInBar, 1) == pl.Plural(msgLinkingLinksInBar, 3) {
		t.Error("one and many cell bar labels are the same text")
	}
	wantAt(t, body, `role="menuitem" href="`+equity+`/`+main.String()+`">`, "Inbound links", `</a>`)

	lb.report = nil
	rec := g.do("GET", equity+"?schema=post", "owner-token", nil, nil)
	wantAt(t, rec.Body.String(), `<p class="hm-empty__title">`, "No internal links yet", `</p>`)
	wantAt(t, rec.Body.String(), `<p class="hm-muted">`, "Links between your pages appear here after pages are saved.", `</p>`)

	lb.report = &linkingv2.EquityReport{Targets: []linkingv2.EquityTargetRow{{TargetEntityID: uuid.New(), TargetName: "Nobody", TargetSlug: "nobody", TargetSchema: "page"}}}
	wantAt(t, g.do("GET", equity, "owner-token", nil, nil).Body.String(), `<p class="hm-empty__title">`, "No page has links pointing at it yet.", `</p>`)
	lb.report = nil

	lb.equity = errors.New("boom")
	rec = g.do("GET", equity, "owner-token", nil, nil)
	if rec.Code != 500 {
		t.Fatalf("Equity failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The link equity report could not be computed.")
}

func TestLinkingInboundFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	equity := linkingURL + "/equity"
	services := i18n.A("page", "Services")

	g, lb, target := pseudoEquityRig(t)
	path := equity + "/" + target.String()
	lb.rows = []linkingv2.EquityDetailRow{
		{SourceName: "A", SourceSlug: "a", SourceSchema: "post", AnchorText: "x", Href: "/t"},
		{SourceName: "B", SourceSlug: "b", SourceSchema: "page", AnchorText: "y", Href: "/t"},
	}

	body := g.do("GET", path, "owner-token", nil, nil).Body.String()
	title := escaped("Links to {page}", services)
	for _, want := range []string{"<title>" + title + " · Hatamoto</title>", `<div class="hm-pageheader__title"><h1>` + title + `</h1>`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	wantAt(t, body, `<li><a href="`+equity+`">`, "Link equity", `</a></li>`)
	wantEsc(t, body, `<p class="hm-muted">`, pl.Plural("admin.linking.inbound_summary", 2, services), `</p>`)
	wantAt(t, body, `<a class="hm-btn hm-btn--secondary" href="`+equity+`"><span>`, "Back to link equity", `</span></a>`)
	caption := escaped("Links pointing at {page}", services)
	if !strings.Contains(body, `<caption class="hm-visually-hidden">`+caption+`</caption>`) {
		t.Errorf("missing the caption %q", caption)
	}
	for _, col := range []string{"From page", "Type", "Link text", "Link address"} {
		if !strings.Contains(body, ">"+P(col)+"</th>") {
			t.Errorf("missing the %q column head", col)
		}
	}

	lb.rows = lb.rows[:1]
	wantEsc(t, g.do("GET", path, "owner-token", nil, nil).Body.String(), `<p class="hm-muted">`, pl.Plural("admin.linking.inbound_summary", 1, services), `</p>`)
	if pl.Plural("admin.linking.inbound_summary", 1, services) == pl.Plural("admin.linking.inbound_summary", 2, services) {
		t.Error("one and many descriptions are the same text")
	}

	lb.rows = []linkingv2.EquityDetailRow{}
	wantAt(t, g.do("GET", path, "owner-token", nil, nil).Body.String(), `<p class="hm-empty__title">`, "No page links to this one yet.", `</p>`)

	for _, id := range []string{"not-a-uuid", uuid.New().String()} {
		rec := g.do("GET", equity+"/"+id, "owner-token", nil, nil)
		if rec.Code != 404 {
			t.Fatalf("%s = %d", id, rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Not found", "That page does not exist.")
		wantAt(t, rec.Body.String(), `<div class="hm-row"><a class="hm-btn hm-btn--primary" href="`+equity+`"><span>`, "Back to link equity", `</span></a></div>`)
	}

	lb.rows = nil
	lb.inbound = errors.New("boom")
	rec := g.do("GET", path, "owner-token", nil, nil)
	if rec.Code != 500 {
		t.Fatalf("Inbound failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The inbound links could not be loaded.")
}
