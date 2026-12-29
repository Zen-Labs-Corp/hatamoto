package admin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/seopanel"
	"hatamoto.dev/sdk"
)

// fakeDrafter is an AnswerDrafter with call counters.
type fakeDrafter struct {
	mu                          sync.Mutex
	plugin                      string
	n                           int
	open                        *AnswerOpenDraft
	openErr                     error
	rewrites                    []sdk.RewriteText
	rewriteErr, stageErr        error
	locked                      bool
	ungranted                   string // an installed provider without the grant
	stageDeadline               time.Time
	onRewrite                   func() // runs inside Rewrite, before it answers
	rewriteCtxErr, stageCtxErr  error
	inputs                      []sdk.AnswersRewriteValue
	staged                      []string // the staged bodies
	opens, rewriteCalls, stages int
}

func (f *fakeDrafter) Source() (string, int) { return f.plugin, f.n }

func (f *fakeDrafter) Ungranted() string { return f.ungranted }

func (f *fakeDrafter) OpenDraft(context.Context, string, uuid.UUID) (AnswerOpenDraft, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opens++
	if f.open == nil {
		return AnswerOpenDraft{}, false, f.openErr
	}
	return *f.open, true, f.openErr
}

func (f *fakeDrafter) Rewrite(ctx context.Context, _ string, in sdk.AnswersRewriteValue) ([]sdk.RewriteText, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onRewrite != nil {
		f.onRewrite()
	}
	f.rewriteCtxErr = ctx.Err()
	f.rewriteCalls++
	f.inputs = append(f.inputs, in)
	return f.rewrites, f.rewriteErr
}

func (f *fakeDrafter) StageDraft(ctx context.Context, _ string, _ *entity.Entity, _, body string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stages++
	f.stageDeadline, _ = ctx.Deadline()
	f.stageCtxErr = ctx.Err()
	f.staged = append(f.staged, body)
	return 7, f.stageErr
}

func (f *fakeDrafter) Begin(uuid.UUID) (func(), bool) { return func() {}, !f.locked }

func (f *fakeDrafter) calls() (rewrites, stages int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rewriteCalls, f.stages
}

// draftRig serves the default answer pages with d as the rewrite source and
// body as the content of the first page.
func draftRig(t *testing.T, d *fakeDrafter, body string) *rig {
	t.Helper()
	ents := seedAnswerEntities(t)
	raw, err := jsonx.Marshal(map[string]any{"content": body})
	if err != nil {
		t.Fatal(err)
	}
	ents.ents[answerIDs()[0]].Attributes = raw
	return newRig(t, func(dp *Deps) {
		dp.Growth.Agents, dp.Growth.Referrals = &fakeAgentStats{}, fakeReferrals{}
		dp.Content.Entities = ents
		if d != nil { // never a typed nil
			dp.Growth.AnswerDrafts = d
		}
	})
}

func TestAnswerDraftStates(t *testing.T) {
	t.Parallel()
	// One skipped sentence the body holds in one text node, one across a link.
	const mixed = answersBody + `<p>Many great <a href="/x">customers</a> love our very popular work.</p>`
	const hint = "Better wording needs a rewrite plugin. Install one under Plugins."
	get := func(g *rig, token string) string {
		t.Helper()
		rec := g.do("GET", answerPageURL(""), token, nil, nil)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		return cardOf(t, rec.Body.String(), "w-an-fix")
	}
	one := func() *fakeDrafter { return &fakeDrafter{plugin: "rw", n: 1} }

	t.Run("no-source", func(t *testing.T) {
		t.Parallel()
		for name, d := range map[string]*fakeDrafter{"nil": nil, "zero": {n: 0}} {
			card := get(draftRig(t, d, answersBody), "owner-token")
			if !strings.Contains(card, hint) || strings.Contains(card, "Make a draft") || !strings.Contains(card, "Edit this page") {
				t.Errorf("%s: card = %s", name, card)
			}
		}
	})

	t.Run("installed-not-granted", func(t *testing.T) {
		t.Parallel()
		card := get(draftRig(t, &fakeDrafter{ungranted: "rw"}, answersBody), "owner-token")
		if !strings.Contains(card, "“rw” can give better wording once it is allowed to. Turn on answers.rewrite on its Permissions tab under Plugins.") || strings.Contains(card, "Install one") || strings.Contains(card, ">Make a draft<") {
			t.Errorf("card = %s", card)
		}
	})

	t.Run("two-sources", func(t *testing.T) {
		t.Parallel()
		card := get(draftRig(t, &fakeDrafter{plugin: "rw", n: 2}, answersBody), "owner-token")
		if !strings.Contains(card, "More than one plugin offers better wording, so Make a draft is off.") || strings.Contains(card, ">Make a draft<") {
			t.Errorf("card = %s", card)
		}
	})

	t.Run("ready", func(t *testing.T) {
		t.Parallel()
		g := draftRig(t, one(), answersBody)
		page := g.do("GET", answerPageURL(""), "owner-token", nil, nil).Body.String()
		card := cardOf(t, page, "w-an-fix")
		qa := seopanel.PageQuotability(answersBody, "en")
		cands, _ := answerCandidates(qa, answersBody)
		if len(cands) != 1 {
			t.Fatalf("%d candidates, want 1", len(cands))
		}
		for _, want := range []string{
			"Make a draft sends the skipped sentence to “rw”. Nothing is published until you approve it.",
			"<span>Make a draft</span>", `type="submit"`,
		} {
			if !strings.Contains(card, want) {
				t.Errorf("card missing %q: %s", want, card)
			}
		}
		for _, want := range []string{
			`action="/admin/analytics/answers/draft"`, `name="page" value="` + answerIDs()[0].String() + `"`,
			`name="sum" value="` + candidateSum(cands) + `"`,
		} {
			if !strings.Contains(page, want) {
				t.Errorf("page missing %q", want)
			}
		}
		// the only primary, "Edit this page", comes last in the footer (UI-01)
		if i, j := strings.Index(card, "Edit this page"), strings.Index(card, "Make a draft</span>"); j < 0 || i < j || strings.Count(card, "hm-btn--primary") != 1 {
			t.Errorf("button order or variant wrong: %s", card)
		}
	})

	t.Run("some-placeable", func(t *testing.T) {
		t.Parallel()
		qa := seopanel.PageQuotability(mixed, "en")
		cands, skipped := answerCandidates(qa, mixed)
		if skipped != 2 || len(cands) != 1 {
			t.Fatalf("fixture: %d candidates of %d skipped, want 1 of 2", len(cands), skipped)
		}
		card := get(draftRig(t, one(), mixed), "owner-token")
		if want := "Make a draft sends 1 of the 2 skipped sentences to “rw”; the others cross a link or formatting, or appear more than once."; !strings.Contains(card, want) {
			t.Errorf("card = %s", card)
		}
	})

	t.Run("none-placeable", func(t *testing.T) {
		t.Parallel()
		const body = `<p>Our very <b>popular</b> company offers many great solutions.</p>`
		card := get(draftRig(t, one(), body), "owner-token")
		if !strings.Contains(card, "cannot be changed in place") || strings.Contains(card, ">Make a draft<") {
			t.Errorf("card = %s", card)
		}
	})

	t.Run("open", func(t *testing.T) {
		t.Parallel()
		d := one()
		d.open = &AnswerOpenDraft{ChangesetID: 42, ExpiresAt: time.Date(2027, 1, 5, 10, 30, 0, 0, time.UTC)}
		g := draftRig(t, d, answersBody)
		card := get(g, "owner-token")
		href := g.a.changesetURL("rw", 42, "")
		for _, want := range []string{`href="` + href + `"`, "Review the draft", "“rw” has a suggestion waiting for review on this page. It is deleted on 5 Jan 2027 10:30 if nobody decides."} {
			if !strings.Contains(card, want) {
				t.Errorf("missing %q in %s", want, card)
			}
		}
		if strings.Contains(card, ">Make a draft<") {
			t.Error("button shown with an open draft")
		}
	})

	t.Run("open-error", func(t *testing.T) {
		t.Parallel()
		d := one()
		d.openErr = errors.New("db down")
		card := get(draftRig(t, d, answersBody), "owner-token")
		if !strings.Contains(card, "The draft status could not be read.") || strings.Contains(card, ">Make a draft<") || strings.Contains(card, "db down") {
			t.Errorf("card = %s", card)
		}
	})

	t.Run("editor", func(t *testing.T) {
		t.Parallel()
		d := one()
		card := get(draftRig(t, d, answersBody), "editor-token")
		if strings.Contains(card, "Make a draft") || strings.Contains(card, hint) || !strings.Contains(card, "Edit this page") {
			t.Errorf("card = %s", card)
		}
		if d.opens != 0 {
			t.Error("the editor's view read the draft status")
		}
	})

	t.Run("blocks-and-english", func(t *testing.T) {
		t.Parallel()
		g := draftRig(t, one(), `{}`)
		ents := g.a.deps.Content.Entities.(*fakeEntities)
		ents.ents[answerIDs()[0]].Attributes = []byte(`{"page_doc":{"blocks":["x"]}}`)
		for name, path := range map[string]string{"blocks": answerPageURL(""), "english": "/admin/analytics/answers?page=" + answerIDs()[2].String()} {
			body := g.do("GET", path, "owner-token", nil, nil).Body.String()
			if strings.Contains(body, "Make a draft") || strings.Contains(body, hint) {
				t.Errorf("%s: draft UI shown", name)
			}
		}
	})

	t.Run("get-never-writes", func(t *testing.T) {
		t.Parallel()
		d := one()
		get(draftRig(t, d, answersBody), "owner-token")
		if r, s := d.calls(); r != 0 || s != 0 {
			t.Errorf("GET made %d Rewrite and %d StageDraft calls", r, s)
		}
	})
}

// draftPost presses "Make a draft" for the first answer page. sum "" posts the
// sum the page would show.
func draftPost(g *rig, token, sum string, page uuid.UUID) *httptest.ResponseRecorder {
	return g.do("POST", "/admin/analytics/answers/draft", token, url.Values{"page": {page.String()}, "sum": {sum}}, nil)
}

func currentSum(t *testing.T, body string) string {
	t.Helper()
	qa := seopanel.PageQuotability(body, "en")
	c, _ := answerCandidates(qa, body)
	return candidateSum(c)
}

func draftAudit(g *rig) *[]AuditEvent {
	events := new([]AuditEvent)
	g.a.deps.Audit = func(_ context.Context, e AuditEvent) { *events = append(*events, e) }
	return events
}

func TestAnswerDraftNoSource(t *testing.T) {
	t.Parallel()
	const want = "No rewrite plugin is installed. No draft was made."
	for name, d := range map[string]*fakeDrafter{"nil": nil, "zero": {n: 0}, "two": {plugin: "rw", n: 2}} {
		g := draftRig(t, d, answersBody)
		rec := draftPost(g, "owner-token", currentSum(t, answersBody), answerIDs()[0])
		if rec.Code != 303 {
			t.Errorf("%s: status %d", name, rec.Code)
		}
		if f := updateFlash(t, rec); f.Message != want || f.Kind != "error" {
			t.Errorf("%s: flash = %+v", name, f)
		}
		if d != nil {
			if r, s := d.calls(); r != 0 || s != 0 {
				t.Errorf("%s: %d Rewrite and %d StageDraft calls", name, r, s)
			}
		}
	}
}

func TestAnswerDraftPost(t *testing.T) {
	t.Parallel()
	sum := currentSum(t, answersBody)
	const sentence = "We are a very popular company that offers many great solutions."
	rw := func(text string) []sdk.RewriteText { return []sdk.RewriteText{{ID: "s1", Text: text}} }
	one := func() *fakeDrafter {
		return &fakeDrafter{plugin: "rw", n: 1, rewrites: rw("We serve 40 firms <b>well</b> & fast.")}
	}

	t.Run("success", func(t *testing.T) {
		t.Parallel()
		d := one()
		g := draftRig(t, d, answersBody)
		events := draftAudit(g)
		rec := draftPost(g, "owner-token", sum, answerIDs()[0])
		if rec.Code != 303 || rec.Header().Get("Location") != "/admin/analytics/answers?page="+answerIDs()[0].String() {
			t.Fatalf("status %d, location %q", rec.Code, rec.Header().Get("Location"))
		}
		if f := updateFlash(t, rec); f.Kind != "success" || f.Message != "Draft ready: 1 of 1 skipped sentences rewritten, 0 left as it was." {
			t.Errorf("flash = %+v", f)
		}
		if len(d.staged) != 1 || !strings.Contains(d.staged[0], "We serve 40 firms &lt;b&gt;well&lt;/b&gt; &amp; fast.") || strings.Contains(d.staged[0], sentence) {
			t.Errorf("staged = %q", d.staged)
		}
		if len(d.inputs) != 1 || len(d.inputs[0].Sentences) != 1 || d.inputs[0].Sentences[0].Text != sentence || d.inputs[0].Locale != "en" {
			t.Errorf("sent = %+v", d.inputs)
		}
		if len(*events) != 1 || (*events)[0].Action != "answers.draft" || (*events)[0].Detail["result"] != "staged" || (*events)[0].Detail["applied"] != 1 || (*events)[0].Detail["plugin"] != "rw" {
			t.Errorf("audit = %+v", *events)
		}
	})

	t.Run("sentinels", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			err         error
			word, flash string
		}{
			{ErrAnswerRewriteFailed, "failed", "The rewrite plugin did not answer. No draft was made."},
			{ErrAnswerRewriteTimeout, "timeout", "The rewrite plugin did not answer in time. No draft was made."},
			{ErrAnswerRewriteBusy, "busy", "The rewrite plugin is busy. Try again in a moment. No draft was made."},
			{ErrAnswerRewritePaused, "paused", "The rewrite plugin is paused after repeated failures. Try again in a minute. No draft was made."},
			{errors.New("anything else"), "failed", "The rewrite plugin did not answer. No draft was made."},
		} {
			d := one()
			d.rewriteErr = tc.err
			g := draftRig(t, d, answersBody)
			events := draftAudit(g)
			rec := draftPost(g, "owner-token", sum, answerIDs()[0])
			if f := updateFlash(t, rec); f.Message != tc.flash {
				t.Errorf("%v: flash = %q", tc.err, f.Message)
			}
			if _, s := d.calls(); s != 0 || len(*events) != 1 || (*events)[0].Detail["result"] != tc.word {
				t.Errorf("%v: %d stages, audit %+v", tc.err, s, *events)
			}
		}
		for _, tc := range []struct {
			err         error
			word, flash string
		}{
			{ErrAnswerDraftOpen, "open", "“rw” already has a suggestion waiting for review on this page. No draft was made."},
			{ErrAnswerDraftOwn, "own", "“rw” made this page, so it does not suggest edits to it. No draft was made."},
			{errors.New("db down"), "stage-failed", "The rewrite plugin answered, but the draft could not be saved. No draft was made."},
		} {
			d := one()
			d.stageErr = tc.err
			g := draftRig(t, d, answersBody)
			events := draftAudit(g)
			rec := draftPost(g, "owner-token", sum, answerIDs()[0])
			if f := updateFlash(t, rec); f.Message != tc.flash {
				t.Errorf("stage %v: flash = %q", tc.err, f.Message)
			}
			if len(*events) != 1 || (*events)[0].Detail["result"] != tc.word {
				t.Errorf("stage %v: audit %+v", tc.err, *events)
			}
		}
	})

	t.Run("staging failure is logged and has its own budget", func(t *testing.T) {
		t.Parallel()
		d := one()
		d.stageErr = errors.New("db down")
		g := draftRig(t, d, answersBody)
		var logs bytes.Buffer
		g.a.deps.Logger = slog.New(slog.NewTextHandler(&logs, nil))
		draftPost(g, "owner-token", sum, answerIDs()[0])
		if out := logs.String(); !strings.Contains(out, "answers: draft staging failed") || !strings.Contains(out, "db down") {
			t.Errorf("log = %q", out)
		}
		if left := time.Until(d.stageDeadline); left <= 0 || left > answerStageBudget {
			t.Errorf("staging deadline in %v, want within %v", left, answerStageBudget)
		}
	})

	t.Run("a press finishes when the browser leaves", func(t *testing.T) {
		t.Parallel()
		d := one()
		reqCtx, leave := context.WithCancel(context.Background())
		defer leave()
		d.onRewrite = leave // the browser goes away during the plugin call
		g := draftRig(t, d, answersBody)
		req := httptest.NewRequest("POST", "/admin/analytics/answers/draft", strings.NewReader(url.Values{"page": {answerIDs()[0].String()}, "sum": {sum}}.Encode())).WithContext(reqCtx)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
		g.addFetchMeta(req, "owner-token", nil)
		g.h.ServeHTTP(httptest.NewRecorder(), req)
		if d.rewriteCtxErr != nil || d.stageCtxErr != nil {
			t.Errorf("rewrite ctx %v, stage ctx %v: want both alive", d.rewriteCtxErr, d.stageCtxErr)
		}
		if _, s := d.calls(); s != 1 {
			t.Errorf("%d stages, want 1", s)
		}
	})

	t.Run("an edit during the plugin call stops the draft", func(t *testing.T) {
		t.Parallel()
		d := one()
		g := draftRig(t, d, answersBody)
		ents := g.a.deps.Content.Entities.(*fakeEntities)
		d.onRewrite = func() { // an editor saves while the plugin works
			raw, err := jsonx.Marshal(map[string]any{"content": answersBody + "<p>Added later.</p>"})
			if err != nil {
				t.Error(err)
			}
			ents.mu.Lock()
			ents.ents[answerIDs()[0]].Attributes = raw
			ents.mu.Unlock()
		}
		events := draftAudit(g)
		rec := draftPost(g, "owner-token", sum, answerIDs()[0])
		if f := updateFlash(t, rec); f.Kind != "error" || !strings.HasPrefix(f.Message, "The page changed since you opened it.") {
			t.Errorf("flash = %+v", f)
		}
		if _, s := d.calls(); s != 0 || len(*events) != 1 || (*events)[0].Detail["result"] != "changed" {
			t.Errorf("%d stages, audit %+v", s, *events)
		}
	})

	t.Run("error text never shown", func(t *testing.T) {
		t.Parallel()
		d := one()
		d.rewriteErr = fmt.Errorf("provider said: cannot improve %q", sentence)
		g := draftRig(t, d, answersBody)
		events := draftAudit(g)
		rec := draftPost(g, "owner-token", sum, answerIDs()[0])
		if f := updateFlash(t, rec); strings.Contains(f.Message, "cannot improve") || strings.Contains(f.Message, "popular") {
			t.Errorf("flash leaks the error: %q", f.Message)
		}
		if raw := fmt.Sprint(*events); strings.Contains(raw, "cannot improve") || strings.Contains(raw, "popular") {
			t.Errorf("audit leaks the error: %s", raw)
		}
	})

	t.Run("open", func(t *testing.T) {
		t.Parallel()
		d := one()
		d.open = &AnswerOpenDraft{ChangesetID: 3, ExpiresAt: time.Now()}
		g := draftRig(t, d, answersBody)
		rec := draftPost(g, "owner-token", sum, answerIDs()[0])
		if f := updateFlash(t, rec); !strings.HasPrefix(f.Message, "“rw” already has a suggestion waiting for review on this page.") {
			t.Errorf("flash = %q", f.Message)
		}
		if r, s := d.calls(); r != 0 || s != 0 {
			t.Errorf("%d Rewrite and %d StageDraft calls", r, s)
		}
	})

	t.Run("lock", func(t *testing.T) {
		t.Parallel()
		d := one()
		d.locked = true
		g := draftRig(t, d, answersBody)
		rec := draftPost(g, "owner-token", sum, answerIDs()[0])
		if f := updateFlash(t, rec); f.Message != "A draft is being made for this page. Wait for it to finish." {
			t.Errorf("flash = %q", f.Message)
		}
		if r, s := d.calls(); r != 0 || s != 0 {
			t.Errorf("%d Rewrite and %d StageDraft calls", r, s)
		}
	})

	t.Run("wrong sum", func(t *testing.T) {
		t.Parallel()
		d := one()
		g := draftRig(t, d, answersBody)
		rec := draftPost(g, "owner-token", "0000000000000000", answerIDs()[0])
		if f := updateFlash(t, rec); f.Message != "The page changed since you opened it. Check the sentences and press again." {
			t.Errorf("flash = %q", f.Message)
		}
		if r, s := d.calls(); r != 0 || s != 0 {
			t.Errorf("%d Rewrite and %d StageDraft calls", r, s)
		}
	})

	t.Run("none placed", func(t *testing.T) {
		t.Parallel()
		for name, texts := range map[string][]sdk.RewriteText{
			"unknown id": {{ID: "s99", Text: "Something else."}},
			"unchanged":  rw(sentence),
			"empty":      nil,
		} {
			d := one()
			d.rewrites = texts
			g := draftRig(t, d, answersBody)
			rec := draftPost(g, "owner-token", sum, answerIDs()[0])
			if f := updateFlash(t, rec); f.Message != "The rewrite plugin answered, but none of its rewrites could be placed. No draft was made." {
				t.Errorf("%s: flash = %q", name, f.Message)
			}
			if _, s := d.calls(); s != 0 {
				t.Errorf("%s: staged", name)
			}
		}
	})

	t.Run("first rewrite per id wins", func(t *testing.T) {
		t.Parallel()
		d := one()
		d.rewrites = []sdk.RewriteText{{ID: "s1", Text: "First answer."}, {ID: "s1", Text: "Second answer."}}
		g := draftRig(t, d, answersBody)
		draftPost(g, "owner-token", sum, answerIDs()[0])
		if len(d.staged) != 1 || !strings.Contains(d.staged[0], "First answer.") || strings.Contains(d.staged[0], "Second") {
			t.Errorf("staged = %q", d.staged)
		}
	})

	t.Run("editor", func(t *testing.T) {
		t.Parallel()
		d := one()
		g := draftRig(t, d, answersBody)
		if rec := draftPost(g, "editor-token", sum, answerIDs()[0]); rec.Code != 403 {
			t.Errorf("status %d, want 403", rec.Code)
		}
		if d.opens != 0 {
			t.Error("a forbidden press reached the drafter")
		}
		if r, s := d.calls(); r != 0 || s != 0 {
			t.Errorf("%d Rewrite and %d StageDraft calls", r, s)
		}
	})

	t.Run("unreadable page", func(t *testing.T) {
		t.Parallel()
		d := one()
		g := draftRig(t, d, answersBody)
		for name, id := range map[string]uuid.UUID{"unknown": uuid.New(), "malformed": uuid.Nil} {
			if rec := draftPost(g, "owner-token", sum, id); rec.Code != 404 {
				t.Errorf("%s: status %d, want 404", name, rec.Code)
			}
		}
		if r, s := d.calls(); r != 0 || s != 0 {
			t.Errorf("%d Rewrite and %d StageDraft calls", r, s)
		}
	})

	t.Run("csrf", func(t *testing.T) {
		t.Parallel()
		d := one()
		g := draftRig(t, d, answersBody)
		form := url.Values{"page": {answerIDs()[0].String()}, "sum": {sum}}
		if rec := g.do("POST", "/admin/analytics/answers/draft", "owner-token", form, map[string]string{"X-CSRF-Token": ""}); rec.Code != 403 {
			t.Errorf("no CSRF = %d, want 403", rec.Code)
		}
		if r, s := d.calls(); r != 0 || s != 0 {
			t.Errorf("%d Rewrite and %d StageDraft calls", r, s)
		}
	})
}
