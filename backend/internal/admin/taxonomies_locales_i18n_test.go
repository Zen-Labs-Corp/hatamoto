package admin

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/taxonomy"
)

const termsBase = "/admin/settings/taxonomies"

func TestTermLanguagesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	c, tg, id := termLocalesRig(t, "en", "pt-BR", "de-DE")
	pseudoDefault(t, c.rig)
	tid := c.terms.terms[0].ID
	path := termsBase + "/terms/" + id
	pt := []i18n.Arg{i18n.A("language", "Brazilian Portuguese"), i18n.A("tag", "pt-BR")}

	// no locale yet
	body := c.get(t, "owner-token", path, "")
	wantAt(t, body, `<h2 id="term-locales-h">`, "Languages", `</h2>`)
	wantAt(t, body, `for="term-locale">`, "Locale", `</label>`)
	wantAt(t, body, `id="term-locale-help">`, "The language this term is for.", `</p>`)
	wantAt(t, body, `<option value="" selected>`, "All locales", `</option>`)
	wantAt(t, body, `hm-btn--secondary"><span>`, "Save locale", `</span></button></footer></form>`)
	wantAt(t, body, `<p class="hm-muted">`, "Set a locale first to create copies in other languages.", `</p>`)

	// a locale and no copy yet: the table, the Create dialogs and the link form
	tg.locales[tid] = "en"
	tg.candidates = []taxonomy.TermMember{{ID: uuid.New(), Locale: "de-DE", Name: "Anleitungen"}}
	body = c.get(t, "owner-token", path, "")
	caption := pl.T(msgTaxCopiesCaption, i18n.A("name", "News"))
	wantEsc(t, body, `<caption class="hm-visually-hidden">`, caption, `</caption>`)
	wantEsc(t, body, `role="region" aria-label="`, caption, `" tabindex="0"`)
	wantAt(t, body, `<th scope="col" class="hm-col-title">`, "Language", `</th>`)
	wantAt(t, body, `<th scope="col">`, "Term", `</th>`)
	wantAt(t, body, `hm-badge__dot" aria-hidden="true"></span>`, "This term", `</span>`)
	wantAt(t, body, `<td data-label="`+P("Term")+`">`, "no copy", `</td>`)
	wantEsc(t, body, `aria-label="`, pl.T(msgTaxCreateAria, pt...), `" data-hm-open="create-term-copy-pt-BR"><span>`+P("Create")+`</span>`)
	wantAt(t, body, `for="term-link">`, "Link an existing term", `</label>`)
	wantAt(t, body, `<option value="">`, "Pick a term", `</option>`)
	wantEsc(t, body, `>`, pl.T(msgTaxLinkOption, i18n.A("name", "Anleitungen"), i18n.A("tag", "de-DE")), `</option>`)
	wantAt(t, body, `hm-btn--secondary"><span>`, "Link term", `</span></button></footer></form>`)
	wantEsc(t, body, `<p class="hm-muted">`, P("Used when a page is copied to another locale: the copy gets the term's copy in that locale, else this term."), `</p>`)
	wantEsc(t, body, `id="create-term-copy-pt-BR-title">`, pl.T(msgTaxCopyTitle, i18n.A("tag", "pt-BR")), `</h2>`)
	wantAt(t, body, `id="create-term-copy-pt-BR-desc">`, "Creates a linked copy of this term.", `</p>`)
	wantAt(t, body, `for="tcopy-pt-BR-name">`, "Name", ` <span class="hm-field__req">`)
	wantAt(t, body, `for="tcopy-pt-BR-slug">`, "Slug", ` <span class="hm-field__req">`)
	wantAt(t, body, `<span>`, "Cancel", `</span></button><button type="submit" class="hm-btn hm-btn--primary" form="tcopy-pt-BR-form"><span>`+P("Create copy")+`</span>`)

	// a linked copy: Open and Unlink
	tg.members[tid] = []taxonomy.TermMember{{ID: tid, Locale: "en", Name: "News"}, {ID: uuid.New(), Locale: "pt-BR", Name: "Guias"}}
	body = c.get(t, "owner-token", path, "")
	wantEsc(t, body, `aria-label="`, pl.T(msgTaxOpenAria, pt...), `"><span>`+P("Open")+`</span>`)
	wantEsc(t, body, `aria-label="`, pl.T(msgTaxUnlinkAria, pt...), `" data-hm-confirm="`)
	wantEsc(t, body, `data-hm-confirm="`, pl.T(msgTaxUnlinkConfirm), `"`)
	wantEsc(t, body, `data-hm-confirm-label="`, pl.T(msgTaxUnlink), `"`)
	lacks(t, body, `for="term-link"`)
}

func TestTermCopyPagesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	c, tg, id := termLocalesRig(t, "en", "pt-BR")
	pseudoDefault(t, c.rig)
	path := termsBase + "/terms/" + id
	title := pl.T(msgTaxCopyTitle, i18n.A("tag", "pt-BR"))

	body := c.get(t, "owner-token", path+"/copy/new?locale=pt-BR", "")
	wantEsc(t, body, `<h1>`, title, `</h1>`)
	wantEsc(t, body, `<h2 class="hm-card__title" id="create-term-copy-title">`, title, `</h2>`)
	wantAt(t, body, `</h2><p class="hm-muted">`, "Creates a linked copy of this term in this language.", `</p>`)
	wantAt(t, body, `for="tcopy-pt-BR-name">`, "Name", ` <span class="hm-field__req">`)
	wantAt(t, body, `for="tcopy-pt-BR-slug">`, "Slug", ` <span class="hm-field__req">`)
	wantAt(t, body, `<a class="hm-btn hm-btn--secondary" href="`+path+`"><span>`, "Cancel", `</span></a>`)
	wantAt(t, body, `hm-btn--primary"><span>`, "Create copy", `</span></button>`)
	wantAt(t, body, `aria-current="page">`, "Create copy", `</`)

	// a refused copy: the summary reads the pack labels and the pack field errors
	tg.locales[c.terms.terms[0].ID] = "en"
	tg.err = taxonomy.ErrInvalidName
	rec := c.post(path+"/copy", url.Values{"locale": {"pt-BR"}, "name": {""}, "slug": {"x"}})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("copy 422 = %d", rec.Code)
	}
	wantEsc(t, rec.Body.String(), `<li><a href="#tcopy-pt-BR-name">`, pl.T(msgCommonName)+": "+pl.T(msgTaxErrName), `</a></li>`)
	tg.err = taxonomy.ErrInvalidSlug
	rec = c.post(path+"/copy", url.Values{"locale": {"pt-BR"}, "name": {"N"}, "slug": {"!!"}})
	wantEsc(t, rec.Body.String(), `<li><a href="#tcopy-pt-BR-slug">`, pl.T(msgTaxSlug)+": "+pl.T(msgTaxErrSlug), `</a></li>`)
	wantAt(t, rec.Body.String(), `<span>`, "Create copy", `</span></button>`)
}

func TestTermLocaleRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	c, tg, id := termLocalesRig(t, "en", "pt-BR")
	pseudoDefault(t, c.rig)
	tid := c.terms.terms[0].ID
	path := termsBase + "/terms/" + id
	tag := i18n.A("tag", "pt-BR")

	flash := func(name, p string, form url.Values, want string) {
		t.Helper()
		rec := c.post(p, form)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("%s = %d", name, rec.Code)
		}
		if got := flashOfRedirect(t, c.a, rec); got != want {
			t.Errorf("%s flash = %q, want %q", name, got, want)
		}
	}
	other := uuid.NewString()
	flash("locale ok", path+"/locale", url.Values{"locale": {"en"}}, pl.T(msgTaxLocaleSaved))
	flash("locale bad", path+"/locale", url.Values{"locale": {"zz"}}, pl.T(msgTaxPickLocale))
	flash("copy bad locale", path+"/copy", url.Values{"locale": {"zz"}}, pl.T(msgTaxPickLocale))
	flash("copy created", path+"/copy", url.Values{"locale": {"pt-BR"}, "name": {"N"}, "slug": {"n"}}, pl.T(msgTaxCopyCreated, tag))
	flash("link bad", path+"/link", url.Values{"term": {"x"}}, pl.T(msgTaxPickLink))
	flash("link ok", path+"/link", url.Values{"term": {other}}, pl.T(msgTaxLinked))
	flash("unlink bad", path+"/unlink", url.Values{"term": {"x"}}, pl.T(msgTaxPickUnlink))
	flash("unlink stranger", path+"/unlink", url.Values{"term": {other}}, pl.T(msgTaxNotLinked))
	flash("unlink ok", path+"/unlink", url.Values{"term": {tid.String()}}, pl.T(msgTaxUnlinked))

	for _, tc := range []struct {
		name, path string
		form       url.Values
		err        error
		want       string
	}{
		{"locale taken", "/locale", url.Values{"locale": {"en"}}, taxonomy.ErrTermLocaleTaken, pl.T(msgTaxLocaleTaken)},
		{"locale grouped", "/locale", url.Values{"locale": {"en"}}, taxonomy.ErrTermGroupInvalid, pl.T(msgTaxLocaleGrouped)},
		{"locale fails", "/locale", url.Values{"locale": {"en"}}, http.ErrAbortHandler, pl.T(msgTaxLocaleFail)},
		{"copy taken", "/copy", url.Values{"locale": {"pt-BR"}, "name": {"N"}, "slug": {"n"}}, taxonomy.ErrTermLocaleTaken, pl.T(msgTaxCopyTaken, tag)},
		{"link refused", "/link", url.Values{"term": {other}}, http.ErrAbortHandler, pl.T(msgTaxLinkRefused)},
		{"unlink gone", "/unlink", url.Values{"term": {tid.String()}}, taxonomy.ErrTermNotFound, pl.T(msgTaxUnlinkGone)},
	} {
		tg.err = tc.err
		flash(tc.name, path+tc.path, tc.form, tc.want)
	}
	tg.err = nil
	tg.locales[tid] = ""
	flash("set locale first", path+"/copy", url.Values{"locale": {"pt-BR"}, "name": {"N"}, "slug": {"n"}}, pl.T(msgTaxSetLocaleFirst))

	// the no-JS unlink confirmation
	body := c.get(t, "owner-token", path+"/unlink?term="+other, "")
	wantEsc(t, body, `<h1>`, pl.T(msgTaxUnlinkTitle, i18n.A("name", "News")), `</h1>`)
	wantEsc(t, body, `<div class="hm-card__body"><p>`, pl.T(msgTaxUnlinkConfirm), `</p>`)
	wantAt(t, body, `hm-btn--danger"><span>`, "Unlink", `</span></button>`)

	// error pages
	b := c.do("GET", path+"/copy/new?locale=xx", "owner-token", nil, nil).Body.String()
	wantErrorPage(t, b, "Locale not found", "That locale does not exist or was deleted.")
	wantAt(t, b, `href="`+path+`"><span>`, "Back to the term", `</span>`)
	tg.locales[tid] = "en"
	tg.err = http.ErrAbortHandler
	wantErrorPage(t, c.post(path+"/copy", url.Values{"locale": {"pt-BR"}, "name": {"N"}, "slug": {"n"}}).Body.String(), "Something went wrong", "The copy could not be created.")
	wantErrorPage(t, c.post(path+"/unlink", url.Values{"term": {other}}).Body.String(), "Something went wrong", "The term could not be unlinked.")
	tg.err = nil
	tg.members[tid] = []taxonomy.TermMember{{ID: tid, Locale: "en"}}
	tg.err = http.ErrAbortHandler
	wantErrorPage(t, c.post(path+"/unlink", url.Values{"term": {tid.String()}}).Body.String(), "Something went wrong", "The term could not be unlinked.")

	// one language only: the term gate is the term 404
	one, _, oneID := termLocalesRig(t)
	pseudoDefault(t, one.rig)
	nb := one.do("GET", termsBase+"/terms/"+oneID+"/copy/new?locale=en", "owner-token", nil, nil).Body.String()
	wantErrorPage(t, nb, "Term not found", "That term does not exist or was deleted.")
	if !strings.Contains(nb, termsBase) {
		t.Error("the term 404 has no way back")
	}
}
