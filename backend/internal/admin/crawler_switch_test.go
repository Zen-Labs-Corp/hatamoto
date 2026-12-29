package admin

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/core/internal/entity"
)

const crawlerHint = "Save with the switch on to preview it."

func TestBlogEditorCrawlerSwitch(t *testing.T) {
	t.Parallel()

	t.Run("off", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		body := r.get(t, "owner-token", r.path(), "")
		f := parseForm(t, body)
		if f.Get("seo_crawler") != "" || f.Get("_seo_crawler") != "1" {
			t.Errorf("switch should be unchecked with its marker: %q %q", f.Get("seo_crawler"), f.Get("_seo_crawler"))
		}
		has(t, body, crawlerHint, `aria-describedby="seo_crawler-help seo_crawler-note"`)
		lacks(t, body, `/edit/crawler-sheet`)
		if at, seo := strings.Index(body, `name="seo_crawler"`), strings.Index(body, `id="be-tabpanel-seo"`); seo < 0 || at < seo {
			t.Errorf("the switch is not in the SEO and AEO panel: %d %d", at, seo)
		}
	})

	t.Run("on, builder wired", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		r.a.deps.CrawlerSheet = func(*http.Request, *entity.Entity) (string, error) { return "# x\n", nil }
		f := r.form(t)
		f.Set("_op", "save")
		f.Set("seo_crawler", "true")
		if rec := r.post(r.path(), f); rec.Code != 303 {
			t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
		}
		body := r.get(t, "owner-token", r.path(), "")
		if got := parseForm(t, body).Get("seo_crawler"); got != "true" {
			t.Errorf("reloaded switch: %q", got)
		}
		href := "/admin/entities/" + r.ent.ID.String() + "/edit/crawler-sheet"
		has(t, body, `href="`+href+`"`, `target="_blank"`, `rel="noopener"`)
		lacks(t, body, crawlerHint)
		rec := r.do("GET", href, "owner-token", nil, nil)
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Errorf("preview: %d %q", rec.Code, rec.Header().Get("Content-Type"))
		}
	})

	t.Run("on, builder nil", func(t *testing.T) {
		t.Parallel()
		r := newBlogRig(t)
		f := r.form(t)
		f.Set("_op", "save")
		f.Set("seo_crawler", "true")
		if rec := r.post(r.path(), f); rec.Code != 303 {
			t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
		}
		body := r.get(t, "owner-token", r.path(), "")
		has(t, body, crawlerHint)
		lacks(t, body, `/edit/crawler-sheet`)
	})
}
