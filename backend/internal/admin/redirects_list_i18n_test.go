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
	"hatamoto.dev/core/internal/redirect"
)

const redirectsBase = "/admin/settings/redirects"

// redirectsFailing is the fake redirect store with an error knob per call.
type redirectsFailing struct {
	*fakeRedirects
	list, get, create, update, del error
}

func (f *redirectsFailing) ListRedirects(ctx context.Context, p redirect.RedirectListParams) ([]*redirect.Redirect, int, error) {
	if f.list != nil {
		return nil, 0, f.list
	}
	return f.fakeRedirects.ListRedirects(ctx, p)
}

func (f *redirectsFailing) GetRedirect(ctx context.Context, id uuid.UUID) (*redirect.Redirect, error) {
	if f.get != nil {
		return nil, f.get
	}
	return f.fakeRedirects.GetRedirect(ctx, id)
}

func (f *redirectsFailing) CreateRedirect(ctx context.Context, in *redirect.CreateRedirectInput) (*redirect.Redirect, error) {
	if f.create != nil {
		return nil, f.create
	}
	return f.fakeRedirects.CreateRedirect(ctx, in)
}

func (f *redirectsFailing) UpdateRedirect(ctx context.Context, id uuid.UUID, in *redirect.UpdateRedirectInput) (*redirect.Redirect, error) {
	if f.update != nil {
		return nil, f.update
	}
	return f.fakeRedirects.UpdateRedirect(ctx, id, in)
}

func (f *redirectsFailing) DeleteRedirect(ctx context.Context, id uuid.UUID) error {
	if f.del != nil {
		return f.del
	}
	return f.fakeRedirects.DeleteRedirect(ctx, id)
}

// pseudoRedirectsRig is the redirects rig in the pseudo language, its store wrapped so a test can fail a call.
func pseudoRedirectsRig(t *testing.T) (*rig, *redirectsFailing) {
	t.Helper()
	g, fr := newRedirectRig(t)
	pseudoDefault(t, g)
	ff := &redirectsFailing{fakeRedirects: fr}
	g.a.deps.Growth.Redirects = ff
	return g, ff
}

func TestRedirectListFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	g, ff := pseudoRedirectsRig(t)
	on := ff.add("/a", "/x", 301)
	on.HitCount = 5
	off := ff.add("/b", "/y", 302)
	off.IsActive, off.HitCount = false, 1
	ff.add("/legacy/**", "/archive/$1", 308)
	body := g.do("GET", redirectsBase, "owner-token", nil, nil).Body.String()

	wantAt(t, body, "<title>", "Redirects", " · Hatamoto")
	wantAt(t, body, `<nav class="hm-tabs" aria-label="`, "Redirect tools", `"`)
	wantAt(t, body, `href="/admin/settings/redirects" aria-current="page">`, "Redirect rules", `</a>`)
	wantAt(t, body, `href="/admin/settings/redirects/404">`, "404 log", `</a>`)
	wantAt(t, body, `href="/admin/settings/redirects/explain">`, "Explain a URL", `</a>`)
	wantAt(t, body, `for="test-path">`, "Test a URL", `</label>`)
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--secondary"><span>`, "Test", `</span></button>`)
	wantAt(t, body, `data-hm-busy-text="`, "Testing", `"`)
	wantAt(t, body, `id="test-path-help">`, "Shows which rule matches and where the visitor ends up.", `</p>`)
	wantAt(t, body, `<span>`, "Export CSV", `</span></a>`)
	wantAt(t, body, `<span>`, "Import", `</span></a>`)
	wantAt(t, body, `<span>`, "New redirect", `</span></a></div></div>`)

	wantAt(t, body, `<caption class="hm-visually-hidden">`, "Redirect rules", `</caption>`)
	wantAt(t, body, `role="region" aria-label="`, "Redirect rules", `" tabindex="0"`)
	wantAt(t, body, `<th scope="col" class="hm-col-title">`, "From", `</th>`)
	wantAt(t, body, `<th scope="col">`, "To", `</th>`)
	wantAt(t, body, `<th scope="col">`, "Type", `</th>`)
	wantAt(t, body, `<th scope="col" class="hm-table__right">`, "Hits", `</th>`)
	wantAt(t, body, `<th scope="col">`, "State", `</th>`)
	wantAt(t, body, `for="redirects-q">`, "Search redirects", `</label>`)
	wantAt(t, body, `for="redirects-f0">`, "Rows per page", `</label>`)
	wantAt(t, body, `name="action" value="on"><span>`, "Turn on", `</span>`)
	wantAt(t, body, `name="action" value="off"><span>`, "Turn off", `</span>`)
	wantAt(t, body, `name="action" value="delete"><span>`, "Delete", `</span>`)

	// badges: the number goes into the pack text
	perm := func(c string) string { return pl.T(msgRedirCodePermanent, i18n.A("code", c)) }
	temp := pl.T(msgRedirCodeTemporary, i18n.A("code", "302"))
	dot := `hm-badge__dot" aria-hidden="true"></span>`
	wantEsc(t, body, dot, perm("301"), `</span>`)
	wantEsc(t, body, dot, perm("308"), `</span>`)
	wantEsc(t, body, dot, temp, `</span>`)
	wantAt(t, body, dot, "On", `</span>`)
	wantAt(t, body, dot, "Off", `</span>`)

	// the wildcard source, the hits bars (one and five) and the row label
	wantEsc(t, body, `/edit">`, pl.T(msgRedirWildcard, i18n.A("source", "/legacy/**")), `</a>`)
	wantEsc(t, body, `role="img" aria-label="`, pl.Plural(msgRedirHitsN, 5), `"`)
	wantEsc(t, body, `role="img" aria-label="`, pl.Plural(msgRedirHitsN, 1), `"`)
	if pl.Plural(msgRedirHitsN, 1) == pl.Plural(msgRedirHitsN, 5) {
		t.Error("the one and many hits labels are the same")
	}
	label := pl.T(msgRedirRowLabel, i18n.A("source", "/a"))
	wantEsc(t, body, `role="menu" aria-label="`, label, `"><a role="menuitem"`)

	// row actions: the menu of the active rule, then the inactive one
	menu := body[strings.Index(body, `role="menu" aria-label="`+label):]
	menu = menu[:strings.Index(menu, "</div></td>")]
	wantAt(t, menu, `role="menuitem" href="/admin/settings/redirects/`+on.ID.String()+`/edit">`, "Edit", `</a>`)
	wantAt(t, menu, `role="menuitem">`, "Turn off", `</button>`)
	wantEsc(t, menu, `data-hm-confirm="`, pl.T(msgRedirDeleteConfirm, i18n.A("source", "/a")), `" data-hm-confirm-label="`+P("Delete redirect")+`"`)
	wantAt(t, menu, `data-hm-danger>`, "Delete", `</a>`)
	wantAt(t, body, `type="submit" role="menuitem">`, "Turn on", `</button>`)

	// the New redirect dialog
	wantAt(t, body, `id="new-redirect-title">`, "New redirect", `</h2>`)
	wantAt(t, body, `for="source">`, "From", ` <span class="hm-field__req"><span class="hm-visually-hidden">(</span>`+P("Required")+`<span`)
	wantAt(t, body, `for="target">`, "To", ` <span class="hm-field__req">`)
	wantAt(t, body, `for="code">`, "Type", `</label>`)
	wantAt(t, body, `id="source-help">`, "The address visitors ask for. Use * for one segment or a trailing ** for the rest, for example /blog/**. Exact rules win over wildcard rules.", `</p>`)
	wantAt(t, body, `id="target-help">`, "A path or a full address. A wildcard rule can use $1, $2 for what the wildcards matched.", `</p>`)
	wantAt(t, body, `id="code-help">`, "301 and 308 are permanent: search engines move to the new address. 302 and 307 are temporary.", `</p>`)
	wantAt(t, body, `<option value="301" selected>`, "301: moved permanently", `</option>`)
	wantAt(t, body, `<option value="302">`, "302: moved temporarily", `</option>`)
	wantAt(t, body, `<option value="307">`, "307: temporary, keeps the request method", `</option>`)
	wantAt(t, body, `<option value="308">`, "308: permanent, keeps the request method", `</option>`)
	wantAt(t, body, `<span>`, "Cancel", `</span></button><button type="submit" class="hm-btn hm-btn--primary" form="new-redirect-form"><span>`+P("Create redirect")+`</span>`)

	// the other tabbed screen shows the tab names in the same language
	other := g.do("GET", redirectsBase+"/404", "owner-token", nil, nil).Body.String()
	wantAt(t, other, `href="/admin/settings/redirects">`, "Redirect rules", `</a>`)
	wantAt(t, other, `aria-current="page">`, "404 log", `</a>`)
	wantAt(t, other, `href="/admin/settings/redirects/explain">`, "Explain a URL", `</a>`)

	// no rules: the empty state
	e, _ := pseudoRedirectsRig(t)
	empty := e.do("GET", redirectsBase, "owner-token", nil, nil).Body.String()
	wantAt(t, empty, `<p class="hm-empty__title">`, "No redirects", `</p>`)
	wantAt(t, empty, `</p><p class="hm-muted">`, "A redirect sends visitors from an old address to a new one. Create one, or start from the 404 log.", `</p>`)
	wantAt(t, empty, `href="/admin/settings/redirects/new"><span>`, "New redirect", `</span></a></div></div>`)
}

func TestRedirectRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	g, ff := pseudoRedirectsRig(t)
	a := ff.add("/a", "/x", 301)
	b := ff.add("/b", "/y", 302)
	ids := func(rs ...*redirect.Redirect) []string {
		var out []string
		for _, r := range rs {
			out = append(out, r.ID.String())
		}
		return out
	}
	flash := func(path string, form url.Values) string {
		t.Helper()
		rec := g.do("POST", path, "owner-token", form, nil)
		if rec.Code != 303 && rec.Code != 308 {
			t.Fatalf("POST %s = %d, want a redirect", path, rec.Code)
		}
		return flashOfRedirect(t, g.a, rec)
	}
	item := redirectsBase + "/" + a.ID.String()

	// toggle: off for the active rule, on again
	if got, want := flash(item+"/toggle", nil), pl.T(msgRedirTurnedOff); got != want {
		t.Errorf("turn off flash = %q, want %q", got, want)
	}
	if got, want := flash(item+"/toggle", nil), pl.T(msgRedirTurnedOn); got != want {
		t.Errorf("turn on flash = %q, want %q", got, want)
	}

	// the delete confirm page, then the delete
	body := g.do("GET", item+"/delete", "owner-token", nil, nil).Body.String()
	wantEsc(t, body, `<h1>`, pl.T(msgRedirDeleteTitle, i18n.A("source", "/a")), `</h1>`)
	wantEsc(t, body, `<div class="hm-card__body"><p>`, pl.T(msgRedirDeleteConfirm, i18n.A("source", "/a")), `</p>`)
	wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--danger"><span>`, "Delete redirect", `</span>`)
	if got, want := flash(item+"/delete", nil), pl.T(msgRedirDeleted); got != want {
		t.Errorf("delete flash = %q, want %q", got, want)
	}

	// bulk: nothing ticked, an unknown action, then each action for one and two rules
	if got, want := flash(redirectsBase+"/bulk", url.Values{"action": {"on"}}), pl.T(msgRedirTickFirst); got != want {
		t.Errorf("tick flash = %q, want %q", got, want)
	}
	wantErrorPage(t, g.do("POST", redirectsBase+"/bulk", "owner-token", url.Values{"action": {"zap"}, "id": ids(b)}, nil).Body.String(), "Bad request", "That is not a bulk action.")
	for _, tc := range []struct {
		action, msg string
		confirm     bool
	}{{"on", msgRedirBulkOn, false}, {"off", msgRedirBulkOff, false}, {"delete", msgRedirBulkDeleted, true}} {
		form := func(rs ...*redirect.Redirect) url.Values {
			f := url.Values{"action": {tc.action}, "id": ids(rs...)}
			if tc.confirm {
				f.Set("confirm", "1")
			}
			return f
		}
		x, y := ff.add("/x1", "/t", 301), ff.add("/x2", "/t", 301)
		two := flash(redirectsBase+"/bulk", form(x, y))
		if want := pl.Plural(tc.msg, 2); two != want {
			t.Errorf("bulk %s for two = %q, want %q", tc.action, two, want)
		}
		one := flash(redirectsBase+"/bulk", form(ff.add("/x3", "/t", 301)))
		if want := pl.Plural(tc.msg, 1); one != want {
			t.Errorf("bulk %s for one = %q, want %q", tc.action, one, want)
		}
		if one == pl.Plural(tc.msg, 2) {
			t.Errorf("bulk %s: the one and many flashes are the same", tc.action)
		}
	}
	d := ff.add("/d", "/w", 301)
	page := g.do("POST", redirectsBase+"/bulk", "owner-token", url.Values{"action": {"delete"}, "id": ids(d)}, nil).Body.String()
	wantAt(t, page, "<title>", "Delete redirects", " · Hatamoto")

	// not found, and the way back
	body = g.do("GET", redirectsBase+"/"+uuid.NewString()+"/edit", "owner-token", nil, nil).Body.String()
	wantErrorPage(t, body, "Redirect not found", "That redirect does not exist.")
	wantAt(t, body, `href="/admin/settings/redirects"><span>`, "Back to redirects", `</span>`)

	// failing store calls
	boom := errors.New("boom")
	e, ef := pseudoRedirectsRig(t)
	rd := ef.add("/e", "/v", 301)
	for _, tc := range []struct {
		name    string
		fail    func()
		method  string
		path    string
		heading string
		message string
	}{
		{"list", func() { ef.list = boom }, "GET", redirectsBase, "Something went wrong", "The redirects could not be loaded."},
		{"export", func() { ef.list = boom }, "GET", redirectsBase + "/export.csv", "Something went wrong", "The redirects could not be exported."},
		{"load", func() { ef.get = boom }, "GET", redirectsBase + "/" + rd.ID.String() + "/edit", "Something went wrong", "The redirect could not be loaded."},
		{"toggle", func() { ef.update = boom }, "POST", redirectsBase + "/" + rd.ID.String() + "/toggle", "Something went wrong", "The redirect could not be changed."},
		{"delete", func() { ef.del = boom }, "POST", redirectsBase + "/" + rd.ID.String() + "/delete", "Something went wrong", "The redirect could not be deleted."},
	} {
		*ef = redirectsFailing{fakeRedirects: ef.fakeRedirects}
		tc.fail()
		rec := e.do(tc.method, tc.path, "owner-token", nil, nil)
		if rec.Code != 500 {
			t.Errorf("%s: status %d, want 500", tc.name, rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), tc.heading, tc.message)
	}

	// no store wired
	u := newRig(t)
	pseudoDefault(t, u)
	rec := u.do("GET", redirectsBase, "owner-token", nil, nil)
	if rec.Code != 503 {
		t.Errorf("unavailable: status %d, want 503", rec.Code)
	}
	wantAt(t, rec.Body.String(), `<h1 class="hm-empty__title">`, "Not available", `</h1>`)
	wantEsc(t, rec.Body.String(), `</h1><p class="hm-muted">`, pl.T(msgRedirUnavailable), `</p>`)
}
