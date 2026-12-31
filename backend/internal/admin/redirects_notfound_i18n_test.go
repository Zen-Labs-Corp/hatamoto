package admin

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/redirect"
)

// redirectLogFailing is the fake redirect store with an error knob for the 404
// log, the import's lookup and the rule create.
type redirectLogFailing struct {
	*fakeRedirects
	list404, ignore, del404, existing, create error
}

func (f *redirectLogFailing) List404Entries(ctx context.Context, p redirect.NotFoundListParams) ([]*redirect.NotFoundEntry, int, error) {
	if f.list404 != nil {
		return nil, 0, f.list404
	}
	return f.fakeRedirects.List404Entries(ctx, p)
}

func (f *redirectLogFailing) Ignore404Entry(ctx context.Context, id uuid.UUID) error {
	if f.ignore != nil {
		return f.ignore
	}
	return f.fakeRedirects.Ignore404Entry(ctx, id)
}

func (f *redirectLogFailing) Delete404Entry(ctx context.Context, id uuid.UUID) error {
	if f.del404 != nil {
		return f.del404
	}
	return f.fakeRedirects.Delete404Entry(ctx, id)
}

func (f *redirectLogFailing) ExistingSourcePaths(ctx context.Context, paths []string) ([]string, error) {
	if f.existing != nil {
		return nil, f.existing
	}
	return f.fakeRedirects.ExistingSourcePaths(ctx, paths)
}

func (f *redirectLogFailing) CreateRedirect(ctx context.Context, in *redirect.CreateRedirectInput) (*redirect.Redirect, error) {
	if f.create != nil {
		return nil, f.create
	}
	return f.fakeRedirects.CreateRedirect(ctx, in)
}

// pseudoLogRig is the redirects rig in the pseudo language, its store wrapped
// so a test can fail a 404 log or import call.
func pseudoLogRig(t *testing.T) (*rig, *redirectLogFailing) {
	t.Helper()
	g, fr := newRedirectRig(t)
	pseudoDefault(t, g)
	ff := &redirectLogFailing{fakeRedirects: fr}
	g.a.deps.Growth.Redirects = ff
	return g, ff
}

func TestNotFoundLogFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	g, ff := pseudoLogRig(t)
	bot := "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
	ff.addLog("/gone", 5).LastUserAgent = &bot
	ff.addLog("/once", 1)
	rid := uuid.New()
	ff.addLog("/moved", 3).RedirectID = &rid
	ff.addLog("/muted", 2).Ignored = true
	body := g.do("GET", redirectsBase+"/404", "owner-token", nil, nil).Body.String()

	wantAt(t, body, "<title>", "404 log", " · Hatamoto")
	wantAt(t, body, `<nav class="hm-tabs" aria-label="`, "Redirect tools", `"`)
	wantAt(t, body, `id="notfound-top-title">`, "Most requested missing pages", `</h2>`)
	wantAt(t, body, `<p class="hm-muted">`, "Select an address to create a redirect for it.", `</p>`)
	wantAt(t, body, `<p class="hm-barlist__head" aria-hidden="true"><span>`, "Address (select to create a redirect)", `</span><span>`+P("Hits")+`</span></p>`)
	wantAt(t, body, `<ul class="hm-barlist__list" aria-label="`, "Most requested missing pages. Select an address to create a redirect for it", `"`)
	wantEsc(t, body, `<span class="hm-barlist__value">`, pl.Plural(msgRedirHitsN, 5), `</span>`)
	wantEsc(t, body, `<span class="hm-barlist__value">`, pl.Plural(msgRedirHitsN, 1), `</span>`)

	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Addresses that returned 404", `</caption>`)
	wantAt(t, body, `<th scope="col" class="hm-col-title">`, "Address", `</th>`)
	wantAt(t, body, `<th scope="col" class="hm-table__right">`, "Hits", `</th>`)
	for _, col := range []string{"Last seen", "Came from", "Last visitor", "State"} {
		wantAt(t, body, `<th scope="col">`, col, `</th>`)
	}
	wantAt(t, body, `for="notfound-q">`, "Search the 404 log", `</label>`)
	wantAt(t, body, `for="notfound-f0">`, "Show", `</label>`)
	wantAt(t, body, `<option value="" selected>`, "All", `</option>`)
	wantAt(t, body, `<option value="people">`, "People", `</option>`)
	wantAt(t, body, `<option value="bots">`, "Bots", `</option>`)

	dot := `hm-badge__dot" aria-hidden="true"></span>`
	for _, badge := range []string{"Open", "Has a redirect", "Ignored", "Person", "Bot"} {
		wantAt(t, body, dot, badge, `</span>`)
	}
	for _, action := range []string{"Create redirect", "Explain"} {
		wantAt(t, body, `">`, action, `</a>`)
	}
	wantAt(t, body, `type="submit" role="menuitem">`, "Ignore", `</button>`)
	wantAt(t, body, `data-hm-danger>`, "Delete", `</a>`)
	wantEsc(t, body, `data-hm-confirm="`, pl.T(msgRedirLogDeleteConfirm, i18n.A("path", "/gone")), `" data-hm-confirm-label="`+P("Delete entry")+`"`)

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		g, _ := pseudoLogRig(t)
		body := g.do("GET", redirectsBase+"/404", "owner-token", nil, nil).Body.String()
		wantAt(t, body, `hm-empty__title">`, "No missing pages logged", `</`)
		wantAt(t, body, `<p class="hm-muted">`, "Addresses visitors asked for that did not exist show up here.", `</p>`)
	})
}

func TestNotFoundRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	const log = redirectsBase + "/404"

	g, ff := pseudoLogRig(t)
	e := ff.addLog("/gone", 2)
	entry := log + "/" + e.ID.String()

	ff.list404 = errors.New("boom")
	rec := g.do("GET", log, "owner-token", nil, nil)
	if rec.Code != 500 {
		t.Fatalf("list failure = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Something went wrong", "The 404 log could not be loaded.")
	ff.list404 = nil

	rec = g.do("GET", log+"/not-an-id/delete", "owner-token", nil, nil)
	if rec.Code != 404 {
		t.Fatalf("bad id = %d", rec.Code)
	}
	wantErrorPage(t, rec.Body.String(), "Not found", "That entry does not exist.")
	wantAt(t, rec.Body.String(), `href="`+log+`"><span>`, "Back to the 404 log", `</span>`)

	body := g.do("GET", entry+"/delete", "owner-token", nil, nil).Body.String()
	wantAt(t, body, "<title>", "Delete this entry from the 404 log?", " · Hatamoto")
	wantAt(t, body, `<div class="hm-card__body"><p>`, "It returns if the address is requested again.", `</p>`)
	wantAt(t, body, `hm-btn--danger"><span>`, "Delete entry", `</span>`)

	ff.ignore, ff.del404 = errors.New("boom"), errors.New("boom")
	for _, c := range []struct{ path, message string }{{"/ignore", "The entry could not be ignored."}, {"/delete", "The entry could not be deleted."}} {
		rec = g.do("POST", entry+c.path, "owner-token", url.Values{}, nil)
		if rec.Code != 500 {
			t.Fatalf("%s failure = %d", c.path, rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Something went wrong", c.message)
	}
	ff.ignore, ff.del404 = nil, nil

	if got, want := flashOfRedirect(t, g.a, g.do("POST", entry+"/ignore", "owner-token", url.Values{}, nil)), P("Entry ignored."); got != want {
		t.Errorf("ignore flash = %q, want %q", got, want)
	}
	if got, want := flashOfRedirect(t, g.a, g.do("POST", entry+"/delete", "owner-token", url.Values{}, nil)), P("Entry deleted."); got != want {
		t.Errorf("delete flash = %q, want %q", got, want)
	}
}
