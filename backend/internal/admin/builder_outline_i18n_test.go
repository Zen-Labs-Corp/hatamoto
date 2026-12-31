package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
	"hatamoto.dev/core/internal/user"
)

// The no-JS page outline reads its text in the user's language.
func TestOutlineFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	t.Run("kind names and legends", func(t *testing.T) {
		t.Parallel()
		for k, en := range map[string]string{"ref": "Component", "component": "Theme section", "accorditem": "Accordion item",
			"tabpanel": "Tab panel", "loopempty": "Empty state", "richtext": "Rich text"} {
			if got := kindTitle(pl, k, nil); got != P(en) {
				t.Errorf("%s = %q, want %q", k, got, P(en))
			}
		}
		n := &builder.Node{T: "heading", P: map[string]any{"text": "Hi"}}
		want := i18n.Format(P("{kind} “{text}”"), i18n.A("kind", "Heading"), i18n.A("text", "Hi"))
		if got := nodeLabel(pl, n, nil, map[string]builder.KindInfo{"heading": {Kind: "heading", Label: "Heading"}}); got != want {
			t.Errorf("legend = %q, want %q", got, want)
		}
		if got := nodeLabel(pl, &builder.Node{T: "component"}, nil, nil); got != P("Section") {
			t.Errorf("section = %q", got)
		}
	})

	t.Run("contact button props", func(t *testing.T) {
		t.Parallel()
		n := &builder.Node{ID: "b1", T: "contactbutton", P: map[string]any{"channel": "whatsapp"}}
		st := &outlineState{raw: map[string]string{}, nodeErrs: map[string][]string{}}
		ch := outlineProperty(pl, n, builder.PropInfo{Key: "channel", Type: "string", Enum: []any{"whatsapp", "call", "sms", "email"}}, "Contact button", st)
		var got []string
		for _, o := range ch.Options {
			got = append(got, o.Label)
		}
		want := []string{P("Default"), P("WhatsApp"), P("Phone"), P("SMS"), P("Email")}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("channel options = %v, want %v", got, want)
		}
		to := outlineProperty(pl, n, builder.PropInfo{Key: "to", Type: "string"}, "Contact button", st)
		if to.Label != P("Number / address") || to.Help != P("Leave blank to use the business profile.") {
			t.Errorf("to = %q / %q", to.Label, to.Help)
		}
		if msg := outlineProperty(pl, n, builder.PropInfo{Key: "message", Type: "string"}, "Contact button", st); msg.Label != P("Prefilled message") {
			t.Errorf("message label = %q", msg.Label)
		}
		html := &builder.Node{ID: "t1", T: "text"}
		if h := outlineProperty(pl, html, builder.PropInfo{Key: "html", Type: "string"}, "Text", st); h.Help != P("Inline markup (bold, italic, links). Overrides Text when set.") {
			t.Errorf("html help = %q", h.Help)
		}
	})

	t.Run("new node problem", func(t *testing.T) {
		t.Parallel()
		if _, problem := newOutlineNode(pl, "", nil); problem != P("Choose the kind of element to add.") {
			t.Errorf("problem = %q", problem)
		}
	})

	t.Run("pages", func(t *testing.T) {
		t.Parallel()
		r := newOutlineRig(t)
		pseudoDefault(t, r.rig)
		code, body := r.get(t, "?outline=1")
		if code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		if !strings.Contains(body, ">"+escaped("Section: {name}", i18n.A("name", "Hero"))+"<") {
			t.Errorf("missing the theme section option")
		}
		if !strings.Contains(body, escaped("{prop} source", i18n.A("prop", "Text"))) {
			t.Errorf("missing the bind select label")
		}
		wantAt(t, body, ">", "Literal value", "<")

		f := outlineForm(t, body)
		rec := r.post(f, "del.t1")
		wantAt(t, rec.Body.String(), "", "Removed from the draft. Save to keep the change.", "")
		f = outlineForm(t, body)
		f.Set("add_kind", "")
		wantAt(t, r.post(f, "add").Body.String(), "", "Choose the kind of element to add.", "")

		f = outlineForm(t, body)
		f.Set("name", strings.Repeat("x", 256))
		rec = r.post(f, "save")
		out := rec.Body.String()
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(out, P("Title")) || !strings.Contains(out, P("Use at most 255 characters")) {
			t.Errorf("summary: %d\n%s", rec.Code, firstLines(out, 12))
		}

		big := url.Values{"doc": {strings.Repeat("a", previewMaxBody+10)}}
		rec = r.post(big, "save")
		if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), P("This page is too large to save from the outline form.")) ||
			!strings.Contains(rec.Body.String(), P("Too large")) {
			t.Errorf("413: %d\n%s", rec.Code, firstLines(rec.Body.String(), 12))
		}

		f = outlineForm(t, body)
		if rec = r.post(f, "save"); flashText(t, rec) != P("Saved.") {
			t.Errorf("save flash = %q", flashText(t, rec))
		}
		f = outlineForm(t, body)
		f.Set("version", strconv.Itoa(r.entity().Version))
		if rec = r.post(f, "publish"); rec.Code != 303 || flashText(t, rec) != P("Saved and published.") {
			t.Errorf("publish: %d %s", rec.Code, firstLines(rec.Body.String(), 8))
		}
	})

	t.Run("template", func(t *testing.T) {
		t.Parallel()
		r := newOutlineRig(t)
		pseudoDefault(t, r.rig)
		r.setDoc(`{"v":2,"nodes":[{"id":"c1","t":"container","p":{"tag":"div"},"c":[{"id":"h1","t":"heading","p":{"text":"Hi","level":2}}]},` +
			`{"id":"b1","t":"heading","p":{"level":2},"b":{"text":"entity.attributes.title"}},{"id":"o1","t":"zz_gone"},{"id":"u1","t":"component","p":{"type":"nosuch","content":{}}}]}`)
		code, body := r.get(t, "?outline=1")
		if code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		wantAt(t, body, `<h2 class="hm-bo__h" id="bo-title">`, "Page outline", "<")
		wantAt(t, body, ">", "Add to the end of the page", "<")
		wantAt(t, body, ">", "Kind of element", "</label>")
		wantAt(t, body, `<option value="">`, "Choose a kind", "</option>")
		wantAll(t, body, "Add to the end", "Page details")
		wantAt(t, body, ">", "Attribute path", "</label>")
		wantAt(t, body, ">", "Save draft", "<")
		wantAt(t, body, ">", "Move up", "<")
		wantAt(t, body, ">", "Move down", "<")
		wantAt(t, body, ">", "Remove", "<")
		wantAt(t, body, ">", "Add after", "<")
		wantAt(t, body, ">", "Add inside", "<")
		wantAt(t, body, ">", "The active theme has no section of this type, so its content is kept as it is.", "<")
		if !strings.Contains(body, ">"+escaped("Widget “{kind}” is not installed. Its content is kept as it is; you can still move or delete it.", i18n.A("kind", "zz_gone"))+"<") {
			t.Error("missing the orphan note")
		}
		// The child proves the nested define reads the view's language.
		legend := i18n.Format(P("{kind} “{text}”"), i18n.A("kind", "Heading"), i18n.A("text", "Hi"))
		for _, c := range []struct{ en, aria string }{
			{"Actions for {name}", `aria-label="`}, {"Move up {name}", `aria-label="`}, {"Move down {name}", `aria-label="`},
			{"Remove {name}", `aria-label="`}, {"Add after {name}", `aria-label="`}, {"Add inside {name}", `aria-label="`},
		} {
			for _, name := range []string{legend, "Container"} {
				if c.en == "Add inside {name}" && name == legend {
					continue // a heading holds nothing
				}
				if !strings.Contains(body, c.aria+escaped(c.en, i18n.A("name", name))+`"`) {
					t.Errorf("missing %s for %q", c.en, name)
				}
			}
		}
		if want := ">" + escaped("Kind of element to add next to {name}", i18n.A("name", legend)) + "<"; !strings.Contains(body, want) {
			t.Errorf("missing the kind label of the child")
		}
		for _, en := range []string{"Page outline", "Save draft", "Choose a kind", "Attribute path", "Add inside"} {
			if strings.Contains(body, ">"+en+"<") || strings.Contains(body, `">`+en+"<") {
				t.Errorf("English %q left in the outline", en)
			}
		}

		// empty page
		r.setDoc(`{"v":2,"nodes":[]}`)
		_, body = r.get(t, "?outline=1")
		wantAt(t, body, ">", "This page has no elements yet. Add one below.", "<")

		// published: Update; 422 summary heading in the pack
		r.entity().Status = entity.StatusPublished
		_, body = r.get(t, "?outline=1")
		wantAt(t, body, ">", "Update", "<")
		f := outlineForm(t, body)
		f.Set("name", strings.Repeat("x", 256))
		rec := r.post(f, "save")
		wantAt(t, rec.Body.String(), `class="hm-formerrors__title">`, "There is a problem with this form", "<")
	})
	// The Publish and Send-for-review buttons and the hidden text of the review-off placeholder.
	t.Run("publish and review buttons", func(t *testing.T) {
		t.Parallel()
		outline := func(c *contentRig, tok string, e *entity.Entity) string {
			return c.do("GET", "/admin/entities/"+e.ID.String()+"/edit?outline=1", tok, nil, nil).Body.String()
		}

		c, users := newRolesRig(t)
		pseudoDefault(t, c.rig)
		owner := builderRulesPage(c, users[user.RoleAuthor], entity.StatusDraft)
		body := outline(c, "owner-token", owner)
		wantAt(t, body, ">", "Publish", "<")
		if strings.Contains(body, ">Publish<") {
			t.Error("English Publish left in the outline")
		}

		contrib := users[user.RoleContributor]
		body = outline(c, c.freshToken(contrib.ID), builderRulesPage(c, contrib, entity.StatusDraft))
		wantAt(t, body, ">", "Send for review", "<")
		wantAt(t, body, `id="bo-review-why">`, "Review is off. An editor or reviewer publishes this draft.", "<")

		rc, rusers, _ := newReviewEditorRig(t, &fakeReviewFlow{held: true})
		pseudoDefault(t, rc.rig)
		author := rusers[user.RoleAuthor]
		body = outline(rc, rc.freshToken(author.ID), builderRulesPage(rc, author, entity.StatusDraft))
		wantAt(t, body, ">", "Send for review", "<")
		if strings.Contains(body, ">Send for review<") {
			t.Error("English Send for review left in the outline")
		}
	})
}
