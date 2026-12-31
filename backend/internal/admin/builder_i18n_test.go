package admin

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/jsonx"
)

// The component and part builders read the shell text in the user's language.
func TestBuilderComponentShellFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	t.Run("delete text per noun", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct{ noun, label, confirm string }{
			{"page", "Delete page", "This page moves to Trash with its version history. You can restore it from Trash."},
			{"component", "Delete component", "This component moves to Trash with its version history. You can restore it from Trash."},
			{"part", "Delete part", "This part moves to Trash with its version history. You can restore it from Trash."},
			{"other", "Delete page", "This page moves to Trash with its version history. You can restore it from Trash."},
		} {
			if l, cf := builderDeleteText(adminEnglish(), c.noun); l != c.label || cf != c.confirm {
				t.Errorf("%s in English = %q, %q", c.noun, l, cf)
			}
			if l, cf := builderDeleteText(pl, c.noun); l != P(c.label) || cf != P(c.confirm) {
				t.Errorf("%s in the pack = %q, %q", c.noun, l, cf)
			}
		}
	})

	t.Run("usage label", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct {
			n      int
			capped bool
			want   string
		}{{1, false, "Used on 1 page"}, {3, false, "Used on 3 pages"}, {50, true, "Used on 50+ pages"}} {
			if got := usageLabel(adminEnglish(), c.n, c.capped); got != c.want {
				t.Errorf("usageLabel(%d, %v) = %q, want %q", c.n, c.capped, got, c.want)
			}
		}
		if got, want := usageLabel(pl, 3, false), pl.Plural(msgBuilderUsedOn, 3); got != want || got == "Used on 3 pages" {
			t.Errorf("pack plural = %q, want %q", got, want)
		}
		if got, want := usageLabel(pl, 50, true), pl.T(msgBuilderUsedOnCapped, i18n.A("n", "50")); got != want || got == "Used on 50+ pages" {
			t.Errorf("pack capped = %q, want %q", got, want)
		}
	})

	t.Run("component and part pages", func(t *testing.T) {
		t.Parallel()
		r := newReuseRig(t)
		pseudoDefault(t, r.rig)
		body := r.get(t, "owner-token", r.url(r.block, "/edit"), "")
		if !strings.Contains(body, "<title>"+escaped("Edit {name}", i18n.A("name", r.block.Name))) {
			t.Errorf("title is not the pack's:\n%s", firstLines(body, 12))
		}
		wantAt(t, body, `aria-label="`, "Component name", `"`)
		wantAll(t, body, "Save component")
		part := r.part(81, "header", `{"v":2,"nodes":[]}`)
		body = r.get(t, "owner-token", r.url(part, "/edit"), "")
		wantAll(t, body, "Save part")
		wantAt(t, body, `aria-label="`, "Part name", `"`)
	})

	t.Run("section form words", func(t *testing.T) {
		t.Parallel()
		r := newBuilderRenderRig(t)
		form := url.Values{"type": {"hero"}, "node": {"n1"}, "mode": {"form"}, "prev": {rawJSON(t, heroContent)}}
		_, en := r.component(t, form)
		pseudoDefault(t, r.rig)
		_, out := r.component(t, form)
		add := escaped("Add {label} item", i18n.A("label", "Questions"))
		if !strings.Contains(en.HTML, ">Add Questions item<") || strings.Contains(en.HTML, add) || !strings.Contains(out.HTML, add) {
			t.Errorf("form words: English is not plain or the pack form lacks the pack text:\n%s", out.HTML)
		}
	})
}

// oldLegacyLayoutMessage is the English concatenation legacyLayoutMessageT replaced.
func oldLegacyLayoutMessage(e *entity.Entity) string {
	_, err := entity.LegacyPageDocErr(e.Attributes)
	msg := "This page has a legacy layout that cannot be opened in the builder. Its content is intact and the public page is unchanged. To edit it here, its section ids must first be made valid (unique; letters, digits, - and _; at most 64 characters): an administrator can fix them in the stored sections or send a corrected page_doc through the API or MCP. Fixing ids changes the section id attributes in the public HTML. Entity " + e.ID.String()
	if err != nil {
		msg += " (" + err.Error() + ")"
	}
	return msg + "."
}

// The builder's error pages, render replies, conflict texts and recovery replies read the pack.
func TestBuilderErrorsFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	const (
		duplicateIDs = `{"page_sections":[{"id":"a","type":"html","content":{"html":"<p>x</p>"},"sort_order":0},{"id":"a","type":"html","content":{"html":"<p>y</p>"},"sort_order":1}]}`
		okBody       = `{"doc":` + stageDoc + `}`
	)
	t.Run("pages", func(t *testing.T) {
		t.Parallel()
		r := newBuilderRenderRig(t)
		pseudoDefault(t, r.rig)

		r.page.Attributes = jsontext.Value(duplicateIDs)
		rec := r.do("GET", r.url(r.page, "/edit"), "owner-token", nil, nil)
		body := rec.Body.String()
		if rec.Code != http.StatusConflict || !strings.Contains(body, escaped("This page has a legacy layout")) ||
			!strings.Contains(body, template.HTMLEscapeString(legacyLayoutMessageT(pl, r.page))) || !strings.Contains(body, escaped("Open the versions")) {
			t.Errorf("legacy screen: %d\n%s", rec.Code, firstLines(body, 12))
		}
		rec = r.postJSON(r.url(r.page, "/edit/render"), "owner-token", okBody, nil)
		if body = rec.Body.String(); rec.Code != http.StatusConflict || !strings.Contains(body, escaped("Legacy layout")) {
			t.Errorf("render on a legacy page: %d\n%s", rec.Code, firstLines(body, 12))
		}

		r.page.Attributes = jsontext.Value(brokenDocAttrs)
		rec = r.do("GET", r.url(r.page, "/edit"), "owner-token", nil, nil)
		if body = rec.Body.String(); rec.Code != http.StatusUnprocessableEntity ||
			!strings.Contains(body, escaped("This page's layout cannot be read")) ||
			!strings.Contains(body, escaped("Its stored layout is damaged, so the builder cannot open it. Restore an earlier version from the versions list, or edit the page's other fields under Details.")) ||
			!strings.Contains(body, escaped("Open the versions")) {
			t.Errorf("damaged screen: %d\n%s", rec.Code, firstLines(body, 12))
		}

		rec = r.postJSON(r.url(r.page, "/edit/render"), "owner-token", okBody, nil)
		if body = rec.Body.String(); rec.Code != http.StatusNotFound || !strings.Contains(body, escaped("No builder")) || !strings.Contains(body, escaped("This page has no builder layout.")) {
			t.Errorf("no layout: %d\n%s", rec.Code, firstLines(body, 12))
		}

		post := r.ents.addSchema(21, "Post", "post", `{"type":"object","properties":{}}`, `{}`, true)
		e := r.ents.addEntity(75, post, "Not a page", "not-a-page", entity.StatusDraft, `{"page_doc":{"v":2,"nodes":[]}}`, t0)
		rec = r.postJSON(r.url(e, "/edit/render"), "owner-token", okBody, nil)
		if body = rec.Body.String(); rec.Code != http.StatusNotFound || !strings.Contains(body, escaped("No builder")) || !strings.Contains(body, escaped("This entity is not edited in the builder.")) {
			t.Errorf("not a builder entity: %d\n%s", rec.Code, firstLines(body, 12))
		}
	})

	t.Run("render and preview", func(t *testing.T) {
		t.Parallel()
		r := newBuilderRenderRig(t)
		pseudoDefault(t, r.rig)
		stage := r.url(r.page, "/builder/stage")

		rec := r.postJSON(stage, "owner-token", `{"doc":`+stageDoc+`,"pad":"`+strings.Repeat("a", previewMaxBody)+`"}`, nil)
		if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), P("This page is too large to render.")) {
			t.Errorf("stage too large: %d %s", rec.Code, rec.Body)
		}
		rec = r.postJSON(stage, "owner-token", `{nope`, nil)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), P("Invalid request body.")) {
			t.Errorf("stage bad body: %d %s", rec.Code, rec.Body)
		}

		pub := r.ents.addEntity(76, r.renderRig.page, "Live page", "live-page", entity.StatusPublished,
			`{"title":"T","page_doc":{"v":2,"nodes":[{"id":"old","t":"container"}]},"page_sections":[]}`, t0)
		path := r.url(pub, "/builder/preview")
		post := func(doc string) (int, string) {
			rec := r.browserForm(path, "owner-token", "", url.Values{"doc": {doc}}, nil)
			return rec.Code, rec.Body.String()
		}
		if code, body := post(`{"v":1}`); code != http.StatusUnprocessableEntity || !strings.Contains(body, escaped("No preview")) ||
			!strings.Contains(body, escaped("The page could not be read. Reload the editor and try again.")) {
			t.Errorf("unreadable doc: %d\n%s", code, firstLines(body, 12))
		}
		if code, body := post(stageDoc + strings.Repeat(" ", previewMaxBody)); code != http.StatusRequestEntityTooLarge || !strings.Contains(body, P("This page is too large to preview.")) {
			t.Errorf("preview too large: %d %s", code, body)
		}
		r.a.deps.Content.Preview = nil
		for _, path := range []string{path, stage} {
			rec := r.browserForm(path, "owner-token", "", url.Values{"doc": {stageDoc}}, nil)
			if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), escaped("No preview")) || !strings.Contains(rec.Body.String(), escaped("The page preview is not available.")) {
				t.Errorf("%s without a preview: %d\n%s", path, rec.Code, firstLines(rec.Body.String(), 12))
			}
		}
		r.a.deps.Content.RenderNodes = nil
		rec = r.postJSON(r.url(r.page, "/edit/render"), "owner-token", okBody, nil)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), escaped("No render")) || !strings.Contains(rec.Body.String(), escaped("Node rendering is not available.")) {
			t.Errorf("no render: %d\n%s", rec.Code, firstLines(rec.Body.String(), 12))
		}
	})

	t.Run("conflicts", func(t *testing.T) {
		t.Parallel()
		r := newSaveRig(t)
		pseudoDefault(t, r.rig)
		code, out := r.save(t, r.page, saveBody(0, saveDoc, "save", ""))
		if want := staleMessageT(pl, 0, 1); code != http.StatusConflict || out.Error != want || out.Error == staleMessageT(adminEnglish(), 0, 1) {
			t.Errorf("save conflict: %d %q, want %q", code, out.Error, want)
		}

		o := newOutlineRig(t)
		pseudoDefault(t, o.rig)
		f := o.form(t)
		o.entity().Version = 5
		rec := o.post(f, "save")
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), template.HTMLEscapeString(staleMessageT(pl, 1, 5))) {
			t.Errorf("outline conflict: %d\n%s", rec.Code, firstLines(rec.Body.String(), 12))
		}
	})

	t.Run("recovery", func(t *testing.T) {
		t.Parallel()
		r := newBuilderRenderRig(t)
		pseudoDefault(t, r.rig)
		r.a.deps.Content.Recovery = newFakeRecovery()
		base := r.url(r.page, "/builder/recovery")
		for _, c := range []struct {
			name, body string
			status     int
			want       string
		}{
			{"bad body", `{nope`, http.StatusBadRequest, "Invalid request body."},
			{"long title", `{"content":"{}","version":1,"name":"` + strings.Repeat("x", 256) + `"}`, http.StatusUnprocessableEntity, "Use at most 255 characters for the title."},
			{"not a document", `{"content":"[]","version":1,"name":"P"}`, http.StatusUnprocessableEntity, "The page document is not valid."},
		} {
			rec := r.postJSON(base, "owner-token", c.body, nil)
			if rec.Code != c.status || !strings.Contains(rec.Body.String(), P(c.want)) {
				t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
			}
		}
		// The blog route on a page answers with the pack's not-a-post text.
		rec := r.postJSON(r.url(r.page, "/edit/recovery"), "owner-token", `{"content":"x","version":1}`, nil)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), P("This is not a post.")) {
			t.Errorf("not a post: %d %s", rec.Code, rec.Body)
		}
		// Sign in again, too large, keep and discard failures are unit-only: the id's text is the pack's.
		for en, id := range map[string]string{
			"Sign in again.":                            msgSecSignInAgain,
			"This is too large to keep.":                msgEntitiesRecoveryTooLarge,
			"The copy could not be kept.":               msgEntitiesRecoveryKeepFail,
			"The copy could not be discarded.":          msgEntitiesRecoveryDiscardFail,
			"The page document is not valid.":           msgEntitiesRecoveryDocInvalid,
			"Use at most 255 characters for the title.": msgEntitiesRecoveryTitleLong,
		} {
			if got := pl.T(id); got != P(en) || adminEnglish().T(id) != en {
				t.Errorf("%s: pack %q, English %q", id, got, adminEnglish().T(id))
			}
		}
	})

	t.Run("units", func(t *testing.T) {
		t.Parallel()
		withDetail := &entity.Entity{ID: fid(90), Attributes: jsontext.Value(duplicateIDs)}
		plain := &entity.Entity{ID: fid(91), Attributes: jsontext.Value(`{"page_sections":[]}`)}
		for _, e := range []*entity.Entity{withDetail, plain} {
			if got, want := legacyLayoutMessageT(adminEnglish(), e), oldLegacyLayoutMessage(e); got != want {
				t.Errorf("legacy message for %s:\n got %q\nwant %q", e.ID, got, want)
			}
		}
		if _, err := entity.LegacyPageDocErr(withDetail.Attributes); err == nil {
			t.Error("the duplicate-id page has no legacy detail: the detail branch is untested")
		}
		if got, want := sentence(entityErrorText(adminEnglish(), entity.ErrReviewUnsupported)), sentence(entity.ErrReviewUnsupported.Error()); got != want {
			t.Errorf("review_unsupported in English = %q, want %q", got, want)
		}
		if got, want := sentence(entityErrorText(pl, entity.ErrReviewUnsupported)), sentence(pl.T(msgEntitiesReasonReviewUnsupported)); got != want {
			t.Errorf("review_unsupported in the pack = %q, want %q", got, want)
		}
	})
}

// The builder shell's markup reads the pack: top bar, menu, panes, drawers and banners.
func TestBuilderPageFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	t.Run("draft page", func(t *testing.T) {
		t.Parallel()
		p := newEditorRig(t)
		pseudoDefault(t, p.rig)
		body := builderPage(t, p, builderOnlyDoc)
		wantAll(t, body, "Back to pages", "Show or hide the navigator pane (Ctrl/Cmd+Alt+[)", "Undo (Ctrl/Cmd + Z)", "Redo (Ctrl/Cmd + Shift + Z)",
			"History (Ctrl/Cmd + H)", "Search appearance and checks", "Publish to view", "Page settings", "Builder panes", "Layers", "Panels", "Left pane",
			"Insert (/)", "Hide panel", "Find a layer…", "Find a layer", "Resize the navigator pane", "Drag to resize. Double-click for the default width.",
			"Page canvas", "Preview width and zoom", "Zoom", "Resize the inspector pane", "Select an element on the page to edit it.", "Close SEO",
			"Show or hide the inspector pane (Ctrl/Cmd+Alt+])", "Page title")
		wantAt(t, body, `aria-label="`, "Undo", `"`)
		wantAt(t, body, `aria-label="`, "Redo", `"`)
		wantAt(t, body, `data-hm-bs-proxy="[data-hm-bs-seo]">`, "SEO", `<`)
		wantAt(t, body, `data-hm-bs-proxy="[data-hm-bs-save=save]">`, "Save draft", `<`)
		wantAt(t, body, `data-hm-bs-dock="pages">`, "Pages", `<`)
		wantAt(t, body, `data-hm-bs-dock="insp">`, "Inspector", `<`)
		wantAt(t, body, `data-hm-bs-dock="nav">`, "Layers", `<`)
		wantAt(t, body, `<span>`, "Save draft", `</span>`)
		wantAt(t, body, `<span>`, "Publish", `</span>`)
		wantAt(t, body, `aria-label="`, "Inspector", `"`)
		wantAt(t, body, `<span class="hm-visually-hidden">`, "Insert", `</span>`)
		wantAt(t, body, `data-hm-bs-ptitle>`, "Layers", `</h2>`)
		wantAt(t, body, `data-hm-bs-collapse><span>`, "Collapse", `</span>`)
		wantAt(t, body, `<span>`, "Add section", `</span>`)
		wantAt(t, body, `data-hm-bs-device="base" title="`, "Desktop", `"`)
		wantAt(t, body, `data-hm-bs-device="md" title="`, "Tablet", `"`)
		wantAt(t, body, `data-hm-bs-device="sm" title="`, "Phone", `"`)
		wantAt(t, body, `<span class="hm-savestate__text">`, "Saved", `</span>`)
		if want := escaped("Zoom: {zoom}", i18n.A("zoom", P("Fit"))); !strings.Contains(body, `aria-label="`+want+`"`) {
			t.Errorf("zoom trigger aria-label is not %q", want)
		}
		if want := escaped("Edit {name}", i18n.A("name", p.ent.Name)); !strings.Contains(body, `<h1 class="hm-visually-hidden">`+want+`</h1>`) {
			t.Errorf("h1 is not %q", want)
		}
		confirm, label := escaped("This page moves to Trash with its version history. You can restore it from Trash."), escaped("Delete page")
		if !strings.Contains(body, `data-hm-confirm="`+confirm+`"`) || !strings.Contains(body, `data-hm-danger>`+label+`</a>`) {
			t.Errorf("delete item is not the pack's:\n%s", firstLines(body, 12))
		}
		lacks(t, body, ">Layers<", "Page canvas", "Find a layer", "Back to pages", "Page settings", "Builder panes", ">Delete page<")
	})

	t.Run("published page", func(t *testing.T) {
		t.Parallel()
		p := newEditorRig(t)
		pseudoDefault(t, p.rig)
		p.ent.Status = entity.StatusPublished
		p.a.deps.Content.PublicPath = func(context.Context, *entity.Entity) string { return "/landing" }
		body := builderPage(t, p, builderOnlyDoc)
		wantAt(t, body, `<span>`, "Update", `</span>`)
		wantAll(t, body, "Preview the live page")
		lacks(t, body, ">Publish to view<")
	})

	t.Run("component and part", func(t *testing.T) {
		t.Parallel()
		r := newReuseRig(t)
		pseudoDefault(t, r.rig)
		body := r.get(t, "owner-token", r.url(r.block, "/edit"), "")
		if want := escaped("Editing component {name}", i18n.A("name", r.block.Name)); !strings.Contains(body, want) {
			t.Errorf("master banner title is not %q", want)
		}
		usage := pl.Plural(msgBuilderUsedOn, 0)
		if want := escaped("{usage}. Changes apply everywhere it is used.", i18n.A("usage", usage)); !strings.Contains(body, want) {
			t.Errorf("master banner is not %q:\n%s", want, firstLines(body, 12))
		}
		wantAll(t, body, "No page uses this component yet")
		wantAt(t, body, `data-hm-confirm="`, "This component moves to Trash with its version history. You can restore it from Trash.", `"`)
		wantAt(t, body, `data-hm-danger>`, "Delete component", `</a>`)

		r.page.Attributes = jsontext.Value(`{"page_doc":` + refDoc(r.block.ID.String()) + `}`)
		body = r.get(t, "owner-token", r.url(r.block, "/edit"), "")
		if want := `<summary>` + pl.Plural(msgBuilderUsedOn, 1) + `</summary>`; !strings.Contains(body, want) {
			t.Errorf("usage summary is not %q", want)
		}

		part := r.part(81, "header", `{"v":2,"nodes":[]}`)
		body = r.get(t, "owner-token", r.url(part, "/edit"), "")
		wantAt(t, body, `data-hm-danger>`, "Delete part", `</a>`)
		wantAt(t, body, `data-hm-confirm="`, "This part moves to Trash with its version history. You can restore it from Trash.", `"`)
	})
}

// The builder's save path reads the user's language: the SEO caps, the refusals,
// the notes and the replies.
// failingPublish is a store whose publish is refused with err.
type failingPublish struct {
	*recordingEntities
	err error
}

func (f *failingPublish) UpdateEntityStatus(context.Context, uuid.UUID, *uuid.UUID, entity.EntityStatus) (*entity.Entity, error) {
	return nil, f.err
}

func TestBuilderSaveFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	t.Run("seo caps", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("x", 2049)
		for _, c := range []struct {
			s       builderSEO
			english string
		}{
			{builderSEO{Title: long}, "Use at most 255 characters for the SEO title."},
			{builderSEO{Description: long}, "Use at most 500 characters for the meta description."},
			{builderSEO{OGTitle: long}, "Use at most 255 characters for the social title."},
			{builderSEO{OGDescription: long}, "Use at most 500 characters for the social description."},
			{builderSEO{OGImage: long}, "Use at most 2048 characters for an address."},
			{builderSEO{Canonical: "nope"}, "The canonical address must be a full http(s) address or start with /."},
		} {
			if p := c.s.check(adminEnglish(), ""); p == nil || p.Msg != c.english {
				t.Errorf("English %q = %+v", c.english, p)
			}
			if p := c.s.check(pl, ""); p == nil || p.Msg != P(c.english) {
				t.Errorf("pack %q = %+v", c.english, p)
			}
		}
	})

	t.Run("not savable and not allowed", func(t *testing.T) {
		t.Parallel()
		for role, en := range map[string]string{
			"block": "A block is saved explicitly with Save block; it is never published.",
			"part":  "A part is saved explicitly with Save part; it is never published.",
		} {
			if got := notSavableText(adminEnglish(), role); got != en {
				t.Errorf("%s in English = %q", role, got)
			}
			if got := notSavableText(pl, role); got != P(en) {
				t.Errorf("%s in the pack = %q", role, got)
			}
		}
		for _, act := range []authz.Action{authz.ActionEntityPublish, authz.ActionEntityUpdate, authz.ActionEntityCreate, authz.ActionEntityDelete,
			authz.ActionEntityUnpublish, authz.ActionEntityVersionRestore, authz.ActionEntityReviewRequest, "other"} {
			na := &entity.NotAllowedError{Action: act}
			if got, want := notAllowedSentence(adminEnglish(), na), sentence(na.Error()); got != want {
				t.Errorf("%s in English = %q, want %q", act, got, want)
			}
			if got := notAllowedSentence(pl, na); got == sentence(na.Error()) {
				t.Errorf("%s in the pack is English: %q", act, got)
			}
		}
	})

	t.Run("lightbox plural", func(t *testing.T) {
		t.Parallel()
		if got, want := adminEnglish().Plural(msgBuilderNoteLightbox, 1), "Saved, but an image that opens in a lightbox has no alt text or caption, so screen readers cannot name its link. Add one."; got != want {
			t.Errorf("one = %q", got)
		}
		if got, want := adminEnglish().Plural(msgBuilderNoteLightbox, 2), "Saved, but 2 images that open in a lightbox have no alt text or caption, so screen readers cannot name their links. Add one to each."; got != want {
			t.Errorf("other = %q", got)
		}
		other := "Saved, but {n} images that open in a lightbox have no alt text or caption, so screen readers cannot name their links. Add one to each."
		if got, want := pl.Plural(msgBuilderNoteLightbox, 2), i18n.Format(P(other), i18n.A("n", "2")); got != want {
			t.Errorf("pack other = %q, want %q", got, want)
		}
	})

	// NoteSaved says what the English prefix test said.
	t.Run("note saved", func(t *testing.T) {
		t.Parallel()
		const one = `{"v":2,"nodes":[{"id":"i1","t":"image","p":{"src":"/media/a.jpg","lightbox":true,"alt":""}}]}`
		const plain = `{"v":2,"nodes":[{"id":"h1","t":"heading","p":{"text":"Hi","level":2}}]}`
		for _, c := range []struct {
			name, doc, op, slug string
			taken               bool  // a title that renames the generated address onto one in use
			publishErr          error // what the store answers to the publish
			want                bool
		}{
			{name: "no note", doc: plain, op: opSave},
			{name: "lightbox alone", doc: one, op: opSave, want: true},
			{name: "autosave skips the lightbox note", doc: one, op: opAutosave},
			{name: "generated address", doc: plain, op: opPublish, slug: "untitled-abc", want: true},
			{name: "generated address and lightbox", doc: one, op: opPublish, slug: "untitled-abc", want: true},
			{name: "taken address", doc: plain, op: opSave, slug: "untitled-abc", taken: true},
			{name: "taken address and lightbox", doc: one, op: opSave, slug: "untitled-abc", taken: true},
			{name: "publish failed", doc: plain, op: opPublish, publishErr: errors.New("store down"), want: true},
			{name: "publish not allowed", doc: plain, op: opPublish, publishErr: &entity.NotAllowedError{Action: authz.ActionEntityPublish}, want: true},
			{name: "publish failed and lightbox", doc: one, op: opPublish, publishErr: errors.New("store down"), want: true},
		} {
			r := newSaveRig(t)
			if c.slug != "" {
				r.ents.ents[r.page.ID].Slug = c.slug
			}
			var name *string
			if c.taken {
				r.ents.addEntity(75, r.renderRig.page, "Other", "hello", entity.StatusDraft, `{"title":"T"}`, t0)
				name = new(string)
				*name = "Hello"
			}
			if c.publishErr != nil {
				r.a.deps.Content.Entities = &failingPublish{r.rec, c.publishErr}
			}
			out, err := r.a.saveBuilderDocSEO(context.Background(), nil, r.ents.ents[r.page.ID], jsontext.Value(c.doc), c.op, name, "", nil)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if c.taken && !strings.Contains(out.Note, "hello") {
				t.Errorf("%s: no taken note in %q", c.name, out.Note)
			}
			if c.publishErr != nil && !strings.Contains(out.Note, "could not be published") {
				t.Errorf("%s: no publish note in %q", c.name, out.Note)
			}
			if out.NoteSaved != c.want || out.NoteSaved != strings.HasPrefix(out.Note, "Saved") {
				t.Errorf("%s: NoteSaved = %v for %q, want %v", c.name, out.NoteSaved, out.Note, c.want)
			}
		}
	})

	t.Run("replies", func(t *testing.T) {
		t.Parallel()
		r := newSaveRig(t)
		pseudoDefault(t, r.rig)
		check := func(name, body string, e *entity.Entity, status int, wantErr string) {
			t.Helper()
			rec := r.postJSON(r.url(e, saveAction), "owner-token", body, nil)
			var out saveOut
			if err := jsonx.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("%s: %d %q", name, rec.Code, rec.Body)
			}
			if rec.Code != status || out.Error != wantErr {
				t.Errorf("%s: %d %q, want %d %q", name, rec.Code, out.Error, status, wantErr)
			}
		}
		check("too large", `{"doc":"`+strings.Repeat("x", builderSaveMaxBody)+`"}`, r.page, 413, P("This page is too large to save."))
		check("bad body", `{`, r.page, 400, P("Invalid request body."))
		check("unknown op", saveBody(1, saveDoc, "nope", ""), r.page, 400, P("Unknown save operation."))
		check("seo title", saveBody(1, saveDoc, "save", `,"seo":{"title":"`+strings.Repeat("x", 256)+`"}`), r.page, 422, P("Use at most 255 characters for the SEO title."))
		check("seo canonical", saveBody(1, saveDoc, "save", `,"seo":{"canonical":"nope"}`), r.page, 422, P("The canonical address must be a full http(s) address or start with /."))
		check("title too long", saveBody(1, saveDoc, "publish", `,"name":"`+strings.Repeat("x", 256)+`"`), r.page, 422, P("Use at most 255 characters for the title."))

		const lightbox = `{"v":2,"nodes":[{"id":"i1","t":"image","p":{"src":"/media/a.jpg","lightbox":true,"alt":""}}]}`
		code, out := r.save(t, r.page, saveBody(1, lightbox, "save", ""))
		if code != 200 || out.Note != pl.Plural(msgBuilderNoteLightbox, 1) || out.Note == adminEnglish().Plural(msgBuilderNoteLightbox, 1) {
			t.Errorf("lightbox note: %d %q", code, out.Note)
		}
		r.ents.ents[r.page.ID].Status = entity.StatusPublished
		v := r.ents.ents[r.page.ID].Version
		check("autosave on published", saveBody(v, saveDoc, "autosave", ""), r.page, 409, P("Only drafts autosave. Use Update."))
		check("publish on published", saveBody(v, saveDoc, "publish", ""), r.page, 409, P("Only drafts can be published. Use Update."))
	})
}

// The builder's JSON replies (section form, entry list, blocks, templates,
// paste, node versions) and the translations 404 read the user's language.
func TestBuilderRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	errorOf := func(t *testing.T, body []byte) (string, string) {
		t.Helper()
		var m map[string]string
		if err := jsonx.Unmarshal(body, &m); err != nil {
			t.Fatalf("%v: %q", err, body)
		}
		return m["error"], m["code"]
	}

	t.Run("section form", func(t *testing.T) {
		t.Parallel()
		r := newBuilderRenderRig(t)
		pseudoDefault(t, r.rig)
		for _, c := range []struct {
			name string
			form url.Values
			want string
			code string
		}{
			{"unknown type", url.Values{"type": {"nosuch"}, "node": {"n1"}, "mode": {"decode"}, "prev": {"{}"}}, "This section type is not in the theme.", "unknown_type"},
			{"unknown mode", url.Values{"type": {"hero"}, "node": {"n1"}, "mode": {"nope"}, "prev": {"{}"}}, "Unknown mode.", ""},
		} {
			rec := r.do("POST", r.url(r.page, "/builder/component"), "owner-token", c.form, nil)
			if msg, code := errorOf(t, rec.Body.Bytes()); msg != P(c.want) || code != c.code {
				t.Errorf("%s: %d %q %q, want %q %q", c.name, rec.Code, msg, code, P(c.want), c.code)
			}
		}
	})

	t.Run("entry list", func(t *testing.T) {
		t.Parallel()
		r := newEntryListRig(t)
		pseudoDefault(t, r.rig)
		out := r.entryListForm(t, entryListType, nil)
		for _, en := range []string{"Select a content type", "Any attribute"} {
			if !strings.Contains(out.HTML, escaped(en)) {
				t.Errorf("missing placeholder %q in the form", en)
			}
		}
		code, got := r.component(t, url.Values{"type": {entryListType}, "node": {"e1"}, "mode": {"decode"}, "prev": {"{}"}, "n.e1.c.order": {"menu_order"}})
		want := P("Menu order needs a content type that can be reordered. Choose a content type or another order.")
		if code != 200 || len(got.Errors["order"]) != 1 || got.Errors["order"][0] != want {
			t.Errorf("order: %d %+v, want %q", code, got.Errors, want)
		}
	})

	t.Run("blocks templates paste versions", func(t *testing.T) {
		t.Parallel()
		r := newReuseRig(t)
		pseudoDefault(t, r.rig)
		reply := func(rec *httptest.ResponseRecorder, status int, want string) {
			t.Helper()
			if msg, _ := errorOf(t, rec.Body.Bytes()); rec.Code != status || msg != P(want) {
				t.Errorf("%d %q, want %d %q", rec.Code, msg, status, P(want))
			}
		}
		const doc = `{"v":2,"nodes":[{"id":"c1","t":"container"}]}`
		block := r.url(r.page, "/builder/block")
		reply(r.postJSON(block, "owner-token", `{"name":" ","nodeId":"c1","doc":`+doc+`}`, nil), 422, "Name the block, using at most 255 characters.")
		reply(r.postJSON(block, "owner-token", `{"name":"B","nodeId":"nope","doc":`+doc+`}`, nil), 422, "That element is not in the page.")
		reply(r.do("GET", "/admin/builder/blocks/"+fid(999).String(), "owner-token", nil, nil), 404, "No such block.")
		reply(r.do("GET", "/admin/builder/blocks/nope", "owner-token", nil, nil), 404, "No such block.")

		tpl := r.url(r.page, "/builder/template")
		reply(r.postJSON(tpl, "owner-token", `{"name":" ","page":true,"doc":`+doc+`}`, nil), 422, "Name the template, using at most 255 characters.")
		reply(r.postJSON(tpl, "owner-token", `{"name":"T","nodeId":"nope","doc":`+doc+`}`, nil), 422, "That element is not in the page.")
		reply(r.do("GET", "/admin/builder/templates/"+fid(999).String(), "owner-token", nil, nil), 404, "No such template.")

		reply(r.postJSON(r.url(r.page, "/builder/paste"), "owner-token", `{"hm":"doc"}`, nil), 422, "The clipboard does not hold copied elements.")
		reply(r.postJSON(r.url(r.page, "/builder/paste"), "owner-token", `{`, nil), 400, "Invalid request body.")

		v := newVersionsRig(t)
		pseudoDefault(t, v.rig)
		reply(v.do("GET", v.url(v.page, "/builder/node-versions"), "owner-token", nil, nil), 400, "Say which element.")
	})

	t.Run("translations 404", func(t *testing.T) {
		t.Parallel()
		r := builderTranslationsRig(t)
		pseudoDefault(t, r.rig)
		url := r.path()[:strings.LastIndex(r.path(), "/")] + "/builder/translations"
		rec := r.do("GET", url, "owner-token", nil, nil)
		body := rec.Body.String()
		if rec.Code != http.StatusNotFound || !strings.Contains(body, escaped("No translations")) || !strings.Contains(body, escaped("This page has no translations.")) {
			t.Errorf("%d\n%s", rec.Code, firstLines(body, 12))
		}
	})

	// Replies the rigs do not reach: the id reads the pack, English is today's text.
	t.Run("ids", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct{ id, en string }{
			{msgBuilderFormTooLarge, "The form is too large."},
			{msgBuilderInvalidNodeID, "Invalid node id."},
			{msgBuilderContentNotObject, "The current content is not a JSON object."},
			{msgBuilderSectionFormFail, "The section form could not be built."},
			{msgBuilderBadTextIndex, "Invalid text index."},
			{msgBuilderStaleText, "This text changed or cannot be edited here."},
			{msgBuilderBlocksUnavailable, "Blocks are not available on this site."},
			{msgBuilderNotInSelection, "That element is not in the selection."},
			{msgBuilderBlockEmpty, "There is nothing to put in a block yet."},
			{msgBuilderBlockBuildFail, "The block could not be built."},
			{msgBuilderBlockPartSlot, "A block cannot hold the Content slot of a layout part."},
			{msgBuilderBlockCreateFail, "The block could not be created."},
			{msgBuilderBlockUnreadable, "This block has no readable content."},
			{msgBuilderUsageLoadFail, "The usage list could not be loaded."},
			{msgBuilderTemplatesUnavailable, "Templates are not available on this site."},
			{msgBuilderTemplateDescLong, "Use at most 1000 characters for the description."},
			{msgBuilderTemplateEmpty, "There is nothing to save as a template yet."},
			{msgBuilderTemplateBuildFail, "The template could not be built."},
			{msgBuilderTemplatePartSlot, "A template cannot hold the Content slot of a layout part."},
			{msgBuilderTemplateTooLarge, "This is too large to save as a template."},
			{msgBuilderTemplateSaveFail, "The template could not be saved."},
			{msgBuilderTemplateLoadFail, "The template could not be loaded."},
			{msgBuilderTemplateNothing, "This template has nothing this version can insert."},
			{msgBuilderPasteTooLarge, "This is too large to paste."},
			{msgBuilderPastePartSlot, "The Content slot of a layout part cannot be pasted."},
		} {
			if got := adminEnglish().T(c.id); got != c.en {
				t.Errorf("%s in English = %q", c.id, got)
			}
			if got := pl.T(c.id); got != P(c.en) {
				t.Errorf("%s in the pack = %q", c.id, got)
			}
		}
		const typ = "The section type “{type}” is not in this theme."
		if got := adminEnglish().T(msgBuilderTemplateSectionType, i18n.A("type", "hero")); got != "The section type “hero” is not in this theme." {
			t.Errorf("section type in English = %q", got)
		}
		if got, want := pl.T(msgBuilderTemplateSectionType, i18n.A("type", "hero")), i18n.Format(P(typ), i18n.A("type", "hero")); got != want {
			t.Errorf("section type in the pack = %q", got)
		}
	})
}
