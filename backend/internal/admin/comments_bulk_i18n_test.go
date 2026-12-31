package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// commentsBulkStopSvc changes one row, then fails.
type commentsBulkStopSvc struct{ *fakeComments }

func (commentsBulkStopSvc) Approve(context.Context, []string, string) (int, error) {
	return 1, errors.New("boom")
}
func (commentsBulkStopSvc) MarkSpam(context.Context, []string, SpamTeach, string) (int, error) {
	return 1, errors.New("boom")
}
func (commentsBulkStopSvc) Trash(context.Context, []string, string) (int, error) {
	return 1, errors.New("boom")
}
func (commentsBulkStopSvc) Delete(context.Context, []string, string) (int, error) {
	return 1, errors.New("boom")
}

func bulkTestIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1)
	}
	return out
}

func TestCommentsBulkFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	post := func(svc CommentsService, pseudo bool, form url.Values) (*httptest.ResponseRecorder, *perfRig) {
		p := newCommentsRig(t, &fakeComments{})
		p.a.deps.Comments = svc
		if pseudo {
			pseudoDefault(t, p.rig)
		}
		return p.do("POST", "/admin/comments/bulk", "owner-token", form, nil), p
	}
	flash := func(svc CommentsService, pseudo bool, form url.Values) string {
		rec, p := post(svc, pseudo, form)
		if rec.Code != 303 {
			t.Fatalf("bulk = %d", rec.Code)
		}
		return flashOfRedirect(t, p.a, rec)
	}
	form := func(act string, n int) url.Values {
		v := url.Values{"action": {act}, "id": bulkTestIDs(n)}
		if act == "delete" {
			v.Set("confirmed", "1")
		}
		return v
	}
	verbs := map[string]struct {
		texts modBulkTexts
		en    string // the verb in today's English sentences
	}{
		"approve": {modBulkTexts{msgCommentsBulkApproved, msgCommentsBulkApprovedStopped, msgCommentsBulkApprovedNone}, "approved"},
		"spam":    {modBulkTexts{msgCommentsBulkSpammed, msgCommentsBulkSpammedStopped, msgCommentsBulkSpammedNone}, "marked as spam"},
		"trash":   {modBulkTexts{msgCommentsBulkTrashed, msgCommentsBulkTrashedStopped, msgCommentsBulkTrashedNone}, "moved to trash"},
		"delete":  {modBulkTexts{msgCommentsBulkDeleted, msgCommentsBulkDeletedStopped, msgCommentsBulkDeletedNone}, "deleted"},
	}
	for act, v := range verbs {
		t.Run(act, func(t *testing.T) {
			t.Parallel()
			skipTail := pl.Plural(msgCommentsBulkSkipped, 1)
			for _, c := range []struct {
				name  string
				svc   func() CommentsService
				ids   int
				en    string
				pseud string
			}{
				{"done", func() CommentsService { return &fakeComments{} }, 2,
					fmt.Sprintf("2 comments %s.", v.en), pl.Plural(v.texts.done, 2)},
				{"done one", func() CommentsService { return &fakeComments{} }, 1,
					fmt.Sprintf("1 comment %s.", v.en), pl.Plural(v.texts.done, 1)},
				{"partial", func() CommentsService { return &fakeComments{skip: 1} }, 2,
					fmt.Sprintf("1 comment %s. 1 skipped (already in that state or gone).", v.en), pl.Plural(v.texts.done, 1) + " " + skipTail},
				{"none", func() CommentsService { return &fakeComments{skip: 2} }, 2,
					fmt.Sprintf("Nothing changed: the selected comments cannot be %s.", v.en), pl.Plural(v.texts.none, 2)},
				{"none one", func() CommentsService { return &fakeComments{skip: 1} }, 1,
					fmt.Sprintf("Nothing changed: the selected comment cannot be %s.", v.en), pl.Plural(v.texts.none, 1)},
				{"stopped", func() CommentsService { return commentsBulkStopSvc{&fakeComments{}} }, 2,
					fmt.Sprintf("1 of 2 comments %s, then it stopped. Try again.", v.en),
					pl.Plural(v.texts.stopped, 2, i18n.A("n", "1"), i18n.A("total", "2"))},
				{"stopped one", func() CommentsService { return commentsBulkStopSvc{&fakeComments{}} }, 1,
					fmt.Sprintf("1 of 1 comment %s, then it stopped. Try again.", v.en),
					pl.Plural(v.texts.stopped, 1, i18n.A("n", "1"), i18n.A("total", "1"))},
			} {
				if got := flash(c.svc(), false, form(act, c.ids)); got != c.en {
					t.Errorf("%s English flash = %q, want %q", c.name, got, c.en)
				}
				if got := flash(c.svc(), true, form(act, c.ids)); got != c.pseud || got == c.en {
					t.Errorf("%s pseudo flash = %q, want %q", c.name, got, c.pseud)
				}
			}
		})
	}

	t.Run("guards", func(t *testing.T) {
		t.Parallel()
		none := url.Values{"action": {"approve"}}
		if got, want := flash(&fakeComments{}, true, none), pl.T(msgCommentsBulkNone); got != want || got != P("Select at least one comment.") {
			t.Errorf("none flash = %q, want %q", got, want)
		}
		if got := flash(&fakeComments{}, false, none); got != "Select at least one comment." {
			t.Errorf("English none flash = %q", got)
		}
		many := url.Values{"action": {"approve"}, "id": bulkTestIDs(101)}
		if got, want := flash(&fakeComments{}, true, many), pl.Plural(msgCommentsBulkMax, 100); got != want || !strings.Contains(got, "100") {
			t.Errorf("max flash = %q, want %q", got, want)
		}
		if got := flash(&fakeComments{}, false, many); got != "Select at most 100 comments." {
			t.Errorf("English max flash = %q", got)
		}
	})

	t.Run("confirm page", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct {
			ids               int
			title, msg, label string
		}{
			{2, "Delete 2 comments?", "Delete 2 comments and their replies for good? This cannot be undone.", "Delete 2 comments"},
			{1, "Delete 1 comment?", "Delete 1 comment and their replies for good? This cannot be undone.", "Delete 1 comment"},
		} {
			form := url.Values{"action": {"delete"}, "id": bulkTestIDs(c.ids)}
			rec, _ := post(&fakeComments{}, false, form)
			body := rec.Body.String()
			if rec.Code != 200 {
				t.Fatalf("confirm = %d", rec.Code)
			}
			wantRaw(t, body, `<h1>`, c.title, `</h1>`)
			wantRaw(t, body, `<p>`, c.msg, `</p>`)
			wantRaw(t, body, `<span>`, c.label, `</span></button>`)
			if got := strings.Count(body, `name="id" value=`); got != c.ids {
				t.Errorf("English: %d id fields, want %d", got, c.ids)
			}

			rec, _ = post(&fakeComments{}, true, form)
			body = rec.Body.String()
			pp := func(id string) string { return pl.Plural(id, c.ids) }
			wantRaw(t, body, `<title>`, pp(msgCommentsBulkDeleteTitle))
			wantRaw(t, body, `<h1>`, pp(msgCommentsBulkDeleteTitle), `</h1>`)
			wantRaw(t, body, `<p>`, pp(msgCommentsBulkDeleteMsg), `</p>`)
			wantRaw(t, body, `<span>`, pp(msgCommentsBulkDeleteLabel), `</span></button>`)
			if pp(msgCommentsBulkDeleteTitle) == c.title {
				t.Errorf("pseudo title equals English")
			}
			if got := strings.Count(body, `name="id" value=`); got != c.ids {
				t.Errorf("pseudo: %d id fields, want %d", got, c.ids)
			}
		}
	})

	t.Run("errors", func(t *testing.T) {
		t.Parallel()
		bogus, _ := post(&fakeComments{}, true, url.Values{"action": {"bogus"}, "id": bulkTestIDs(1)})
		if bogus.Code != 400 {
			t.Fatalf("unknown action = %d", bogus.Code)
		}
		wantErrorPage(t, bogus.Body.String(), "Unknown action", "Choose an action for the selected comments.")
		en, _ := post(&fakeComments{}, false, url.Values{"action": {"bogus"}, "id": bulkTestIDs(1)})
		wantRaw(t, en.Body.String(), `<h1 class="hm-empty__title">Unknown action</h1><p class="hm-muted">Choose an action for the selected comments.</p>`)

		p := newCommentsRig(t, &fakeComments{})
		pseudoDefault(t, p.rig)
		p.a.deps.Comments = nil
		off := p.do("POST", "/admin/comments/bulk", "owner-token", form("approve", 1), nil)
		if off.Code != 503 {
			t.Fatalf("no service = %d", off.Code)
		}
		wantErrorPage(t, off.Body.String(), "Not available", "Comments is not available on this server.")
	})
}
