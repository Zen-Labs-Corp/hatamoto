package admin

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/jsonx"
	linkingv2 "hatamoto.dev/core/internal/linking/v2"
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
	if want := `data-hm-confirm-label="` + escaped("Move to Trash") + `"`; !strings.Contains(body, want) {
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

type failingCrawlers struct{}

func (failingCrawlers) EntityActivity(context.Context, uuid.UUID, []string, time.Time) (agents.EntityActivityData, error) {
	return agents.EntityActivityData{}, errors.New("no stats")
}

func TestBlogEditorPageFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	t.Run("draft", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		r.withAccessOptions(fakeAccessOptions, true)
		control := r.do("GET", "/admin/profile", "owner-token", nil, nil).Body.String()
		body := r.get(t, "owner-token", r.path(), "")
		wantOwn(t, body, control, "Back to posts", "Toolbar", "Save draft", "Focus mode", "Formatting toolbar", "Open preview in a new tab",
			"Unsaved changes to this post were kept for you.", "Restore it", "Discard it", "Preview width", "Mobile", "Refresh preview",
			"Rich text. Type / for blocks (headings, lists, images, galleries, audio, files, footnotes, pull quotes, embeds, FAQ). Without JavaScript this is plain HTML.",
			"Post settings", "Choose when to publish", "Presets", "Now", "Tomorrow 9:00", "Next Monday 9:00", "In a week", "Custom time",
			"Follows the title until you change it.", "Readers", "Readers without access see the start of the post, up to the cut.", "Tiers",
			"Featured image", "Image address", "Excerpt", "A short summary for lists and, when there is no search description, for search results.",
			"Categories and tags", "Type a name to create an author and use it for this post.", "Who can read this")
		// shared words, anchored to their markup
		wantAt(t, body, `data-hm-be-settings-close=""><span>`, "Close", `</span>`)
		wantAt(t, body, `data-hm-be-preview-close=""><span>`, "Close", `</span>`)
		wantAt(t, body, `data-hm-be-preview-toggle=""><span>`, "Preview", `</span>`)
		wantAt(t, body, `data-hm-be-schedule=""><span>`, "Schedule", `</span>`)
		wantAt(t, body, `data-hm-be-settings>`, "Settings", `</button>`)
		wantAt(t, body, `value="publish"><span>`, "Publish", `</span>`)
		wantAt(t, body, `data-hm-be-sched-apply=""><span>`, "Apply", `</span>`)
		wantAt(t, body, `<h2 class="hm-dialog__title" id="be-preview-t">`, "Preview", `</h2>`)
		wantAt(t, body, `data-hm-be-panel-h>`, "SEO and AEO", `</h2>`)
		wantAt(t, body, `<label class="hm-field__label hm-visually-hidden" for="name">`, "Title", `</label>`)
		wantAt(t, body, `<label class="hm-field__label" for="content">`, "Body", `</label>`)
		if want := `placeholder="` + escaped("Untitled {noun}", i18n.A("noun", P("post"))) + `"`; !strings.Contains(body, want) {
			t.Errorf("missing placeholder %q", want)
		}
		if want := "<h1 class=\"hm-visually-hidden\">" + template.HTMLEscapeString(pl.T(msgBlogWrite, i18n.A("name", "Go servers"))) + "</h1>"; !strings.Contains(body, want) {
			t.Errorf("missing heading %q", want)
		}
		if want := `<span data-hm-be-count>` + pl.Plural("admin.js.be_words", 33) + ` · ` + pl.Plural("admin.js.be_min_read", 1) + `</span>`; !strings.Contains(body, want) {
			t.Errorf("missing word count %q", want)
		}
		lacks(t, body, ">Back to posts<", "Save draft", "Formatting toolbar", "Restore it", "Refresh preview", "Custom time")
	})

	t.Run("slug help of a chosen address", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		r.ents.ents[r.ent.ID].Slug = "chosen"
		r.ents.ents[r.ent.ID].PublishedAt = &t0
		body := r.get(t, "owner-token", r.path(), "")
		wantAll(t, body, "The address of this post. Changing it after publishing breaks links.")
		lacks(t, body, P("Follows the title until you change it."))
	})

	t.Run("empty terms", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		r.terms.terms = nil
		body := r.get(t, "owner-token", r.path(), "")
		wantAll(t, body, "No categories or tags yet", "Add one below.")
	})

	t.Run("published with crawlers", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		st := 200
		r.a.deps.Content.Crawlers = fakeCrawlers{agents.EntityActivityData{Exists: true, UserFetch7d: 3, UserFetch30d: 9, Last: map[string]agents.LastFetch{"gptbot": {At: t0, Status: &st}}}}
		r.ents.UpdateEntityStatus(context.Background(), r.ent.ID, nil, entity.StatusPublished)
		body := r.get(t, "owner-token", r.path(), "")
		wantAt(t, body, `value="save"><span>`, "Update", `</span>`)
		wantAt(t, body, `<h2 class="hm-card__title" id="be-crawlers-title">`, "AI crawlers", `</h2>`)
		wantAll(t, body, "Assistants that fetched this post.")
		has(t, body, "<strong>3</strong> "+pl.Plural("admin.blog.crawl_7d", 3)+" · <strong>9</strong> "+pl.Plural("admin.blog.crawl_30d", 9))
		when := regexp.MustCompile(`last fetched ([^<]*?) · status`).FindStringSubmatch(newBlogRigPublishedBody(t, st))
		if when == nil {
			t.Fatal("the English page has no crawler row")
		}
		has(t, body, escaped("last fetched {when}", i18n.A("when", when[1])), escaped("status {code}", i18n.A("code", "200")))
		// the plural forms of the count words: one and other read the same in English
		if pl.Plural("admin.blog.crawl_7d", 1) == "" {
			t.Error("empty one form")
		}
	})

	t.Run("crawler states", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		r.ents.UpdateEntityStatus(context.Background(), r.ent.ID, nil, entity.StatusPublished)
		r.a.deps.Content.Crawlers = failingCrawlers{}
		wantAll(t, r.get(t, "owner-token", r.path(), ""), "Crawler activity could not be loaded.")
		r.a.deps.Content.Crawlers = fakeCrawlers{agents.EntityActivityData{Exists: true}}
		wantAll(t, r.get(t, "owner-token", r.path(), ""), "No AI crawler has fetched this post yet")
	})

	t.Run("no preview wired", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		r.a.deps.Content.Preview = nil
		body := r.get(t, "owner-token", r.path(), "")
		lacks(t, body, P("Open preview in a new tab"), `data-hm-be-preview-toggle`)
	})

	t.Run("translations", func(t *testing.T) {
		t.Parallel()
		r, g := blogTranslationsRig(t, "en", "pt-BR")
		g.setGroup(entity.Member{ID: r.ent.ID, Group: fid(900), Locale: "en", Slug: "go-servers", Name: "Go servers", Status: "draft", Original: true, CreatedAt: t0, UpdatedAt: t0, ContentChangedAt: t0})
		r.ent.Locale = "en"
		pseudoDefault(t, r.rig)
		body := r.get(t, "owner-token", r.path(), "")
		wantAt(t, body, `id="be-tabpanel-translations" aria-labelledby="be-tab-translations" data-hm-be-panel>
<h2 class="hm-be__panel-h" data-hm-be-panel-h>`, "Translations", `</h2>`)
	})
}

// newBlogRigPublishedBody is the English editor page of a published post with one crawler row.
func newBlogRigPublishedBody(t *testing.T, status int) string {
	t.Helper()
	r := newBlogRig(t)
	r.a.deps.Content.Crawlers = fakeCrawlers{agents.EntityActivityData{Exists: true, Last: map[string]agents.LastFetch{"gptbot": {At: t0, Status: &status}}}}
	r.ents.UpdateEntityStatus(context.Background(), r.ent.ID, nil, entity.StatusPublished)
	return r.get(t, "owner-token", r.path(), "")
}

func TestBlogEditorJSONFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	jsonField := func(t *testing.T, rec *httptest.ResponseRecorder, key string) string {
		t.Helper()
		var m map[string]any
		if err := jsonx.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatalf("not JSON: %s", rec.Body.String())
		}
		s, _ := m[key].(string)
		return s
	}

	t.Run("link suggestions", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		fl := newFakeLinking()
		r.a.deps.Growth.Linking = fl
		target := fid(11)
		fl.names[r.ent.ID] = "Go servers"
		fl.sugg = []linkingv2.Suggestion{{TargetEntityID: target, TargetName: "Alpha service", AnchorPhrase: "already", URL: "/x", Status: "skipped", SkipReason: "already_linked"}}
		rec := r.post(r.path()+"/links/suggest", url.Values{"content": {"<p>Go is live</p>"}})
		var got struct {
			Suggestions []linkSuggestionJSON `json:"suggestions"`
		}
		if rec.Code != 200 || jsonx.Unmarshal(rec.Body.Bytes(), &got) != nil || len(got.Suggestions) != 1 || got.Suggestions[0].Reason != P("Already linked") {
			t.Errorf("skip reason: %d %s", rec.Code, rec.Body.String())
		}
		rec = r.post(r.path()+"/links/insert", url.Values{"content": {"<p>nothing here</p>"}, "target": {target.String()}, "anchor": {"Go"}})
		if got := jsonField(t, rec, "reason"); got != P("Phrase not found") {
			t.Errorf("no match reason = %q", got)
		}
		rec = r.post(r.path()+"/links/insert", url.Values{"content": {"x"}, "target": {"nope"}})
		if got := jsonField(t, rec, "error"); rec.Code != 400 || got != P("Choose a suggestion to insert.") {
			t.Errorf("choose: %d %q", rec.Code, got)
		}
		rec = r.post("/admin/entities/"+fid(999).String()+"/edit/links/suggest", url.Values{"content": {"x"}})
		if got := jsonField(t, rec, "error"); rec.Code != 404 || got != P("Post not found.") {
			t.Errorf("unknown post: %d %q", rec.Code, got)
		}
		r.a.deps.Growth.Linking = nil
		rec = r.post(r.path()+"/links/suggest", url.Values{"content": {"x"}})
		if got := jsonField(t, rec, "error"); rec.Code != 503 || got != P("Link suggestions are not available.") {
			t.Errorf("no linking: %d %q", rec.Code, got)
		}
	})

	t.Run("autosave", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		pseudoDefault(t, r.rig)
		rec := r.post(r.path()+"/autosave", url.Values{"version": {"99"}})
		if got := jsonField(t, rec, "error"); rec.Code != 409 || got != pl.T(msgEntitiesStale, i18n.A("current", "1"), i18n.A("posted", "99")) {
			t.Errorf("stale: %d %q", rec.Code, got)
		}
		rec = r.post("/admin/entities/"+fid(14).String()+"/edit/autosave", url.Values{"version": {"1"}})
		if got := jsonField(t, rec, "error"); rec.Code != 404 || got != P("This is not a post.") {
			t.Errorf("not a post: %d %q", rec.Code, got)
		}
		r.ents.UpdateEntityStatus(context.Background(), r.ent.ID, nil, entity.StatusPublished)
		rec = r.post(r.path()+"/autosave", url.Values{"version": {"1"}})
		if got := jsonField(t, rec, "error"); rec.Code != 409 || got != P("Only drafts autosave. Use Update to save this post.") {
			t.Errorf("published: %d %q", rec.Code, got)
		}
	})

	t.Run("texts read by id", func(t *testing.T) {
		t.Parallel()
		// These replies need a store or linker that fails mid-request, which no
		// rig makes: pin the text each id gives under the pack.
		for id, en := range map[string]string{
			msgBlogLinksTooLarge:      "The post is too large to scan.",
			msgBlogLinksFail:          "Link suggestions could not be loaded.",
			msgBlogLinkFail:           "The link could not be inserted.",
			msgBlogAutosaveNoPost:     "This post does not exist.",
			msgBlogAutosaveTypeFail:   "The post type could not be loaded.",
			msgBlogAutosaveFail:       "The draft could not be saved.",
			msgBlogLinkPostNotFound:   "Post not found.",
			msgBlogLinksUnavailable:   "Link suggestions are not available.",
			msgBlogAutosaveNotPost:    "This is not a post.",
			msgBlogAutosaveDraftsOnly: "Only drafts autosave. Use Update to save this post.",
		} {
			if got := pl.T(id); got != P(en) {
				t.Errorf("%s = %q, want %q", id, got, P(en))
			}
		}
		for code, en := range map[string]string{
			"already_linked": "Already linked", "no_match": "Phrase not found", "in_heading": "Only in a heading",
			"in_code": "Only in code", "excluded_schema": "Cannot be linked", "not_linkable": "Cannot be linked",
		} {
			if got := linkSkipText(pl, code); got != P(en) {
				t.Errorf("linkSkipText(%q) = %q, want %q", code, got, P(en))
			}
			if got := linkSkipText(adminEnglish(), code); got != en {
				t.Errorf("English linkSkipText(%q) = %q", code, got)
			}
		}
		if got := linkSkipText(pl, ""); got != "" {
			t.Errorf("empty reason = %q", got)
		}
		if got := linkSkipText(pl, "some_code"); got != "some code" {
			t.Errorf("unknown reason = %q", got)
		}
	})
}
