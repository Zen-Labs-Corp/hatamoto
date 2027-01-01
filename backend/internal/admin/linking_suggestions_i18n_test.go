package admin

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	linkingv2 "hatamoto.dev/core/internal/linking/v2"
)

// linkingSuggestBroken is the fake linking store with error knobs for the
// suggestions page and the insert.
type linkingSuggestBroken struct {
	*fakeLinking
	suggest, insert error
}

func (f *linkingSuggestBroken) Suggest(ctx context.Context, id uuid.UUID) ([]linkingv2.Suggestion, error) {
	if f.suggest != nil {
		return nil, f.suggest
	}
	return f.fakeLinking.Suggest(ctx, id)
}

func (f *linkingSuggestBroken) Insert(ctx context.Context, source, target uuid.UUID, anchor string) (InsertOutcome, error) {
	if f.insert != nil {
		return InsertOutcome{}, f.insert
	}
	return f.fakeLinking.Insert(ctx, source, target, anchor)
}

func pseudoSuggestRig(t *testing.T) (*rig, *linkingSuggestBroken, uuid.UUID, uuid.UUID) {
	t.Helper()
	g, fl, target, source := newLinkRig(t)
	pseudoDefault(t, g)
	lb := &linkingSuggestBroken{fakeLinking: fl}
	g.a.deps.Growth.Linking = lb
	return g, lb, target, source
}

func TestLinkingSuggestionsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	suggestions := linkingURL + "/suggestions"

	g, lb, target, source := pseudoSuggestRig(t)
	lb.sugg = []linkingv2.Suggestion{
		{TargetEntityID: target, TargetName: "Services", AnchorPhrase: "our <services>", URL: "/services", Status: "insertable"},
		{TargetEntityID: target, TargetName: "Services", AnchorPhrase: "head", URL: "/services", Status: "skipped", SkipReason: "in_heading"},
		{TargetEntityID: target, TargetName: "Services", AnchorPhrase: "linked", URL: "/services", Status: "skipped", SkipReason: "already_linked"},
	}

	body := g.do("GET", suggestions+"?entity="+source.String()+"&entity_prev=Home+page", "owner-token", nil, nil).Body.String()
	wantAt(t, body, "<title>", "Link suggestions", " · Hatamoto</title>")
	wantAt(t, body, `<nav class="hm-tabs" aria-label="`, "Internal linking sections", `"`)
	wantAt(t, body, `for="entity">`, "Page", ` <span class="hm-field__req">`)
	wantAt(t, body, `<p class="hm-field__help" id="entity-help">`, "Choose the page to look at.", `</p>`)
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Find suggestions", `</span></button>`)
	home := i18n.A("page", "Home page")
	if want := `<h2 class="hm-card__title" id="sugg-title">` + escaped("Suggestions for {page}", home) + `</h2>`; !strings.Contains(body, want) {
		t.Errorf("missing the card title %q", want)
	}
	summary := escaped("{insertable} can be linked, {linked} already linked, {skipped} skipped. Inserting changes the page's saved content; edit the page to review it.",
		i18n.A("insertable", "1"), i18n.A("linked", "1"), i18n.A("skipped", "1"))
	if !strings.Contains(body, `<p class="hm-muted">`+summary+`</p>`) {
		t.Errorf("missing the summary %q", summary)
	}
	wantAt(t, body, `<figure class="hm-catbar" aria-label="`, "Suggestions by result", `"`)
	wantAt(t, body, `hm-viz--success" aria-hidden="true"></span>`, "Can be linked", ` <span class="hm-catbar__value">1</span>`)
	wantAt(t, body, `hm-viz--info" aria-hidden="true"></span>`, "Already linked", ` <span class="hm-catbar__value">1</span>`)
	wantAt(t, body, `hm-viz--neutral" aria-hidden="true"></span>`, "Skipped", ` <span class="hm-catbar__value">1</span>`)
	wantAt(t, body, `role="region" aria-label="`, "Link suggestions", `" tabindex="0">`)
	if want := `<caption class="hm-visually-hidden">` + escaped("Link suggestions for {page}", home) + `</caption>`; !strings.Contains(body, want) {
		t.Errorf("missing the caption %q", want)
	}
	for _, col := range []string{"Phrase", "Links to", "Result"} {
		wantAt(t, body, `<th scope="col">`, col, `</th>`)
	}
	wantAt(t, body, `<th scope="col"><span class="hm-visually-hidden">`, "Action", `</span></th>`)
	wantAt(t, body, `<td data-label="`, "Links to", `">Services`)
	wantAt(t, body, `<td data-label="`, "Result", `"><span class="hm-badge`)
	wantAt(t, body, `hm-badge--success"><span class="hm-badge__dot" aria-hidden="true"></span>`, "Can be linked", `</span>`)
	wantAt(t, body, `hm-badge--info"><span class="hm-badge__dot" aria-hidden="true"></span>`, "Already links to the target", `</span>`)
	wantAt(t, body, `</span> <span class="hm-muted">`, "The phrase only appears in headings", `</span>`)
	wantAt(t, body, `<span>`, "Insert link", `</span><span class="hm-visually-hidden"> `+escaped("for {phrase}", i18n.A("phrase", "our <services>"))+`</span>`)

	lb.sugg = nil
	body = g.do("GET", suggestions+"?entity="+source.String()+"&entity_prev=Home+page", "owner-token", nil, nil).Body.String()
	wantAt(t, body, `<p class="hm-empty__title">`, "No rule applies to this page", `</p>`)
	wantAt(t, body, `<p class="hm-muted">`, "Add rules on the Rules tab.", `</p>`)

	for _, c := range []struct {
		query string
		code  int
		text  string
	}{
		{"?entity=nonsense", 422, "Choose the page to find link suggestions for."},
		{"?entity=" + uuid.New().String(), 404, "That page does not exist."},
	} {
		rec := g.do("GET", suggestions+c.query, "owner-token", nil, nil)
		if rec.Code != c.code {
			t.Fatalf("%s = %d", c.query, rec.Code)
		}
		wantAt(t, rec.Body.String(), `role="alert">`, c.text, `</div>`)
	}
	lb.suggest = boom
	rec := g.do("GET", suggestions+"?entity="+source.String(), "owner-token", nil, nil)
	if rec.Code != 500 {
		t.Fatalf("Suggest failure = %d", rec.Code)
	}
	wantAt(t, rec.Body.String(), `role="alert">`, "Suggestions could not be computed. Try again in a moment.", `</div>`)
}

func TestLinkingInsertRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	boom := errors.New("boom")
	insert := linkingURL + "/suggestions/insert"

	g, lb, target, source := pseudoSuggestRig(t)
	good := url.Values{"source": {source.String()}, "target": {target.String()}, "anchor": {"our services"}, "label": {"Home page"}}

	rec := g.do("POST", insert, "owner-token", url.Values{"source": {source.String()}}, nil)
	if rec.Code != 400 {
		t.Fatalf("incomplete = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Bad request", "That suggestion is incomplete.")

	lb.insert = linkingv2.ErrSourceNotFound
	rec = g.do("POST", insert, "owner-token", good, nil)
	if rec.Code != 404 {
		t.Fatalf("source gone = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Page not found", "The page you were linking from no longer exists.")
	wantAt(t, rec.Body.String(), `<div class="hm-row"><a class="hm-btn hm-btn--primary" href="`+linkingURL+`/suggestions"><span>`, "Back to suggestions", `</span></a></div>`)

	lb.insert = boom
	rec = g.do("POST", insert, "owner-token", good, nil)
	if rec.Code != 500 {
		t.Fatalf("Insert failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The link could not be inserted.")
	lb.insert = nil

	rec = g.do("POST", insert, "owner-token", good, nil)
	if got := flashOfRedirect(t, g.a, rec); got != P("Link inserted. It is part of the page's saved content now.") {
		t.Errorf("inserted flash = %q", got)
	}

	// The pseudo pack only accents and pads, so it cannot tell pack text from
	// a case-folded copy; TestInsertReasonKeepsTextCase covers that.
	for code, id := range insertReasons {
		lb.inserted = []InsertOutcome{{SkipReason: code}}
		rec = g.do("POST", insert, "owner-token", good, nil)
		want := pl.T(msgLinkingNotInserted, i18n.A("reason", pl.T(id)))
		if got := flashOfRedirect(t, g.a, rec); got != want {
			t.Errorf("%s flash = %q, want %q", code, got, want)
		}
	}
	lb.inserted = []InsertOutcome{{SkipReason: "odd_code"}}
	rec = g.do("POST", insert, "owner-token", good, nil)
	if got, want := flashOfRedirect(t, g.a, rec), pl.T(msgLinkingNotInserted, i18n.A("reason", "odd code")); got != want {
		t.Errorf("unknown code flash = %q, want %q", got, want)
	}
}

func TestInsertReasonKeepsTextCase(t *testing.T) {
	t.Parallel()
	const text = "Die Überschrift enthält Nur GROSSE Wörter"
	l := i18n.NewResolver(i18n.Admin(), i18n.Overrides{"en": {msgLinkingReasonInHeading: text}}).For("en")

	if got := insertReason(l, "in_heading"); got != text {
		t.Errorf("translated reason = %q, want %q", got, text)
	}
	if got, want := insertReason(adminEnglish(), "Odd_Code"), "odd code"; got != want {
		t.Errorf("unknown code = %q, want %q", got, want)
	}
}

func TestInsertReasonsMatchSkipReasons(t *testing.T) {
	t.Parallel()
	en := adminEnglish()

	if len(insertReasons) != len(skipReasons) {
		t.Errorf("insertReasons has %d codes, skipReasons %d", len(insertReasons), len(skipReasons))
	}
	for code := range skipReasons {
		if _, ok := insertReasons[code]; !ok {
			t.Errorf("no insert reason for %q", code)
			continue
		}
		if got, want := insertReason(en, code), strings.ToLower(skipReason(en, code)); got != want {
			t.Errorf("insertReason(%q) = %q, want %q", code, got, want)
		}
	}
}
