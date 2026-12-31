package admin

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/taxonomy"
)

// seoLoadFails fails the second GetEntity, the re-read of a retried save.
type seoLoadFails struct {
	*racingEntities
	gets int
}

func (s *seoLoadFails) GetEntity(ctx context.Context, id uuid.UUID) (*entity.Entity, error) {
	s.gets++
	if s.gets > 1 {
		return nil, http.ErrAbortHandler
	}
	return s.racingEntities.GetEntity(ctx, id)
}

func TestSEOViewsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	save := `data-hm-seobulk-save=""><span>` + P("Save") + `</span></button></form>`

	t.Run("terms", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, func(c *contentRig) {
			c.terms.terms[1].SEO = &taxonomy.TermSEO{MetaTitle: "Press room", MetaDescription: "All the press"}
			c.a.deps.SEO = staticSEO{set: seo.Settings{Separator: "|"}}
		})
		body := c.get(t, "owner-token", termsBase+"?kind=category&view=seo", "")
		caption := pl.T(msgTaxSEOCaption, i18n.A("kind", "category"))
		wantEsc(t, body, `<caption class="hm-visually-hidden">`, caption, `</caption>`)
		wantAt(t, body, `<th scope="col" class="hm-col-title">`, "Term", `</th>`)
		wantAt(t, body, `<th scope="col">`, "SEO title", `</th>`)
		wantAt(t, body, `<th scope="col">`, "Description", `</th>`)
		wantAt(t, body, `<th scope="col">`, "Noindex", `</th>`)
		wantAt(t, body, `<th scope="col">`, "Save", `</th>`)
		id := fid(32).String()
		name := i18n.A("name", "Press")
		wantEsc(t, body, `for="seo-`+id+`-title">`, pl.T(msgSEOListTitleFor, name), `</label>`)
		wantEsc(t, body, `for="seo-`+id+`-description">`, pl.T(msgSEOListDescriptionFor, name), `</label>`)
		wantEsc(t, body, `<span class="hm-visually-hidden">`, pl.T(msgSEOListNoindexFor, name), `</span></label>`)
		wantAt(t, body, `<span class="hm-be__count-msg">`, "Title is too short.", `</span>`)
		wantAt(t, body, `<span class="hm-be__count-msg">`, "Description is too short.", `</span>`)
		if n := strings.Count(body, save); n != 2 {
			t.Errorf("pack Save buttons = %d, want 2 (one per term)", n)
		}
	})

	t.Run("entries", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		r.seedAttrs(80, `{"content":"<p>Hi</p>","meta_title":"Short","seo":{"focus_keyword":"go servers"}}`)
		pseudoDefault(t, r.rig)
		body := r.get(t, "owner-token", "/admin/entities?view=seo", "")
		wantAt(t, body, `&amp;view=seo">`, "Name", `<svg`)
		wantAt(t, body, `<th scope="col">`, "SEO title", `</th>`)
		wantAt(t, body, `<th scope="col">`, "Description", `</th>`)
		wantAt(t, body, `<th scope="col">`, "Keyword", `</th>`)
		wantAt(t, body, `<th scope="col">`, "Noindex", `</th>`)
		wantAt(t, body, `<th scope="col">`, "Save", `</th>`)
		name := i18n.A("name", "Go servers")
		id := r.ent.ID.String()
		wantEsc(t, body, `for="seo-`+id+`-title">`, pl.T(msgSEOListTitleFor, name), `</label>`)
		wantEsc(t, body, `for="seo-`+id+`-description">`, pl.T(msgSEOListDescriptionFor, name), `</label>`)
		wantEsc(t, body, `for="seo-`+id+`-keyword">`, pl.T(msgSEOListKeywordFor, name), `</label>`)
		wantEsc(t, body, `<span class="hm-visually-hidden">`, pl.T(msgSEOListNoindexFor, name), `</span></label>`)
		wantAt(t, body, `<span class="hm-be__count-msg">`, "Title is too short.", `</span>`)
		if !strings.Contains(body, save) {
			t.Error("the row Save button is not in the pack language")
		}
	})
}

func TestSEOInlineRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	t.Run("terms", func(t *testing.T) {
		t.Parallel()
		c, tf := pseudoTermsRig(t)
		c.terms.terms[1].SEO = &taxonomy.TermSEO{MetaTitle: "Press room"}
		name := i18n.A("name", "Press")

		rec := c.termSEOPost(32, "owner-token", url.Values{"title": {"Nine"}, "orig_title": {"Press room"}}, true)
		r := decodeSEOReply(t, rec)
		if rec.Code != 200 || r.Message != pl.T(msgSEOListSaved, name) {
			t.Errorf("saved = %d %q", rec.Code, r.Message)
		}
		if got := r.Counters["title"].Msg; got != pl.T(msgSEOListTitleShort) {
			t.Errorf("counter = %q", got)
		}
		rec = c.termSEOPost(32, "owner-token", url.Values{"title": {"Mine"}, "orig_title": {"Old"}}, true)
		if r = decodeSEOReply(t, rec); rec.Code != 409 || r.Message != pl.T(msgSEOListConflict, i18n.A("fields", "title")) {
			t.Errorf("conflict = %d %q", rec.Code, r.Message)
		}
		rec = c.termSEOPost(32, "owner-token", url.Values{"title": {"Mine"}, "orig_title": {"Old"}}, false)
		if got := flashOfRedirect(t, c.a, rec); got != pl.T(msgSEOListConflict, i18n.A("fields", "title")) {
			t.Errorf("no-JS conflict flash = %q", got)
		}

		// the field error is the pack's own sentence: no stop or capital added to it
		tf.update = &taxonomy.SEOFieldError{Field: taxonomy.SEOFieldTitle}
		rec = c.termSEOPost(32, "owner-token", url.Values{"title": {"Ten"}, "orig_title": {"Nine"}}, true)
		reason := pl.T(msgTaxErrSEOTitle)
		want := pl.T(msgTaxSEOFieldError, i18n.A("reason", reason))
		if r = decodeSEOReply(t, rec); rec.Code != 422 || r.Message != want {
			t.Errorf("field error = %d %q, want %q", rec.Code, r.Message, want)
		}
		if want == sentence(reason) {
			t.Errorf("the pack reason was passed through sentence(): %q", want)
		}
		tf.update = http.ErrAbortHandler
		wantErrorPage(t, c.termSEOPost(32, "owner-token", url.Values{"title": {"Ten"}, "orig_title": {"Nine"}}, true).Body.String(), "Something went wrong", "The term could not be saved.")
		tf.update = taxonomy.ErrTermNotFound
		wantErrorPage(t, c.termSEOPost(32, "owner-token", url.Values{"title": {"Ten"}, "orig_title": {"Nine"}}, true).Body.String(), "Term not found", "That term does not exist or was deleted.")
	})

	t.Run("entries", func(t *testing.T) {
		t.Parallel()
		c, _ := pseudoEditorRig(t, nil)
		name := i18n.A("name", "Alpha service")

		rec := c.seoPost(11, "owner-token", url.Values{"title": {"Alpha for search"}, "orig_title": {""}}, true)
		if r := decodeSEOReply(t, rec); rec.Code != 200 || r.Message != pl.T(msgSEOListSaved, name) {
			t.Errorf("saved = %d %q", rec.Code, r.Message)
		}
		rec = c.seoPost(11, "owner-token", url.Values{"title": {"Alpha two"}, "orig_title": {"Alpha for search"}}, false)
		if got := flashOfRedirect(t, c.a, rec); got != pl.T(msgSEOListSaved, name) {
			t.Errorf("no-JS flash = %q", got)
		}
		for _, tc := range []struct {
			form url.Values
			want string
		}{
			{url.Values{"title": {strings.Repeat("x", 300)}, "orig_title": {"Alpha two"}}, pl.T(msgSEOListTitleMax, i18n.A("n", "255"))},
			{url.Values{"description": {strings.Repeat("x", 600)}, "orig_description": {""}}, pl.T(msgSEOListDescriptionMax, i18n.A("n", "500"))},
		} {
			rec = c.seoPost(11, "owner-token", tc.form, true)
			if r := decodeSEOReply(t, rec); rec.Code != 422 || r.Message != tc.want {
				t.Errorf("length = %d %q, want %q", rec.Code, r.Message, tc.want)
			}
		}
		c.seedAttrs(11, `{"meta_title":"Theirs"}`)
		rec = c.seoPost(11, "owner-token", url.Values{"title": {"Mine"}, "orig_title": {""}}, true)
		if r := decodeSEOReply(t, rec); rec.Code != 409 || r.Message != pl.T(msgSEOListConflict, i18n.A("fields", "title")) {
			t.Errorf("conflict = %d %q", rec.Code, r.Message)
		}

		race := &racingEntities{fakeEntities: c.ents, races: 3}
		c.a.deps.Content.Entities = race
		rec = c.seoPost(11, "owner-token", url.Values{"title": {"Forced"}, "orig_title": {"Theirs"}}, true)
		if r := decodeSEOReply(t, rec); rec.Code != 409 || r.Message != pl.T(msgEntitiesSEOChanged) {
			t.Errorf("retries = %d %q", rec.Code, r.Message)
		}
		race.races = 1
		c.a.deps.Content.Entities = &seoLoadFails{racingEntities: race}
		rec = c.seoPost(11, "owner-token", url.Values{"title": {"Forced"}, "orig_title": {"Theirs"}}, true)
		if r := decodeSEOReply(t, rec); rec.Code != 500 || r.Message != pl.T(msgEntitiesEntryLoadFail) {
			t.Errorf("load = %d %q", rec.Code, r.Message)
		}
	})
}

func TestSEOCounterFollowsLanguage(t *testing.T) {
	t.Parallel()
	pl, en := pseudoL(t), adminEnglish()
	for _, tc := range []struct {
		field         string
		n             int
		id            string
		english, pack string
	}{
		{seoFieldTitle, 0, "", "", ""},
		{seoFieldTitle, 10, msgSEOListTitleShort, "Title is too short.", pl.T(msgSEOListTitleShort)},
		{seoFieldTitle, 40, msgSEOListTitleLonger, "Title could be longer.", pl.T(msgSEOListTitleLonger)},
		{seoFieldTitle, 55, "", "", ""},
		{seoFieldTitle, 70, msgSEOListTitleCut, "Title may be cut off in results.", pl.T(msgSEOListTitleCut)},
		{seoFieldDescription, 0, "", "", ""},
		{seoFieldDescription, 30, msgSEOListDescriptionShort, "Description is too short.", pl.T(msgSEOListDescriptionShort)},
		{seoFieldDescription, 100, msgSEOListDescriptionLong, "Description could be longer.", pl.T(msgSEOListDescriptionLong)},
		{seoFieldDescription, 150, "", "", ""},
		{seoFieldDescription, 170, msgSEOListDescriptionCut, "Description may be cut off in results.", pl.T(msgSEOListDescriptionCut)},
	} {
		text := strings.Repeat("x", tc.n)
		if got := seoCounter(en, tc.field, text).Msg; got != tc.english {
			t.Errorf("%s %d English = %q, want %q", tc.field, tc.n, got, tc.english)
		}
		if got := seoCounter(pl, tc.field, text).Msg; got != tc.pack || (tc.id != "" && got == tc.english) {
			t.Errorf("%s %d pack = %q, want %q", tc.field, tc.n, got, tc.pack)
		}
	}
}

func TestKindTabsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)

	c, _ := pseudoEditorRig(t, func(c *contentRig) {
		c.terms.terms = append(c.terms.terms,
			&taxonomy.Term{ID: fid(77), Kind: "tag", Name: "Go", Slug: "go"},
			&taxonomy.Term{ID: fid(78), Kind: "genre", Name: "Jazz", Slug: "jazz"})
	})
	body := c.get(t, "owner-token", termsBase+"?kind=category", "")
	wantEsc(t, body, `aria-current="page">`, pl.T(msgTaxKindCategory), ` <span class="hm-tabs__count">`)
	wantEsc(t, body, `kind=tag">`, pl.T(msgCommonTags), ` <span class="hm-tabs__count">`)
	if !strings.Contains(body, `kind=genre">Genres <span class="hm-tabs__count">`) {
		t.Error("a custom kind keeps its English tab name")
	}
	if pl.T(msgTaxKindCategory) == "Categories" || pl.T(msgCommonTags) == "Tags" {
		t.Error("the pack does not translate the built-in kind names")
	}
}

func TestEditCellSaveIsEnglishWithoutLocalizer(t *testing.T) {
	t.Parallel()
	if got := adminLocalizerOf(&ui.EditCell{}).T("admin.common.save"); got != "Save" {
		t.Errorf("zero L = %q, want English", got)
	}
	pl := pseudoL(t)
	if got := adminLocalizerOf(ui.EditCell{L: pl}).T("admin.common.save"); got != pl.T(msgCommonSave) || got == "Save" {
		t.Errorf("pack L = %q", got)
	}
	if got := adminLocalizerOf((*ui.EditCell)(nil)).T("admin.common.save"); got != "Save" {
		t.Errorf("nil cell = %q", got)
	}
}
