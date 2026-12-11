package admin

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/changeset"
)

type decideCall struct {
	ID       int64
	Seqs     []int
	Decision string
}

type suggestCall struct {
	ID, Proposal int64
	Decision     string
}

// fakeReviewer is a ChangesetReviewer that answers from fields and records its calls.
type fakeReviewer struct {
	mu   sync.Mutex
	data ReviewData
	err  error // answered by every method when set

	decides  []decideCall
	pages    []int // the risky page asked for by each Review
	suggests []suggestCall
	// suggestErr, publishErr, discardErr, undoErr, undoPreviewErr override err for one method.
	suggestErr, publishErr, discardErr, undoErr error
	publishes, discards, undos                  int
	applied, dropped                            int
	history                                     []HistoryRow
	preview                                     UndoPreview
	restored, kept                              int
}

func (f *fakeReviewer) Review(_ context.Context, _ int64, page int) (ReviewData, error) {
	f.pages = append(f.pages, page)
	return f.data, f.err
}

func (f *fakeReviewer) Decide(_ context.Context, id int64, seqs []int, decision string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.decides = append(f.decides, decideCall{id, seqs, decision})
	return f.err
}

func (f *fakeReviewer) DecideSuggestion(_ context.Context, id, proposal int64, decision string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.suggests = append(f.suggests, suggestCall{id, proposal, decision})
	if f.suggestErr != nil {
		return f.suggestErr
	}
	return f.err
}

func (f *fakeReviewer) Publish(context.Context, int64) (int, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.publishes++
	if f.publishErr != nil {
		return 0, 0, f.publishErr
	}
	return f.applied, f.dropped, f.err
}

func (f *fakeReviewer) Discard(context.Context, int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.discards++
	if f.discardErr != nil {
		return f.discardErr
	}
	return f.err
}

func (f *fakeReviewer) History(_ context.Context, limit, offset int) ([]HistoryRow, error) {
	if offset >= len(f.history) {
		return nil, f.err
	}
	return f.history[offset:min(len(f.history), offset+limit)], f.err
}

func (f *fakeReviewer) UndoPreview(context.Context, int64) (UndoPreview, error) {
	return f.preview, f.err
}

func (f *fakeReviewer) Undo(context.Context, int64) (int, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.undos++
	if f.undoErr != nil {
		return 0, 0, f.undoErr
	}
	return f.restored, f.kept, f.err
}

// reviewData is a staged changeset with two suggestions, four risky items and a redirect group.
func reviewData() ReviewData {
	return ReviewData{
		ID: 42, Plugin: "hello", RunName: "WordPress Import", State: changeset.StateStaged, ExpiresAt: time.Now().Add(71*time.Hour - time.Minute),
		Items: 1861, Low: 1840, High: 5, Critical: 0, HighDecided: 1,
		Suggestions: []Suggestion{
			{ID: 7, Kind: "site_settings", Title: "Site title", Applicable: true, Fields: []SuggestionField{{Name: "Site title", Old: "Old name", New: "New name"}}},
			{ID: 8, Kind: "robots", Title: "Robots rules", Applicable: false, Fields: []SuggestionField{{Name: "Rules", Old: "", New: "Disallow: /"}}},
		},
		Risky: []ReviewItem{
			{Seq: 3, Kind: "entity", Op: "upsert", Label: "About us", Risk: "high", Reason: "link_query", Old: "?a=1", New: "?a=2"},
			{Seq: 4, Kind: "entity", Op: "upsert", Label: "Contact", Risk: "high", Reason: "hidden_char", Decision: "approved"},
		},
		RedirectGroup: &RedirectGroup{Count: 212, Seqs: []int{10, 11}},
		Kinds:         []KindRow{{Label: "Pages", New: 1200, Updated: 3}, {Label: "Media", New: 600}},
		Skipped:       []SkippedRow{{Label: "Pricing", Why: "You edited it after the import started"}, {Label: "Team", Why: "You edited it after the import started"}},
		PublishCount:  1858, Previewable: true,
	}
}

func newReviewRig(t *testing.T) (*rig, *fakeReviewer, *fakeChangesets) {
	t.Helper()
	g, cs, _ := newChangesetRig(t, "")
	fr := &fakeReviewer{data: reviewData()}
	g.a.deps.Growth.Reviewer = fr
	return g, fr, cs
}

func TestReviewPage(t *testing.T) {
	t.Parallel()

	g, fr, _ := newReviewRig(t)
	rec := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 {
		t.Fatalf("review: %d", rec.Code)
	}
	for _, want := range []string{
		"Changeset #42: WordPress Import", "Waiting for you", "1,861 changes", "2 suggestions", "5 risky",
		"2 skipped (you edited them)", "Deleted in 71 h if not decided", "Open preview",
		`action="/admin/plugins/hello/changesets/42/suggestions"`, `name="suggestion_7"`, `name="suggestion_8"`,
		`<code class="hm-valuediff"><del>Old name</del> <ins>New name</ins></code>`, "Each approval asks you to sign in again.", "Save suggestion decisions",
		`action="/admin/plugins/hello/changesets/42/decide"`, `name="item_3"`, `name="item_4"`, `name="group_redirects"`, "212 redirects", "All to pages in this changeset",
		"1 of 5 decided", "Remove it", "hidden character", "Ordinary changes", "Pages", "1,200", "Skipped", "Pricing", "hm-table--wrap",
		`class="hm-savebar"`, "4 risky items and 2 suggestions still need a decision.", "Publish 1,858 changes",
		`data-width="wide"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("review page lacks %q", want)
		}
	}
	// The page is one submit per form: the suggestions form never nests inside the decisions form.
	if strings.Count(body, "<form method=\"post\"") < 1 || strings.Index(body, `id="review-form"`) < strings.Index(body, `/changesets/42/suggestions"`) {
		t.Error("suggestions form comes first and is not nested in the decisions form")
	}
	// Discard comes before Publish in the savebar, and Publish is disabled while undecided.
	bar := body[strings.Index(body, `class="hm-savebar"`):]
	if d, p := strings.Index(bar, "Discard all"), strings.Index(bar, "Publish 1,858 changes"); d < 0 || p < d {
		t.Errorf("savebar order: Discard %d, Publish %d", d, p)
	}
	publish := regexp.MustCompile(`<button[^>]*formaction="[^"]*/publish"[^>]*>`).FindString(bar)
	if !strings.Contains(publish, " disabled") {
		t.Errorf("Publish must be disabled while decisions are missing: %s", publish)
	}
	// A saved decision is the pressed (checked) one.
	if !regexp.MustCompile(`name="item_4" value="approved" checked`).MatchString(body) || regexp.MustCompile(`name="item_3"[^>]* checked`).MatchString(body) {
		t.Error("only the stored decision is checked")
	}
	// The non-applicable suggestion offers only Reject, and says why.
	row := body[strings.Index(body, `name="suggestion_8"`)-300:]
	row = row[:strings.Index(row, "</tr>")]
	if strings.Contains(row, `value="approved"`) || !strings.Contains(row, `value="rejected"`) || !strings.Contains(row, "Cannot be applied in this release") {
		t.Errorf("non-applicable suggestion row: %s", row)
	}
	if !strings.Contains(body[strings.Index(body, `name="suggestion_7"`)-100:], `name="suggestion_7" value="approved"`) {
		t.Error("an applicable suggestion offers Approve")
	}
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}

	// Every risky item and suggestion decided: Publish is enabled.
	fr.data.CanPublish, fr.data.HighDecided = true, 5
	fr.data.Suggestions = nil
	body = g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil).Body.String()
	publish = regexp.MustCompile(`<button[^>]*formaction="[^"]*/publish"[^>]*>`).FindString(body)
	if publish == "" || strings.Contains(publish, "disabled") {
		t.Errorf("Publish must be enabled once decided: %q", publish)
	}
	if strings.Contains(body, "suggestions\"") && strings.Contains(body, "Site-wide suggestions") {
		t.Error("no suggestions, no suggestions card")
	}
}

func TestReviewPageClosedStates(t *testing.T) {
	t.Parallel()

	g, fr, cs := newReviewRig(t)
	for state, want := range map[string]string{
		changeset.StatePublished: "These changes are live.",
		changeset.StateDiscarded: "thrown away",
		changeset.StateReverted:  "undone",
	} {
		cs.h.State = state
		body := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil).Body.String()
		if !strings.Contains(body, want) || !strings.Contains(body, `href="/admin/settings/changes"`) || strings.Contains(body, "<form method=\"post\" action=\"/admin/plugins/hello/changesets") {
			t.Errorf("%s: want a read-only summary with %q", state, want)
		}
	}
	cs.h.State, cs.h.ExpiresAt = changeset.StateStaged, time.Now().Add(-time.Minute)
	body := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "expired") || strings.Contains(body, "review-form") {
		t.Error("an expired changeset shows the notice and no form")
	}
	fr.err = ErrReviewNotFound
	cs.h.ExpiresAt = time.Now().Add(time.Hour)
	if rec := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil); rec.Code != 404 {
		t.Errorf("reviewer says not found: %d", rec.Code)
	}
}

// A run that is still staging cannot be reviewed: the page is read-only and
// every action is refused.
func TestReviewPageWhileRunning(t *testing.T) {
	t.Parallel()

	g, fr, _ := newReviewRig(t)
	fr.err = ErrReviewRunning
	rec := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "has not finished") || strings.Contains(body, "hm-savebar") || strings.Contains(body, `name="item_`) {
		t.Errorf("running run: %d, want a read-only notice", rec.Code)
	}
	fr.publishErr, fr.suggestErr = ErrReviewRunning, ErrReviewRunning
	for _, path := range []string{"/publish", "/suggestions"} {
		grantSudo(g)
		if rec := g.do("POST", reviewBase+path, "owner-token", url.Values{"suggestion_7": {"approved"}}, nil); rec.Code != 409 {
			t.Errorf("%s while running: %d, want 409", path, rec.Code)
		}
	}
	fr.err = ErrReviewRunning
	if rec := g.do("POST", reviewBase+"/decide", "owner-token", url.Values{"item_3": {"approved"}}, nil); rec.Code != 409 {
		t.Errorf("decide while running: %d, want 409", rec.Code)
	}
}

// More risky rows than one page holds are reached with the pager, and saving on
// a later page stays on it.
func TestReviewPageRiskyPaging(t *testing.T) {
	t.Parallel()

	g, fr, _ := newReviewRig(t)
	fr.data.RiskyPage, fr.data.RiskyPerPage, fr.data.RiskyTotal = 1, 200, 450
	body := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "hm-pagination") || !strings.Contains(body, "page=3") || !strings.Contains(body, `name="group_redirects"`) {
		t.Error("450 risky rows page at 200, and the redirect group is on page 1")
	}
	fr.pages = nil
	fr.data.RiskyPage = 2
	body = g.do("GET", "/admin/plugins/hello/changesets/42?page=2", "owner-token", nil, nil).Body.String()
	if len(fr.pages) != 1 || fr.pages[0] != 2 {
		t.Errorf("pages asked for = %v, want [2]", fr.pages)
	}
	if strings.Contains(body, `name="group_redirects"`) || !strings.Contains(body, `action="/admin/plugins/hello/changesets/42/decide?page=2"`) {
		t.Error("page 2 has no redirect group and saves back to page 2")
	}
	rec := g.do("POST", reviewBase+"/decide?page=2", "owner-token", url.Values{"item_3": {"approved"}}, nil)
	if rec.Code != 303 || rec.Header().Get("Location") != reviewBase+"?page=2" {
		t.Errorf("decide on page 2: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	fr.data.RiskyTotal = 150
	fr.data.RiskyPage = 1
	if strings.Contains(g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil).Body.String(), "hm-pagination") {
		t.Error("one page needs no pager")
	}
}

// Without a reviewer the page keeps the plain item list, and nothing can be decided from it.
func TestReviewPageFallsBackWithoutReviewer(t *testing.T) {
	t.Parallel()

	g, _, _ := newChangesetRig(t, "")
	body := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil).Body.String()
	if !strings.Contains(body, "Changes in this changeset") || strings.Contains(body, "hm-savebar") {
		t.Error("fallback is the plain list")
	}
}

// A suggested edit has its own card with Accept and Decline, kept out of the
// risky table, and it counts in the note of what still needs a decision.
func TestReviewPageSuggestedEditsGolden(t *testing.T) {
	t.Parallel()

	g, fr, _ := newReviewRig(t)
	fr.data.ExpiresAt = time.Date(2099, 1, 2, 3, 4, 0, 0, time.UTC)
	fr.data.SuggestedEdits = []SuggestedEdit{{
		Seq: 9, Plugin: "hello", Entry: "Sample entry",
		Fields: []SuggestionField{{Name: "phone", Old: "", New: "555 0100"}, {Name: "website", Old: "example.org", New: "example.com"}},
	}}
	fr.data.SuggestedUndecided = 1
	rec := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("review: %d", rec.Code)
	}
	raw := rec.Body.String()
	for _, want := range []string{
		"Suggested edits", "Sample entry", "Suggested by hello", "2 fields", "1 suggested edit",
		`<code class="hm-valuediff"><del>(empty)</del> <ins>555 0100</ins></code>`,
		`name="item_9" value="approved"`, `name="item_9" value="dropped"`, "Accept", "Decline",
		"4 risky items, 2 suggestions and 1 suggested edit still need a decision.",
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("review page lacks %q", want)
		}
	}
	if i, r := strings.Index(raw, "Sample entry"), strings.Index(raw, `id="risky"`); i < 0 || r < 0 || i > r {
		t.Error("the suggested edit must be in its own card, before the risky table")
	}
	if strings.Count(raw, `id="review-form"`) != 1 || strings.Index(raw, `id="review-form"`) > strings.Index(raw, "Sample entry") {
		t.Error("the Accept and Decline choices belong in the decisions form")
	}
	// The hours left count down with the clock: pin the text, not the number.
	body := regexp.MustCompile(`Deleted in \d+ h`).ReplaceAllString(normalizePage(raw), "Deleted in N h")
	compareGolden(t, "pages/plugins-changeset-review.html", body)
	if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
		t.Errorf("a11y: %s", strings.Join(issues, "; "))
	}
}

// A changeset that holds only suggested edits has no risky card, so the
// Suggested edits card carries its own visible Save decisions button.
func TestReviewPageSuggestedEditsOnlyCanBeSaved(t *testing.T) {
	t.Parallel()

	g, fr, _ := newReviewRig(t)
	fr.data = ReviewData{
		ID: 42, Plugin: "hello", State: changeset.StateStaged, ExpiresAt: time.Now().Add(71 * time.Hour),
		SuggestedEdits:     []SuggestedEdit{{Seq: 9, Plugin: "hello", Entry: "Sample entry", Fields: []SuggestionField{{Name: "phone", New: "555 0100"}}}},
		SuggestedUndecided: 1, Previewable: true,
	}
	raw := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil).Body.String()
	from := strings.Index(raw, `id="suggested-edits"`)
	to := strings.Index(raw, `class="hm-savebar"`)
	if from < 0 || to < from {
		t.Fatal("suggested edits card or savebar missing")
	}
	foot := raw[from:to]
	if i := strings.Index(foot, "Sample entry"); i < 0 || !strings.Contains(foot[i:], "hm-card__foot") || !strings.Contains(foot[i:], "Save decisions") {
		t.Error("the suggested edits card needs its own visible Save decisions button")
	}
}

// "Suggested by" names the plugin by its own title, not by the title of the
// run that made the changeset.
func TestReviewPageSuggestedByPluginTitle(t *testing.T) {
	t.Parallel()

	g, fr, _ := newReviewRig(t)
	g.a.deps.Growth.Plugins = &fakePlugins{list: []PluginInfo{{
		Name: "hello", UI: &PluginUIInfo{Title: "Frames"}, Runs: []RunDecl{{Name: "import", Title: "Import"}},
	}}}
	fr.data.SuggestedEdits = []SuggestedEdit{{Seq: 9, Plugin: "hello", Entry: "Sample entry", Fields: []SuggestionField{{Name: "phone", New: "555 0100"}}}}
	fr.data.SuggestedUndecided = 1
	raw := g.do("GET", "/admin/plugins/hello/changesets/42", "owner-token", nil, nil).Body.String()
	if !strings.Contains(raw, "Suggested by Frames") || strings.Contains(raw, "Suggested by Import") {
		t.Error("the badge must name the plugin by its title")
	}
}

func TestUndecidedNote(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		risky, suggestions, edits int
		want                      string
	}{
		{0, 0, 0, "0 risky items and 0 suggestions still need a decision."},
		{4, 2, 0, "4 risky items and 2 suggestions still need a decision."},
		{0, 0, 1, "1 suggested edit still needs a decision."},
		{0, 0, 3, "3 suggested edits still need a decision."},
		{2, 0, 1, "2 risky items and 1 suggested edit still need a decision."},
		{4, 2, 1, "4 risky items, 2 suggestions and 1 suggested edit still need a decision."},
	} {
		if got := undecidedNote(c.risky, c.suggestions, c.edits); got != c.want {
			t.Errorf("undecidedNote(%d, %d, %d) = %q, want %q", c.risky, c.suggestions, c.edits, got, c.want)
		}
	}
}
