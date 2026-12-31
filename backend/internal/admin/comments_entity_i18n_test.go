package admin

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// commentsSetFailSvc reads fine but cannot save a mode.
type commentsSetFailSvc struct{ *fakeComments }

func (commentsSetFailSvc) SetEntityMode(context.Context, string, string) error {
	return errors.New("boom")
}
func (commentsSetFailSvc) SetSchemaMode(context.Context, string, string) error {
	return errors.New("boom")
}

// commentsBuiltinSvc cannot save the default of a built-in type.
type commentsBuiltinSvc struct{ *fakeComments }

func (commentsBuiltinSvc) SetSchemaMode(context.Context, string, string) error {
	return ErrCommentsUnsupported
}

// cardRegion is the card that starts at id="<id>" up to its footer.
func cardRegion(t *testing.T, body, id string) string {
	t.Helper()
	i := strings.Index(body, `id="`+id+`" aria-labelledby=`)
	if i < 0 {
		t.Fatalf("no card %q in the page", id)
	}
	rest := body[i:]
	j := strings.Index(rest, "</footer>")
	if j < 0 {
		t.Fatalf("card %q has no footer", id)
	}
	return rest[:j]
}

func TestCommentsCardsFollowUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	pl := pseudoL(t)
	entity := EntityComments{Override: "closed", Resolved: "open", Total: 4, Pending: 1}
	on := func(ec EntityComments) *fakeComments {
		return &fakeComments{settings: CommentSettings{Enabled: true}, entity: ec, schemaMode: "hidden"}
	}
	page := func(path string, svc *fakeComments, pseudo bool) string {
		c, _ := centityRig(t, svc)
		if pseudo {
			pseudoDefault(t, c.rig)
		}
		return c.get(t, "owner-token", path, "")
	}
	options := func(inherit, open, closed, hidden string, selected string) string {
		opt := func(v, label string) string {
			sel := ""
			if v == selected {
				sel = " selected"
			}
			return `<option value="` + v + `"` + sel + `>` + label + `</option>`
		}
		return opt("", inherit) + opt("open", open) + opt("closed", closed) + opt("hidden", hidden)
	}

	t.Run("entity editor", func(t *testing.T) {
		t.Parallel()
		id := fid(11).String()
		href := `<a href="/admin/comments?entity=` + id + `&amp;status=pending">`
		en := cardRegion(t, page(centityPath(11), on(entity), false), "comments")
		wantRaw(t, en, `id="comments-title">Comments</h2>`)
		wantRaw(t, en, `for="comments-mode">New comments</label>`)
		wantRaw(t, en, options("Inherit (open)", "Open", "Closed (no new comments)", "Hidden", "closed"))
		wantRaw(t, en, href, `4 comments (1 pending)</a>`)
		wantRaw(t, en, `<span>Save</span></button>`)

		got := cardRegion(t, page(centityPath(11), on(entity), true), "comments")
		wantRaw(t, got, `id="comments-title">`, P("Comments"), `</h2>`)
		wantRaw(t, got, `for="comments-mode">`, P("New comments"), `</label>`)
		inherit := pl.T(msgCommentsInheritMode, i18n.A("mode", P("open")))
		wantRaw(t, got, options(inherit, P("Open"), P("Closed (no new comments)"), P("Hidden"), "closed"))
		wantRaw(t, got, href, pl.Plural(msgCommentsCardSummary, 4, i18n.A("pending", "1")), `</a>`)
		wantRaw(t, got, `<span>`, P("Save"), `</span></button>`)

		// Every resolved mode shows its own word; the one-comment form reads Plural.
		for _, mode := range []string{"off", "open", "closed", "hidden"} {
			body := cardRegion(t, page(centityPath(11), on(EntityComments{Resolved: mode, Total: 1}), true), "comments")
			wantRaw(t, body, `<option value="" selected>`, pl.T(msgCommentsInheritMode, i18n.A("mode", P(mode))), `</option>`)
			wantRaw(t, body, href, pl.Plural(msgCommentsCardSummary, 1, i18n.A("pending", "0")), `</a>`)
		}
		one := cardRegion(t, page(centityPath(11), on(EntityComments{Resolved: "open", Total: 1}), false), "comments")
		wantRaw(t, one, `1 comment (0 pending)</a>`)
	})

	t.Run("blog editor", func(t *testing.T) {
		t.Parallel()
		render := func(pseudo bool) string {
			r := newBlogRig(t)
			r.a.deps.Comments = on(EntityComments{Resolved: "closed", Total: 2, Pending: 1})
			if pseudo {
				pseudoDefault(t, r.rig)
			}
			return cardRegion(t, r.get(t, "owner-token", r.path(), ""), "be-comments")
		}
		english := render(false)
		wantRaw(t, english, `for="be-comments-mode">New comments</label>`)
		wantRaw(t, english, `<option value="" selected>Inherit (closed)</option>`)
		wantRaw(t, english, `2 comments (1 pending)</a>`)
		got := render(true)
		wantRaw(t, got, `id="be-comments-title">`, P("Comments"), `</h2>`)
		wantRaw(t, got, `for="be-comments-mode">`, P("New comments"), `</label>`)
		wantRaw(t, got, `<option value="" selected>`, pl.T(msgCommentsInheritMode, i18n.A("mode", P("closed"))), `</option>`)
		wantRaw(t, got, `>`, pl.Plural(msgCommentsCardSummary, 2, i18n.A("pending", "1")), `</a>`)
		wantRaw(t, got, `<span>`, P("Save"), `</span></button>`)
	})

	t.Run("type editor", func(t *testing.T) {
		t.Parallel()
		en := cardRegion(t, page(cschemaPath(1), on(entity), false), "comments")
		wantRaw(t, en, options("Inherit the site setting", "Open", "Closed (no new comments)", "Hidden", "hidden"))
		got := cardRegion(t, page(cschemaPath(1), on(entity), true), "comments")
		wantRaw(t, got, options(P("Inherit the site setting"), P("Open"), P("Closed (no new comments)"), P("Hidden"), "hidden"))
		if pl.T(msgCommentsModeOpen) == "Open" {
			t.Error("the pseudo pack did not change Open")
		}
		// The built-in type's note.
		builtin := cardRegion(t, page(cschemaPath(2), on(entity), true), "comments")
		wantRaw(t, builtin, P("Comment defaults for built-in types are not available yet."))
	})
}

func TestCommentsCardSavesFollowUserLanguage(t *testing.T) {
	t.Parallel()

	P := i18ntest.Pseudo
	const badID = "00000000-0000-0000-0000-00000000zzzz"
	boom := errors.New("boom")
	on := func() *fakeComments { return &fakeComments{settings: CommentSettings{Enabled: true}} }
	do := func(svc CommentsService, pseudo bool, path string, form url.Values) (code int, body, flash string) {
		c, _ := centityRig(t, &fakeComments{})
		c.a.deps.Comments = svc
		if pseudo {
			pseudoDefault(t, c.rig)
		}
		rec := c.do("POST", path, "owner-token", form, nil)
		if rec.Code == 303 {
			return rec.Code, "", flashOfRedirect(t, c.a, rec)
		}
		return rec.Code, rec.Body.String(), ""
	}
	type target struct {
		name, path, field, notFound, notFoundBody, back, backHref string
		badPath                                                   string
	}
	for _, tg := range []target{
		{"entity", centityPath(11) + "/comments", "comments_mode", "Entity not found", "That entity does not exist or was deleted.", "Back to entities", "/admin/entities", "/admin/entities/" + badID + "/comments"},
		{"type", cschemaPath(1) + "/comments", "mode", "Entity type not found", "That entity type does not exist or was deleted.", "Back to types", "/admin/settings/types", "/admin/settings/types/" + badID + "/comments"},
	} {
		t.Run(tg.name, func(t *testing.T) {
			t.Parallel()
			form := url.Values{tg.field: {"closed"}}
			notFound := on()
			notFound.err = ErrCommentNotFound
			for _, c := range []struct {
				name           string
				svc            CommentsService
				path           string
				form           url.Values
				code           int
				heading, msg   string
				backLabel      string
				flash, flashEN string
			}{
				{"503", nil, tg.path, form, 503, "Not available", "Comments is not available on this server.", "", "", ""},
				{"bad id", on(), tg.badPath, form, 404, tg.notFound, tg.notFoundBody, tg.back, "", ""},
				{"not found", notFound, tg.path, form, 404, tg.notFound, tg.notFoundBody, tg.back, "", ""},
				{"422", on(), tg.path, url.Values{tg.field: {"bogus"}}, 422, "Unknown setting", "Choose inherit, open, closed or hidden.", "", "", ""},
				{"500 read", &fakeComments{settings: CommentSettings{Enabled: true}, err: boom}, tg.path, form, 500, "Something went wrong", "The comment setting could not be read.", "", "", ""},
				{"500 save", commentsSetFailSvc{on()}, tg.path, form, 500, "Something went wrong", "The comment setting could not be saved.", "", "", ""},
				{"saved", on(), tg.path, form, 303, "", "", "", "Comment setting saved.", ""},
			} {
				code, body, flash := do(c.svc, false, c.path, c.form)
				if code != c.code {
					t.Errorf("%s: English code = %d, want %d", c.name, code, c.code)
					continue
				}
				if c.heading != "" {
					wantRaw(t, body, `<h1 class="hm-empty__title">`+c.heading+`</h1><p class="hm-muted">`+c.msg+`</p>`)
				}
				if c.flash != "" && flash != c.flash {
					t.Errorf("%s: English flash = %q", c.name, flash)
				}
				code, body, flash = do(c.svc, true, c.path, c.form)
				if code != c.code {
					t.Errorf("%s: pseudo code = %d, want %d", c.name, code, c.code)
					continue
				}
				if c.heading != "" {
					wantErrorPage(t, body, c.heading, c.msg)
				}
				if c.backLabel != "" {
					wantRaw(t, body, `href="`+tg.backHref+`"><span>`, P(c.backLabel), `</span></a>`)
				}
				if c.flash != "" && flash != P(c.flash) {
					t.Errorf("%s: pseudo flash = %q, want %q", c.name, flash, P(c.flash))
				}
			}
		})
	}

	t.Run("built-in type default", func(t *testing.T) {
		t.Parallel()
		path := cschemaPath(2) + "/comments"
		form := url.Values{"mode": {"closed"}}
		_, _, en := do(commentsBuiltinSvc{on()}, false, path, form)
		_, _, got := do(commentsBuiltinSvc{on()}, true, path, form)
		if en != "Comment defaults for built-in types are not available yet." || got != P(en) {
			t.Errorf("flashes = %q / %q", en, got)
		}
	})
}
