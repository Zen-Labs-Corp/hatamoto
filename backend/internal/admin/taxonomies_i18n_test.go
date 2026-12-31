package admin

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/taxonomy"
)

// termsFailing is the fake term store with an error knob per call.
type termsFailing struct {
	*fakeTerms
	list, get, create, update, merge, del, move error
}

func (f *termsFailing) ListTerms(ctx context.Context, kind, search string, page, per int) (*taxonomy.TermListResult, error) {
	if f.list != nil {
		return nil, f.list
	}
	return f.fakeTerms.ListTerms(ctx, kind, search, page, per)
}

func (f *termsFailing) GetTerm(ctx context.Context, id uuid.UUID) (*taxonomy.Term, error) {
	if f.get != nil {
		return nil, f.get
	}
	return f.fakeTerms.GetTerm(ctx, id)
}

func (f *termsFailing) CreateTerm(ctx context.Context, in taxonomy.CreateTermInput) (*taxonomy.Term, error) {
	if f.create != nil {
		return nil, f.create
	}
	return f.fakeTerms.CreateTerm(ctx, in)
}

func (f *termsFailing) UpdateTerm(ctx context.Context, in taxonomy.UpdateTermInput) (*taxonomy.Term, error) {
	if f.update != nil {
		return nil, f.update
	}
	return f.fakeTerms.UpdateTerm(ctx, in)
}

func (f *termsFailing) DeleteTerm(ctx context.Context, id uuid.UUID) error {
	if f.del != nil {
		return f.del
	}
	return f.fakeTerms.DeleteTerm(ctx, id)
}

func (f *termsFailing) MergeTerms(ctx context.Context, from, into uuid.UUID) error {
	if f.merge != nil {
		return f.merge
	}
	return f.fakeTerms.MergeTerms(ctx, from, into)
}

func (f *termsFailing) MoveTerm(ctx context.Context, id uuid.UUID, in taxonomy.MoveInput) (*taxonomy.MoveResult, error) {
	if f.move != nil {
		return nil, f.move
	}
	return f.fakeTerms.MoveTerm(ctx, id, in)
}

// pseudoTermsRig is the pseudo-pack rig with its term store wrapped so a test can fail a call.
func pseudoTermsRig(t *testing.T) (*contentRig, *termsFailing) {
	t.Helper()
	var tf *termsFailing
	c, _ := pseudoEditorRig(t, func(c *contentRig) {
		tf = &termsFailing{fakeTerms: c.terms}
		c.a.deps.Content.Terms = tf
	})
	return c, tf
}

// wantEsc asserts before+text+after with text HTML-escaped (the page prints it so).
func wantEsc(t *testing.T, body, before, text, after string) {
	t.Helper()
	if !strings.Contains(body, before+template.HTMLEscapeString(text)+after) {
		t.Errorf("missing %q before and %q after %q", before, after, text)
	}
}

func TestTaxonomiesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	english := newContentRig(t).get(t, "owner-token", "/admin/settings/taxonomies?kind=category", "")
	for _, want := range []string{"Terms of kind category", "“Press” is removed from 1 entity. This cannot be undone.", "(level 2)"} {
		if !strings.Contains(english, want) {
			t.Errorf("English list misses %q", want)
		}
	}

	c, _ := pseudoEditorRig(t, nil)
	body := c.get(t, "owner-token", "/admin/settings/taxonomies?kind=category", "")
	wantAt(t, body, "<title>", "Taxonomies", " · Hatamoto")
	wantAt(t, body, `<nav class="hm-tabs" data-variant="sub" aria-label="`, "Kinds", `"`)
	caption := pl.T(msgTaxCaption, i18n.A("kind", "category"))
	wantEsc(t, body, `<caption class="hm-visually-hidden">`, caption, `</caption>`)
	wantEsc(t, body, `aria-label="`, caption, `" tabindex="0"`)
	wantAt(t, body, `<th scope="col" class="hm-col-title">`, "Name", `</th>`)
	wantAt(t, body, `<th scope="col">`, "Slug", `</th>`)
	wantAt(t, body, `<th scope="col" class="hm-table__right">`, "Entities", `</th>`)
	wantAt(t, body, `&amp;view=default" aria-current="page">`, "Default", `</a>`)
	wantAt(t, body, `&amp;view=seo">`, "SEO", `</a>`)
	wantAt(t, body, `<span>`, "New term", `</span></a>`)

	// the carried item: the row label of the second-level term, and the menu it names
	level := pl.T(msgTaxRowLevel, i18n.A("name", "Press"), i18n.A("n", "2"))
	wantEsc(t, body, `role="menu" aria-label="`, level, `"><a role="menuitem"`)
	pressMenu := body[strings.Index(body, `role="menu" aria-label="`+template.HTMLEscapeString(level)):]
	pressMenu = pressMenu[:strings.Index(pressMenu, "</div></td>")]
	wantAt(t, pressMenu, `/merge">`, "Merge", `</a>`)
	wantAt(t, pressMenu, `data-hm-danger>`, "Delete", `</a>`)
	wantAt(t, pressMenu, `role="menuitem" href="/admin/settings/taxonomies/terms/`+fid(32).String()+`">`, "Edit", `</a>`)
	one := pl.Plural(msgTaxDeleteWarning, 1, i18n.A("name", "Press")) + " " + pl.T(msgTaxCannotUndo)
	wantEsc(t, body, `data-hm-confirm="`, one, `" data-hm-confirm-label="`+template.HTMLEscapeString(P("Delete term"))+`"`)
	many := pl.Plural(msgTaxDeleteWarning, 0, i18n.A("name", "News")) + " " + pl.T(msgTaxChildrenMove) + " " + pl.T(msgTaxCannotUndo)
	wantEsc(t, body, `data-hm-confirm="`, many, `"`)
	if one == pl.Plural(msgTaxDeleteWarning, 2, i18n.A("name", "Press"))+" "+pl.T(msgTaxCannotUndo) {
		t.Error("the one and many confirm texts are the same")
	}
}

func TestTaxonomiesEmptyKindFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	c, tf := pseudoTermsRig(t)
	tf.fakeTerms.terms = nil
	body := c.get(t, "owner-token", "/admin/settings/taxonomies?kind=category", "")
	wantEsc(t, body, `<p class="hm-empty__title">`, pl.T(msgTaxEmptyTitle, i18n.A("kind", "category")), `</p>`)
	wantAt(t, body, `<p class="hm-muted">`, "Add the first one.", `</p>`)
}

func TestTermFormsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	form := func(t *testing.T, body string) {
		t.Helper()
		wantAt(t, body, `for="name">`, "Name", ` <span class="hm-field__req">`)
		wantAt(t, body, `for="slug">`, "Slug", `</label>`)
		wantAt(t, body, `id="slug-help">`, "Used in the address. Leave it empty to make one from the name.", `</p>`)
		wantAt(t, body, `for="kind">`, "Kind", `</label>`)
		wantAt(t, body, `for="parent">`, "Parent", `</label>`)
		wantAt(t, body, `id="parent-help">`, "Only for the kind chosen here.", `</p>`)
		wantAt(t, body, `<summary>`, "More options", `</summary>`)
		wantAt(t, body, `for="new_kind">`, "Or start a new kind", `</label>`)
		wantAt(t, body, `id="new_kind-help">`, "A short lower-case word such as genre. It exists as soon as its first term does.", `</p>`)
		wantAt(t, body, `for="description">`, "Description", `</label>`)
		wantAt(t, body, `<option value="" selected>`, "No parent (top level)", `</option>`)
	}

	t.Run("dialog and new page", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		list := c.get(t, "owner-token", "/admin/settings/taxonomies?kind=category", "")
		wantAt(t, list, `id="new-term-title">`, "New term", `</h2>`)
		wantAt(t, list, `<span>`, "Cancel", `</span>`)
		wantAt(t, list, `form="new-term-form"><span>`, "Add term", `</span>`)
		form(t, list)

		page := c.get(t, "owner-token", "/admin/settings/taxonomies/new?kind=category", "")
		wantAt(t, page, `<h1>`, "New term", `</h1>`)
		wantAt(t, page, `<a class="hm-btn hm-btn--secondary" href="/admin/settings/taxonomies?kind=category"><span>`, "Cancel", `</span></a>`)
		wantAt(t, page, `<button type="submit" class="hm-btn hm-btn--primary"><span>`, "Add term", `</span></button>`)
		form(t, page)
	})

	t.Run("create errors", func(t *testing.T) {
		t.Parallel()
		c, tf := pseudoTermsRig(t)
		post := func(name string) string {
			rec := c.post("/admin/settings/taxonomies/terms", url.Values{"kind": {"category"}, "name": {name}})
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("create status = %d", rec.Code)
			}
			return rec.Body.String()
		}
		empty := post("")
		wantEsc(t, empty, `<li><a href="#name">`, pl.T(msgCommonName)+": "+pl.T(msgTaxNameEmpty), `</a></li>`)
		if n := strings.Count(empty, template.HTMLEscapeString(pl.T(msgTaxNameEmpty))); n != 2 {
			t.Errorf("empty name message printed %d times, want 2 (summary and field)", n)
		}

		for _, tc := range []struct {
			err         error
			field       string
			label, text string
		}{
			{taxonomy.ErrTermSlugConflict, "slug", msgTaxSlug, msgTaxErrSlugTaken},
			{taxonomy.ErrTermParentInvalid, "parent", msgTaxParent, msgTaxErrParentLoop},
			{taxonomy.ErrTermParentNotFound, "parent", msgTaxParent, msgTaxErrParentGone},
			{taxonomy.ErrInvalidKind, "new_kind", msgTaxNewKind, msgTaxErrKind},
			{taxonomy.ErrInvalidName, "name", msgCommonName, msgTaxErrName},
			{taxonomy.ErrInvalidSlug, "slug", msgTaxSlug, msgTaxErrSlug},
			{taxonomy.ErrInvalidDescription, "description", msgCommonDescription, msgTaxErrDescription},
			{&taxonomy.SEOFieldError{Field: taxonomy.SEOFieldTitle}, "seo_title", msgSEOTitle, msgTaxErrSEOTitle},
			{&taxonomy.SEOFieldError{Field: taxonomy.SEOFieldDescription}, "seo_description", msgSEODescription, msgTaxErrSEODescription},
			{&taxonomy.SEOFieldError{Field: taxonomy.SEOFieldOGImage}, "seo_og_image", msgSEOSocialImage, msgTaxErrOGImage},
			{&taxonomy.SEOFieldError{Field: taxonomy.SEOFieldCanonical}, "seo_canonical", msgSEOCanonicalURL, msgSEOErrCanonical},
		} {
			tf.create = tc.err
			body := post("Zebra")
			wantEsc(t, body, `<li><a href="#`+tc.field+`">`, pl.T(tc.label)+": "+pl.T(tc.text), `</a></li>`)
		}
	})

	t.Run("term page", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		body := c.get(t, "owner-token", "/admin/settings/taxonomies/terms/"+fid(32).String(), "")
		wantEsc(t, body, "<title>", pl.T(msgTaxEditTitle, i18n.A("name", "Press")), " · Hatamoto")
		wantEsc(t, body, `<h1>`, pl.T(msgTaxEditTitle, i18n.A("name", "Press")), `</h1>`)
		wantAt(t, body, `<span class="hm-visually-hidden">`, "Kind:", ` </span>category</span>`)
		wantAt(t, body, `for="name">`, "Name", ` <span class="hm-field__req">`)
		wantAt(t, body, `for="slug">`, "Slug", `</label>`)
		wantEsc(t, body, `id="slug-help">`, i18ntest.Pseudo("Changing the slug or parent moves the term's page; the old address redirects."), `</p>`)
		wantAt(t, body, `for="parent">`, "Parent", `</label>`)
		wantAt(t, body, `for="description">`, "Description", `</label>`)
		wantAt(t, body, `id="seo-title">`, "Search appearance", `</h2>`)
		bar := body[strings.Index(body, `<div class="hm-savebar">`):]
		wantAt(t, bar, `<span>`, "Cancel", `</span></a>`)
		wantAt(t, bar, `/merge"><span>`, "Merge into another term", `</span></a>`)
		wantAt(t, bar, `hm-btn--primary"><span>`, "Save", `</span></button>`)
	})

	t.Run("term page errors", func(t *testing.T) {
		t.Parallel()
		c, tf := pseudoTermsRig(t)
		path := "/admin/settings/taxonomies/terms/" + fid(32).String()
		rec := c.post(path, url.Values{"name": {""}})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("save status = %d", rec.Code)
		}
		wantEsc(t, rec.Body.String(), `<li><a href="#name">`, pl.T(msgCommonName)+": "+pl.T(msgTaxNameEmpty), `</a></li>`)
		wantAt(t, rec.Body.String(), `<span class="hm-visually-hidden">`, "Kind:", ` </span>category</span>`)

		tf.update = &taxonomy.SEOFieldError{Field: taxonomy.SEOFieldTitle}
		rec = c.post(path, url.Values{"name": {"Press"}, "slug": {"press"}})
		wantEsc(t, rec.Body.String(), `<li><a href="#seo_title">`, pl.T(msgSEOTitle)+": "+pl.T(msgTaxErrSEOTitle), `</a></li>`)
	})
}

func TestTermMergeDeleteFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	base := "/admin/settings/taxonomies"
	press, news := fid(32).String(), fid(31).String()
	name := i18n.A("name", "Press")

	t.Run("merge page", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		body := c.get(t, "owner-token", base+"/terms/"+press+"/merge", "")
		title := pl.T(msgTaxMergeTitle, name)
		wantEsc(t, body, "<title>", title, " · Hatamoto")
		wantEsc(t, body, `<h1>`, title, `</h1>`)
		wantEsc(t, body, `<p class="hm-muted">`, i18n.Format(i18ntest.Pseudo("Everything tagged “{name}” is tagged with the term you choose instead, then “{name}” is deleted. This cannot be undone."), name), `</p>`)
		wantAt(t, body, `<p class="hm-callout__title">`, "This cannot be undone", `</p>`)
		// the term has one entity: the one form of the warning
		wantEsc(t, body, `<div class="hm-callout__body">`, pl.Plural(msgTaxMergeWarning, 1, name), `</div>`)
		wantAt(t, body, `for="into">`, "Merge into", ` <span class="hm-field__req">`)
		wantAt(t, body, `<option value="" selected>`, "Choose a term", `</option>`)
		wantAt(t, body, `<a class="hm-btn hm-btn--secondary" href="/admin/settings/taxonomies?kind=category"><span>`, "Cancel", `</span></a>`)
		wantAt(t, body, `<button type="submit" class="hm-btn hm-btn--danger"><span>`, "Merge terms", `</span></button>`)

		news0 := c.get(t, "owner-token", base+"/terms/"+news+"/merge", "")
		wantEsc(t, news0, `<div class="hm-callout__body">`, pl.Plural(msgTaxMergeWarning, 0, i18n.A("name", "News")), `</div>`)
	})

	t.Run("merge errors", func(t *testing.T) {
		t.Parallel()
		c, tf := pseudoTermsRig(t)
		for _, tc := range []struct {
			form url.Values
			text string
			fail error
			on   string
		}{
			{url.Values{}, msgTaxMergeChoose, nil, press},
			{url.Values{"into": {fid(999).String()}}, msgTaxMergeGone, nil, press},
			{url.Values{"into": {press}}, msgTaxMergeChildren, nil, news},
			{url.Values{"into": {fid(33).String()}}, msgTaxMergeKind, taxonomy.ErrMergeKind, press},
		} {
			tf.merge = tc.fail
			rec := c.post(base+"/terms/"+tc.on+"/merge", tc.form)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("merge %s status = %d", tc.text, rec.Code)
			}
			body := rec.Body.String()
			wantEsc(t, body, `<li><a href="#into">`, pl.T(msgTaxMergeInto)+": "+pl.T(tc.text), `</a></li>`)
			if n := strings.Count(body, template.HTMLEscapeString(pl.T(tc.text))); n != 2 {
				t.Errorf("%s printed %d times, want 2 (summary and field)", tc.text, n)
			}
		}
	})

	t.Run("delete confirm", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		body := c.get(t, "owner-token", base+"/terms/"+press+"/delete", "")
		wantEsc(t, body, `<h1>`, pl.T(msgTaxDeleteTitle, name), `</h1>`)
		wantEsc(t, body, `<p>`, pl.T(msgTaxDeleteMessage), `</p>`)
		wantAt(t, body, `hm-btn--danger"><span>`, "Delete term", `</span></button>`)
	})

	t.Run("flashes", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoTermsRig(t)
		flash := func(path string, form url.Values) string {
			rec := c.post(path, form)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("POST %s = %d", path, rec.Code)
			}
			return flashOfRedirect(t, c.a, rec)
		}
		if got, want := flash(base+"/terms", url.Values{"kind": {"category"}, "name": {"Zebra"}}), pl.T(msgTaxAdded, i18n.A("name", "Zebra")); got != want {
			t.Errorf("created flash = %q, want %q", got, want)
		}
		if got, want := flash(base+"/terms/"+press, url.Values{"name": {"Press"}, "slug": {"press"}}), pl.T(msgTaxSaved); got != want {
			t.Errorf("saved flash = %q, want %q", got, want)
		}
		if got, want := flash(base+"/terms/"+press+"/merge", url.Values{"into": {news}}), pl.T(msgTaxMerged, name, i18n.A("into", "News")); got != want {
			t.Errorf("merged flash = %q, want %q", got, want)
		}
		if got, want := flash(base+"/terms/"+fid(33).String()+"/delete", url.Values{}), pl.T(msgTaxDeleted, i18n.A("name", "Go")); got != want {
			t.Errorf("deleted flash = %q, want %q", got, want)
		}

	})

	t.Run("move flashes", func(t *testing.T) {
		t.Parallel()
		// News is the only top-level category and Press sits under it
		c, tf := pseudoTermsRig(t)
		flash := func(id string, op string) string {
			rec := c.post(base+"/terms/"+id+"/move", url.Values{"op": {op}})
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("move %s = %d", op, rec.Code)
			}
			return flashOfRedirect(t, c.a, rec)
		}
		if got, want := flash(news, "up"), pl.T(msgOrderCannotMove, i18n.A("name", "News")); got != want {
			t.Errorf("cannot-move flash = %q, want %q", got, want)
		}
		tf.move = taxonomy.ErrTermNotFound
		if got, want := flash(press, "outdent"), pl.T(msgOrderNotMoved, name, i18n.A("reason", sentence(taxonomy.ErrTermNotFound.Error()))); got != want {
			t.Errorf("not-moved flash = %q, want %q", got, want)
		}
		tf.move = nil
		if got, want := flash(press, "outdent"), pl.T(msgOrderMoved, name, i18n.A("pos", "2"), i18n.A("total", "3")); got != want {
			t.Errorf("moved flash = %q, want %q", got, want)
		}
	})

	t.Run("error pages", func(t *testing.T) {
		t.Parallel()
		c, tf := pseudoTermsRig(t)
		body := func(method, path string, form url.Values) string {
			return c.do(method, path, "owner-token", form, nil).Body.String()
		}
		missing := "That term does not exist or was deleted."
		for _, path := range []string{base + "/terms/nope", base + "/terms/" + fid(998).String(), base + "/terms/nope/merge"} {
			b := body("GET", path, nil)
			wantErrorPage(t, b, "Term not found", missing)
			wantAt(t, b, `href="/admin/settings/taxonomies"><span>`, "Back to taxonomies", `</span>`)
		}
		wantErrorPage(t, body("POST", base+"/terms/nope/move", url.Values{"op": {"up"}}), "Term not found", missing)

		for _, tc := range []struct {
			text string
			set  func()
			run  func() string
		}{
			{"The terms could not be loaded.", func() { tf.list = http.ErrAbortHandler }, func() string { return body("GET", base, nil) }},
			{"The terms could not be loaded.", func() {}, func() string { return body("GET", base+"/new", nil) }},
			{"The term could not be loaded.", func() { tf.list, tf.get = nil, http.ErrAbortHandler }, func() string { return body("GET", base+"/terms/"+press, nil) }},
			{"The term could not be created.", func() { tf.get, tf.create = nil, http.ErrAbortHandler }, func() string {
				return body("POST", base+"/terms", url.Values{"kind": {"category"}, "name": {"Q"}})
			}},
			{"The term could not be saved.", func() { tf.create, tf.update = nil, http.ErrAbortHandler }, func() string {
				return body("POST", base+"/terms/"+press, url.Values{"name": {"Press"}, "slug": {"press"}})
			}},
			{"The terms could not be merged.", func() { tf.update, tf.merge = nil, http.ErrAbortHandler }, func() string {
				return body("POST", base+"/terms/"+press+"/merge", url.Values{"into": {news}})
			}},
			{"The term could not be deleted.", func() { tf.merge, tf.del = nil, http.ErrAbortHandler }, func() string { return body("POST", base+"/terms/"+press+"/delete", nil) }},
		} {
			tc.set()
			wantErrorPage(t, tc.run(), "Something went wrong", tc.text)
		}
		tf.list = http.ErrAbortHandler
		wantErrorPage(t, body("POST", base+"/terms/"+news+"/move", url.Values{"op": {"down"}}), "Something went wrong", "The terms could not be loaded.")
	})

	t.Run("unavailable", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) { c.a.deps.Content.Terms = nil })
		for _, tc := range []struct{ method, path string }{{"GET", base}, {"GET", base + "/new"}, {"POST", base + "/terms"}} {
			wantErrorPage(t, c.do(tc.method, tc.path, "owner-token", url.Values{"name": {"x"}}, nil).Body.String(), "Not available", "Taxonomies is not available on this server.")
		}
	})
}
