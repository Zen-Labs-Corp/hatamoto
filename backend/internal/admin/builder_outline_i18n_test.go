package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/builder"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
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
}
