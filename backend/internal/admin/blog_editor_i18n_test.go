package admin

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

func TestBlogEditorFollowUpsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo

	r := newBlogRig(t)
	pseudoDefault(t, r.rig)
	f := r.form(t)
	f.Set("_op", "publish")
	rec := r.post(r.path(), f)
	if rec.Code != 303 || r.stored().Status != entity.StatusPublished {
		t.Fatalf("publish: %d %s", rec.Code, r.stored().Status)
	}
	if got := flashText(t, rec); got != P("Saved and published.") {
		t.Errorf("publish flash = %q", got)
	}

	f = r.form(t)
	f.Set("content", "<p>Edited</p>")
	f.Set("_op", "save")
	rec = r.post(r.path(), f)
	if rec.Code != 303 {
		t.Fatalf("update: %d", rec.Code)
	}
	if got := flashText(t, rec); got != P("Updated.") {
		t.Errorf("update flash = %q", got)
	}

	body := r.get(t, "owner-token", r.path(), "")
	if want := `data-hm-confirm-label="` + escaped("Delete entity") + `"`; !strings.Contains(body, want) {
		t.Errorf("missing %q", want)
	}
	wantAt(t, body, `data-hm-danger>`, "Delete", `</a>`)
}

func TestBlogEditorGoTextFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	t.Run("page", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		r.withAccessOptions(fakeAccessOptions, true)
		body := r.get(t, "owner-token", r.path(), "")
		wantTitle := "<title>" + template.HTMLEscapeString(pl.T(msgBlogWrite, i18n.A("name", "Go servers")))
		if !strings.Contains(body, wantTitle) {
			t.Errorf("missing title %q", wantTitle)
		}
		wantAt(t, body, `id="be-tab-post" aria-controls="be-tabpanel-post" aria-selected="true" tabindex="0">`, "Post", `</button>`)
		wantAt(t, body, `id="be-tab-seo" aria-controls="be-tabpanel-seo" aria-selected="false" tabindex="-1">`, "SEO and AEO", `</button>`)
		wantAt(t, body, `<span>`, "Specific tiers", `</span>`)
		wantAt(t, body, `<span>`, "Public", `</span>`)
		if got := draftNounT(pl, r.postSch); got != P("post") {
			t.Errorf("noun = %q", got)
		}
	})

	t.Run("access note", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		r.ents.ents[r.ent.ID].Attributes = []byte(`{"content":"x","access":{"level":"members"}}`)
		r.withAccessOptions(AccessOptions{}, false)
		body := r.get(t, "owner-token", r.path(), "")
		if want := template.HTMLEscapeString(pl.T(msgBlogAccessNote, i18n.A("level", "members"))); !strings.Contains(body, want) {
			t.Errorf("missing access note %q", want)
		}
	})

	t.Run("fields title", func(t *testing.T) {
		t.Parallel()
		r, ep := newEpisodeRig(t)
		pseudoDefault(t, r.rig)
		body := r.get(t, "owner-token", "/admin/entities/"+ep.ID.String()+"/edit", "")
		if want := template.HTMLEscapeString(pl.T(msgBlogDetailsTitle, i18n.A("name", "Episode"))); !strings.Contains(body, want) {
			t.Errorf("missing details title %q", want)
		}
	})

	t.Run("conflict and summary label", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		f := r.form(t)
		f.Set("_op", "save")
		f.Set("version", "99")
		rec := r.post(r.path(), f)
		if rec.Code != http.StatusConflict {
			t.Fatalf("stale save: %d", rec.Code)
		}
		if want := template.HTMLEscapeString(pl.T(msgEntitiesStale, i18n.A("current", "1"), i18n.A("posted", "99"))); !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing conflict text %q", want)
		}
		f = r.form(t)
		f.Set("_op", "save")
		f.Set("name", "")
		rec = r.post(r.path(), f)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("empty title: %d", rec.Code)
		}
		wantAt(t, rec.Body.String(), `<li><a href="#name">`, "Title", `: `)
	})

	t.Run("error pages", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		do := func(method, path string, form url.Values, hdr map[string]string) *httptest.ResponseRecorder {
			return r.do(method, path, "owner-token", form, hdr)
		}
		page := "/admin/entities/" + fid(14).String() // a page, not a post
		if rec := do("POST", page+"/edit/analyze", url.Values{}, nil); rec.Code != 404 || !strings.Contains(rec.Body.String(), P("Post not found")) {
			t.Errorf("analyze: %d", rec.Code)
		}
		if rec := do("GET", page+"/edit/crawler-sheet", nil, nil); rec.Code != 404 || !strings.Contains(rec.Body.String(), P("Entity not found")) {
			t.Errorf("crawler sheet: %d", rec.Code)
		}
		big := url.Values{"name": {"x"}, "content": {strings.Repeat("a", previewMaxBody)}}
		if rec := do("POST", r.path()+"/preview", big, map[string]string{"X-HM-Stage": "1"}); rec.Code != 413 || !strings.Contains(rec.Body.String(), P("This page is too large to preview.")) {
			t.Errorf("preview too large: %d", rec.Code)
		}
		r.a.deps.Content.Preview = nil
		if rec := do("POST", r.path()+"/preview", url.Values{"name": {"x"}}, nil); rec.Code != 404 || !strings.Contains(rec.Body.String(), P("No preview")) {
			t.Errorf("no preview: %d", rec.Code)
		}
		// The 500 pages need a store that fails mid-request, which no rig makes: pin the texts.
		for id, en := range map[string]string{
			msgBlogSaveFail:         "The post could not be saved.",
			msgBlogPreviewFail:      "The preview could not be built.",
			msgBlogCrawlerSheetFail: "The crawler version could not be built.",
			msgBlogPostNotFoundBody: "That post does not exist or was deleted.",
		} {
			if got := pl.T(id); got != P(en) {
				t.Errorf("%s = %q, want %q", id, got, P(en))
			}
		}
	})
}
