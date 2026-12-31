package admin

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// The component and part builders read the shell text in the user's language.
func TestBuilderComponentShellFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)

	t.Run("delete text per noun", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct{ noun, label, confirm string }{
			{"page", "Delete page", "This page and its version history will be deleted. This cannot be undone."},
			{"component", "Delete component", "This component and its version history will be deleted. This cannot be undone."},
			{"part", "Delete part", "This part and its version history will be deleted. This cannot be undone."},
			{"other", "Delete page", "This page and its version history will be deleted. This cannot be undone."},
		} {
			if l, cf := builderDeleteText(adminEnglish, c.noun); l != c.label || cf != c.confirm {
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
			if got := usageLabel(adminEnglish, c.n, c.capped); got != c.want {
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
