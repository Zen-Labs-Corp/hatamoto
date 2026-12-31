package admin

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

const commentsOtherEntity = "5c1f0f0e-1b7a-4d86-9d5e-2a1f7c0b3e99"

// commentsPseudoRows is a held comment, a site reply, a known commenter with
// an odd name-less row, and a dead one: every row shape the queue prints.
func commentsPseudoRows() []CommentRow {
	now := time.Now()
	held := modRows()[0]
	return []CommentRow{
		held,
		{ID: "22222222-2222-4222-8222-222222222222", Status: "approved", BodyRaw: "Site reply", AuthorName: "Site", AuthorUserID: "u1", CreatedAt: now.Add(-3 * time.Hour)},
		{ID: "33333333-3333-4333-8333-333333333333", Status: "pending", BodyRaw: "No name", Trust: "known", ApprovedCount: 1, CommenterID: "c3", Reasons: []string{"surge mode"}, Score: 4, CreatedAt: now.Add(-5 * time.Hour)},
		{ID: "44444444-4444-4444-8444-444444444444", Status: "dead", DeadBy: "example", BodyRaw: "Dead one", AuthorName: "Dee", Trust: "blocked", CreatedAt: now.Add(-7 * time.Hour)},
	}
}

func TestCommentsQueueFollowsUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	counts := CommentCounts{Pending: 3, Approved: 1, Spam: 2, Trash: 1, Dead: 1}
	opts := []EntityOption{{ID: modEntityID, Title: "Hello world"}}
	svc := func() *fakeComments {
		return &fakeComments{rows: commentsPseudoRows(), counts: counts, supports: map[string]bool{"entity-options": true}, options: opts}
	}
	p := newCommentsRig(t, svc())
	pseudoDefault(t, p.rig)
	en := newCommentsRig(t, svc())

	body := modGet(t, p, "owner-token", "/admin/comments")
	english := modGet(t, en, "owner-token", "/admin/comments")
	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Comments", `<`)
	wantAt(t, body, `<div class="hm-pageheader__title"><h1>`, "Comments", `</h1>`)
	wantRaw(t, body, `<p id="comments-status" class="hm-visually-hidden" role="status">`, pl.Plural(msgCommentsOnPage, 4, i18n.A("n", "4")), `</p>`)
	wantRaw(t, body, pl.Plural(msgCommentsWaiting, 3, i18n.A("n", "3")))
	for _, tab := range []struct{ id, word string }{{"pending", "Pending"}, {"approved", "Approved"}, {"spam", "Spam"}, {"trash", "Trash"}, {"dead", "Dead"}} {
		wantRaw(t, body, `<span class="hm-segmented__btn">`, P(tab.word), ` <span class="hm-segmented__count" id="comments-seg-`, tab.id, `-n">`)
	}
	for _, col := range []string{"Comment", "Trust", "On", "Written"} {
		wantAt(t, body, `data-label="`, col, `"`)
	}
	wantAt(t, body, `placeholder="`, "Search comments", `"`)
	wantAt(t, body, `<label class="hm-visually-hidden" for="comments-p0">`, "Entity", `</label>`)
	wantRaw(t, body, `>`, P("All entities"), `</option>`)
	wantRaw(t, body, `>`, P("All commenters"), `</option>`)
	for _, w := range []string{"New", "Known", "Trusted", "Blocked"} {
		wantRaw(t, body, `>`, P(w), `</option>`)
	}
	wantRaw(t, body, `<label class="hm-visually-hidden" for="comments-p1">`, P("Commenter trust"), `</label>`)
	wantRaw(t, body, `<span>`, P("Has links"), `</span>`)
	// Rows.
	wantRaw(t, body, `<p class="hm-muted">`, pl.T(msgCommentsHeldReasons, i18n.A("reasons", P("contains a link")+", "+P("first comment"))), `</p>`)
	wantRaw(t, body, `<p class="hm-muted">`, pl.T(msgCommentsHeldReasonsScore, i18n.A("reasons", P("surge mode")), i18n.A("score", "4")), `</p>`)
	wantRaw(t, body, `hm-col-title">`, P("Unnamed"), `<p class="hm-muted">No name`)
	wantRaw(t, body, `</span>`, P("Author"), `</span>`)
	wantRaw(t, body, `aria-hidden="true"></span>`, P("new"), `</span><span class="hm-table__sub">`, pl.Plural(msgCommentsApprovedCount, 0, i18n.A("n", "0")), `</span>`)
	wantRaw(t, body, `aria-hidden="true"></span>`, P("known"), `</span><span class="hm-table__sub">`, pl.Plural(msgCommentsApprovedCount, 1, i18n.A("n", "1")), `</span>`)
	wantRaw(t, body, `aria-label="`, pl.T(msgCommentsRowLabel, i18n.A("name", P("Unnamed"))), `"`)
	menu := `/admin/comments/` + commentsTestID
	wantRaw(t, body, `<button type="submit" role="menuitem">`, P("Approve"), `</button>`)
	wantRaw(t, body, `<button type="submit" role="menuitem">`, strings.ReplaceAll(P("Approve + vouch"), "+", "&#43;"), `</button>`)
	wantRaw(t, body, `<a role="menuitem" href="`, menu, `/reply">`, P("Reply"), `</a>`)
	wantRaw(t, body, `<a role="menuitem" href="`, menu, `/edit">`, P("Edit"), `</a>`)
	wantRaw(t, body, `<a role="menuitem" href="`, menu, `/spam">`, P("Spam"), `</a>`)
	wantRaw(t, body, `<button type="submit" role="menuitem" data-tone="danger">`, P("Trash"), `</button>`)
	wantRaw(t, body, `<span>`, P("Approve selected"), `</span>`)
	wantRaw(t, body, `<span>`, P("Delete"), `</span>`)
	wantRaw(t, body, `data-hm-bulk-confirm="`, P("Delete the selected comments and their replies for good?"))

	// English, same anchors.
	wantRaw(t, english, `<p id="comments-status" class="hm-visually-hidden" role="status">4 comments on this page</p>`)
	wantRaw(t, english, `<span class="hm-segmented__btn">Dead <span class="hm-segmented__count" id="comments-seg-dead-n">`)
	wantRaw(t, english, `<p class="hm-muted">Held: contains a link, first comment</p>`)
	wantRaw(t, english, `<p class="hm-muted">Held: surge mode · score 4</p>`)
	wantRaw(t, english, `hm-col-title">Unnamed<p class="hm-muted">No name`)
	wantRaw(t, english, `<span class="hm-table__sub">1 approved</span>`)
	wantRaw(t, english, `aria-label="comment by Unnamed"`)
	if strings.Contains(english, P("Comments")) {
		t.Error("English page holds pseudo text")
	}

	// Other tabs.
	dead := modGet(t, p, "owner-token", "/admin/comments?status=dead")
	wantRaw(t, dead, `<p class="hm-muted">`, pl.T(msgCommentsDeadBy, i18n.A("plugin", "example")), `</p>`)
	wantRaw(t, dead, `hm-badge__dot" aria-hidden="true"></span>`, P("Dead"), `</span>`)
	wantRaw(t, dead, `role="menuitem">`, P("Restore"), `</button>`)
	wantRaw(t, dead, `role="menuitem" data-tone="danger">`, P("Delete"), `</button>`)
	spam := modGet(t, p, "owner-token", "/admin/comments?status=spam")
	wantRaw(t, spam, `role="menuitem">`, P("Not spam"), `</button>`)
	wantRaw(t, spam, `<span>`, P("Not spam"), `</span>`)
	trash := modGet(t, p, "owner-token", "/admin/comments?status=trash")
	wantRaw(t, trash, `role="menuitem">`, P("Restore"), `</button>`)
	wantRaw(t, trash, `<span>`, P("Restore"), `</span>`)

	// Filters: chips, an entity that is not in the options, the empty state.
	filtered := modGet(t, p, "owner-token", "/admin/comments?has_links=1&commenter="+cmtrTestID+"&entity="+commentsOtherEntity)
	wantRaw(t, filtered, `<li class="hm-filter-chip">`, P("One commenter"), `<a`)
	wantRaw(t, filtered, `<li class="hm-filter-chip">`, P("Has links"), `<a`)
	wantRaw(t, filtered, `>`, P("Selected entity"), `</option>`)
	empty := newCommentsRig(t, &fakeComments{})
	pseudoDefault(t, empty.rig)
	eb := modGet(t, empty, "owner-token", "/admin/comments")
	wantRaw(t, eb, P("No comments here"))
	wantRaw(t, eb, P("Nothing matches this view."))
	if english := modGet(t, newCommentsRig(t, &fakeComments{}), "owner-token", "/admin/comments"); !strings.Contains(english, "No comments here") {
		t.Error("English empty state changed")
	}

	// The queue failing and the service missing.
	failed := newCommentsRig(t, &fakeComments{counts: counts})
	pseudoDefault(t, failed.rig)
	failed.a.deps.Comments.(*fakeComments).err = errors.New("boom")
	fb := failed.do("GET", "/admin/comments", "owner-token", nil, nil).Body.String()
	wantRaw(t, fb, P("The comments could not be loaded."))
	none := newCommentsRig(t, &fakeComments{})
	pseudoDefault(t, none.rig)
	none.a.deps.Comments = nil
	rec := none.do("GET", "/admin/comments", "owner-token", nil, nil)
	if rec.Code != 503 {
		t.Fatalf("no service = %d", rec.Code)
	}
	wantRaw(t, rec.Body.String(), P("Comments is not available on this server."))
}

func TestCommentsSingleRowCountUsesOneForm(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	one := func() *fakeComments { return &fakeComments{rows: modRows()[:1]} }
	p := newCommentsRig(t, one())
	pseudoDefault(t, p.rig)
	en := newCommentsRig(t, one())

	wantRaw(t, modGet(t, p, "owner-token", "/admin/comments"), `role="status">`, pl.Plural(msgCommentsOnPage, 1, i18n.A("n", "1")), `</p>`)
	wantRaw(t, modGet(t, en, "owner-token", "/admin/comments"), `role="status">1 comment on this page</p>`)
}

func TestHeldWhyShapesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	pl := pseudoL(t)
	P := i18ntest.Pseudo
	for _, tc := range []struct {
		name    string
		row     CommentRow
		english string
		pseudo  string
	}{
		{"reasons", CommentRow{Status: "pending", Reasons: []string{"surge mode"}}, "Held: surge mode",
			pl.T(msgCommentsHeldReasons, i18n.A("reasons", P("surge mode")))},
		{"reasons and score", CommentRow{Status: "pending", Reasons: []string{"surge mode"}, Score: 4}, "Held: surge mode · score 4",
			pl.T(msgCommentsHeldReasonsScore, i18n.A("reasons", P("surge mode")), i18n.A("score", "4"))},
		{"score only", CommentRow{Status: "pending", Score: 4}, "Held · score 4",
			pl.T(msgCommentsHeldScore, i18n.A("score", "4"))},
	} {
		if got := heldWhy(adminEnglish(), tc.row); got != tc.english {
			t.Errorf("%s: English = %q, want %q", tc.name, got, tc.english)
		}
		if got := heldWhy(pl, tc.row); got != tc.pseudo {
			t.Errorf("%s: pseudo = %q, want %q", tc.name, got, tc.pseudo)
		}
	}
}

func TestCommentPagesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	rows := commentsPseudoRows()
	rows[0].HasLinks = true
	p := newCommentsRig(t, &fakeComments{rows: rows})
	pseudoDefault(t, p.rig)
	en := newCommentsRig(t, &fakeComments{rows: rows})
	base := "/admin/comments/" + commentsTestID

	spam := modGet(t, p, "owner-token", base+"/spam")
	wantRaw(t, spam, `<h1>`, P("Mark as spam"), `</h1>`)
	wantRaw(t, spam, `<p class="hm-muted">`, P("This blocks the commenter and remembers the text."), `</p>`)
	wantRaw(t, spam, `<h2 class="hm-card__title" id="comment-spam-title">`, P("This comment"), `</h2>`)
	wantRaw(t, spam, `<span>`, P("Also block the link domains in this comment"), `</span>`)
	wantRaw(t, spam, `<span>`, strings.ReplaceAll(P("Also block the commenter's email domain"), "'", "&#39;"), `</span>`)
	wantRaw(t, spam, `id="spam-email-domain-help">`, P("Only for throwaway domains. Never for a large provider such as gmail.com: every future commenter with an address there would be blocked."), `</p>`)
	wantRaw(t, spam, `<span>`, P("Cancel"), `</span>`)
	wantRaw(t, spam, `<button type="submit" class="hm-btn hm-btn--danger"><span>`, P("Mark as spam"), `</span></button>`)
	wantRaw(t, spam, `<li><a href="/admin/comments">`, P("Comments"), `</a></li><li aria-current="page">`, P("Mark as spam"), `</li>`)
	espam := modGet(t, en, "owner-token", base+"/spam")
	wantRaw(t, espam, `<span>Also block the commenter&#39;s email domain</span>`)
	wantRaw(t, espam, `<span>Mark as spam</span>`)

	reply := modGet(t, p, "owner-token", base+"/reply")
	wantRaw(t, reply, `<h1>`, P("Reply"), `</h1>`)
	wantRaw(t, reply, `<p class="hm-muted">`, P("Answer this comment as the site."), `</p>`)
	wantRaw(t, reply, `<h2 class="hm-card__title" id="comment-reply-title">`, P("Your reply"), `</h2>`)
	wantRaw(t, reply, `<label class="hm-field__label" for="body">`, P("Reply as the site"))
	wantRaw(t, reply, `id="body-help">`, P("Your reply is published at once and shows an author badge."), `</p>`)
	wantRaw(t, reply, `<span>`, P("Post reply"), `</span>`)
	wantRaw(t, modGet(t, en, "owner-token", base+"/reply"), `<span>Post reply</span>`)

	edit := modGet(t, p, "owner-token", base+"/edit")
	wantRaw(t, edit, `<h1>`, P("Edit comment"), `</h1>`)
	wantRaw(t, edit, `<p class="hm-muted">`, P("Change the text of this comment."), `</p>`)
	wantRaw(t, edit, `<label class="hm-field__label" for="body">`, P("Comment text"))
	wantRaw(t, edit, `id="body-help">`, P("The new text replaces the old one."), `</p>`)
	wantRaw(t, edit, `<span>`, P("Save"), `</span>`)

	// 422: inline error and summary, empty and too long, reply and edit.
	long := strings.Repeat("a", maxCommentBodyBytes+1)
	for _, c := range []struct {
		path, body, msg, label string
	}{
		{"/reply", "  ", "Write a reply.", "Reply"},
		{"/reply", long, "This text is too long.", "Reply"},
		{"/edit", "", "Write a comment.", "Comment"},
		{"/edit", long, "This text is too long.", "Comment"},
	} {
		rec := p.do("POST", base+c.path, "owner-token", url.Values{"body": {c.body}}, nil)
		if rec.Code != 422 {
			t.Fatalf("%s %q = %d", c.path, c.msg, rec.Code)
		}
		b := rec.Body.String()
		wantRaw(t, b, `<p class="hm-field__error" id="body-error">`, P(c.msg), `</p>`)
		wantRaw(t, b, `<a href="#body">`, P(c.label), `: `, P(c.msg), `</a>`)
		wantRaw(t, b, `<a href="/admin/comments">`, P("Comments"), `</a>`)
		eb := en.do("POST", base+c.path, "owner-token", url.Values{"body": {c.body}}, nil).Body.String()
		if !strings.Contains(eb, c.msg) || !strings.Contains(eb, `<a href="#body">`+c.label+": "+c.msg+`</a>`) {
			t.Errorf("%s: English 422 page changed", c.path)
		}
	}
}

// commentsFailSvc loads every comment but fails the action under test.
type commentsFailSvc struct{ *fakeComments }

func (commentsFailSvc) Approve(context.Context, []string, string) (int, error) {
	return 0, errors.New("boom")
}
func (commentsFailSvc) Trash(context.Context, []string, string) (int, error) {
	return 0, errors.New("boom")
}
func (commentsFailSvc) MarkSpam(context.Context, []string, SpamTeach, string) (int, error) {
	return 0, errors.New("boom")
}
func (commentsFailSvc) Reply(context.Context, string, string, string, string) (string, error) {
	return "", errors.New("boom")
}
func (commentsFailSvc) Edit(context.Context, string, string, string) error { return errors.New("boom") }

// commentsVouchFail approves but cannot vouch.
type commentsVouchFail struct{ *fakeComments }

func (commentsVouchFail) Vouch(context.Context, string, string) (string, error) {
	return "", errors.New("boom")
}

func TestCommentFlashesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	id := commentsTestID
	post := func(svc CommentsService, pseudo bool, act string, form url.Values) (code int, flash string) {
		p := newCommentsRig(t, &fakeComments{})
		p.a.deps.Comments = svc
		if pseudo {
			pseudoDefault(t, p.rig)
		}
		rec := p.do("POST", "/admin/comments/"+id+"/"+act, "owner-token", form, nil)
		if rec.Code != 303 {
			return rec.Code, ""
		}
		return rec.Code, flashOfRedirect(t, p.a, rec)
	}
	rows := func() *fakeComments { return &fakeComments{rows: modRows()} }
	vouch := url.Values{"vouch": {"1"}}
	for _, c := range []struct {
		name  string
		svc   func() CommentsService
		act   string
		form  url.Values
		en    string
		pseud string
	}{
		{"approve", func() CommentsService { return rows() }, "approve", nil, "Comment approved.", pl.T(msgCommentsApproved)},
		{"vouch", func() CommentsService { return rows() }, "approve", vouch, "Comment approved. Ana is now known.",
			pl.T(msgCommentsApprovedVouched, i18n.A("name", "Ana"), i18n.A("trust", P("known")))},
		{"blocked", func() CommentsService { f := rows(); f.blocked = true; return f }, "approve", vouch,
			"Comment approved. The commenter is blocked, so they were not vouched for.", pl.T(msgCommentsApprovedBlocked)},
		{"vouch fails", func() CommentsService { return commentsVouchFail{rows()} }, "approve", vouch,
			"Comment approved, but the commenter could not be vouched for.", pl.T(msgCommentsVouchFail)},
		{"trash", func() CommentsService { return rows() }, "trash", nil, "Comment moved to trash.", pl.T(msgCommentsTrashed)},
		{"spam", func() CommentsService { return rows() }, "spam", nil, "Comment marked as spam.", pl.T(msgCommentsSpammed)},
		{"reply", func() CommentsService { return rows() }, "reply", url.Values{"body": {"Thanks"}}, "Reply posted.", pl.T(msgCommentsReplyPosted)},
		{"edit", func() CommentsService { return rows() }, "edit", url.Values{"body": {"Better"}}, "Comment saved.", pl.T(msgCommentsSaved)},
		{"approve fails", func() CommentsService { return commentsFailSvc{rows()} }, "approve", nil, "The comment could not be approved.", pl.T(msgCommentsFailApproved)},
		{"trash fails", func() CommentsService { return commentsFailSvc{rows()} }, "trash", nil, "The comment could not be moved to trash.", pl.T(msgCommentsFailTrashed)},
		{"spam fails", func() CommentsService { return commentsFailSvc{rows()} }, "spam", nil, "The comment could not be marked as spam.", pl.T(msgCommentsFailSpam)},
		{"reply fails", func() CommentsService { return commentsFailSvc{rows()} }, "reply", url.Values{"body": {"x"}}, "The comment could not be posted.", pl.T(msgCommentsFailPosted)},
		{"edit fails", func() CommentsService { return commentsFailSvc{rows()} }, "edit", url.Values{"body": {"x"}}, "The comment could not be saved.", pl.T(msgCommentsFailSaved)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if _, got := post(c.svc(), false, c.act, c.form); got != c.en {
				t.Errorf("English flash = %q, want %q", got, c.en)
			}
			if _, got := post(c.svc(), true, c.act, c.form); got != c.pseud || got == c.en {
				t.Errorf("pseudo flash = %q, want %q", got, c.pseud)
			}
		})
	}

	t.Run("unnamed commenter", func(t *testing.T) {
		t.Parallel()
		f := rows()
		f.rows[0].AuthorName = ""
		_, got := post(f, true, "approve", vouch)
		if want := pl.T(msgCommentsApprovedVouched, i18n.A("name", P("The commenter")), i18n.A("trust", P("known"))); got != want {
			t.Errorf("flash = %q, want %q", got, want)
		}
	})

	t.Run("errors", func(t *testing.T) {
		t.Parallel()
		boot := func(svc CommentsService) *perfRig {
			p := newCommentsRig(t, &fakeComments{})
			p.a.deps.Comments = svc
			pseudoDefault(t, p.rig)
			return p
		}
		missing := boot(rows()).do("GET", "/admin/comments/77777777-7777-4777-8777-777777777777/reply", "owner-token", nil, nil)
		if missing.Code != 404 {
			t.Fatalf("missing comment = %d", missing.Code)
		}
		wantErrorPage(t, missing.Body.String(), "Comment not found", "That comment does not exist or was deleted.")
		wantRaw(t, missing.Body.String(), `<a class="hm-btn hm-btn--primary" href="/admin/comments"><span>`, P("Back to comments"), `</span></a>`)
		broken := boot(&fakeComments{rows: modRows(), err: errors.New("boom")}).do("GET", "/admin/comments/"+id+"/edit", "owner-token", nil, nil)
		if broken.Code != 500 {
			t.Fatalf("load failure = %d", broken.Code)
		}
		wantErrorPage(t, broken.Body.String(), "Something went wrong", "Comment load failed.")
		nosvc := boot(nil).do("GET", "/admin/comments/"+id+"/reply", "owner-token", nil, nil)
		if nosvc.Code != 503 {
			t.Fatalf("no service = %d", nosvc.Code)
		}
		wantRaw(t, nosvc.Body.String(), P("Comments is not available on this server."))
	})
}
