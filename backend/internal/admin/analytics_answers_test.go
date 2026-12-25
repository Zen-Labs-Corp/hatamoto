package admin

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/seopanel"
)

// answersBody is the English body of the first answer page: two facts-or-not
// sentences, a heading and a script the scorer must leave out.
const answersBody = `<p>We opened in 2014 in a small town. We are a very popular company that offers many great solutions.</p><h2>Ignored heading 99</h2><script>var x = 1;</script>`

// seedAnswerEntities stores the three default answer pages: a scorable English
// page, an English page without text, and a Dutch page.
func seedAnswerEntities(t *testing.T) *fakeEntities {
	t.Helper()
	ents := newFakeEntities()
	schema := ents.addSchema(1, "Page", "page", `{"type":"object"}`, `{}`, false)
	attrs := func(body string) string {
		raw, err := jsonx.Marshal(map[string]any{"content": body})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for i, tc := range []struct{ locale, body string }{{"en", answersBody}, {"en", ""}, {"nl", answersBody}} {
		e := ents.addEntity(i+1, schema, "Entity "+strconv.Itoa(i+1), "e"+strconv.Itoa(i+1), entity.StatusPublished, attrs(tc.body), t0)
		delete(ents.ents, e.ID)
		e.ID, e.Locale = answerIDs()[i], tc.locale
		ents.ents[e.ID] = e
	}
	return ents
}

func answersRig(t *testing.T, fs *fakeAgentStats, ents EntityStore) *rig {
	t.Helper()
	return newRig(t, func(d *Deps) {
		d.Growth.Agents, d.Growth.Referrals = fs, fakeReferrals{}
		d.Content.Entities = ents
	})
}

func TestAnswersPage(t *testing.T) {
	t.Parallel()

	t.Run("list", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{}, seedAnswerEntities(t))
		rec := g.do("GET", "/admin/analytics/answers", "owner-token", nil, nil)
		body := rec.Body.String()
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		qa := seopanel.PageQuotability(answersBody, "en")
		pct, ok := qa.Percent()
		if !ok || qa.Total == 0 {
			t.Fatalf("fixture is not scorable: %+v", qa)
		}
		card := cardOf(t, body, "w-an-list")
		for _, want := range []string{
			"<h1>What will they quote?</h1>", "rule-based estimate",
			">Page</th>", ">AI fetches</th>", ">Quotable facts</th>", ">Quotable</th>",
			"412", strconv.Itoa(qa.Quotable) + " of " + strconv.Itoa(qa.Total), strconv.Itoa(pct) + "%",
			"No text", "English only", "Not scored", "About &lt;us&gt;",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("answers page missing %q", want)
			}
		}
		if strings.Contains(body, "About <us>") {
			t.Error("page name is not escaped")
		}
		// two of the three pages are not scored: only the scored one shows a percentage
		if n := strings.Count(card, "%</td>"); n != 1 {
			t.Errorf("%d percentage cells, want 1", n)
		}
		last := -1
		for _, p := range []string{"/guides/how-to-pack", "/about", "/pricing"} {
			i := strings.Index(card, p)
			if i < 0 || i < last {
				t.Errorf("%s is missing or out of order", p)
			}
			last = i
		}
		current := regexp.MustCompile(`(?s)aria-current="page">.*?<span>([^<]*)</span>`).FindStringSubmatch(body[strings.Index(body, `class="hm-subnav"`):])
		if current == nil || current[1] != "Answers" {
			t.Errorf("sub nav current = %v, want Answers", current)
		}
		if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
			t.Errorf("a11y: %v", issues)
		}
	})

	t.Run("page builder body", func(t *testing.T) {
		t.Parallel()
		ents := newFakeEntities()
		schema := ents.addSchema(1, "Page", "page", `{"type":"object"}`, `{}`, false)
		id := answerIDs()[0]
		e := ents.addEntity(1, schema, "Entity 1", "e1", entity.StatusPublished, `{"page_doc":{"blocks":[{"type":"hero"}]}}`, t0)
		delete(ents.ents, e.ID)
		e.ID, e.Locale = id, "en"
		ents.ents[e.ID] = e
		rows := []agents.PageRow{{Path: "/home", EntityID: &id, Hits: 7, LastDay: day(-1)}}
		g := answersRig(t, &fakeAgentStats{answers: rows}, ents)
		rec := g.do("GET", "/admin/analytics/answers", "owner-token", nil, nil)
		card := cardOf(t, rec.Body.String(), "w-an-list")
		if !strings.Contains(card, "Built with blocks") || strings.Contains(card, "No text") {
			t.Errorf("builder page must read %q, not %q: %s", "Built with blocks", "No text", card)
		}
	})

	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{answers: []agents.PageRow{}}, seedAnswerEntities(t))
		rec := g.do("GET", "/admin/analytics/answers", "owner-token", nil, nil)
		if want := "No AI fetches yet in this period. Pages appear here once an AI agent reads them."; rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("status %d, empty copy missing", rec.Code)
		}
	})

	t.Run("error", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{answersErr: http.ErrAbortHandler}, seedAnswerEntities(t))
		rec := g.do("GET", "/admin/analytics/answers", "owner-token", nil, nil)
		if rec.Code != 500 || !strings.Contains(rec.Body.String(), "This part of the dashboard could not be loaded.") {
			t.Errorf("status %d", rec.Code)
		}
	})

	t.Run("no stats service", func(t *testing.T) {
		t.Parallel()
		g := newRig(t)
		if a, c := g.do("GET", "/admin/analytics/answers", "owner-token", nil, nil).Code, g.do("GET", "/admin/analytics/content", "owner-token", nil, nil).Code; a != 503 || a != c {
			t.Errorf("answers %d, content %d, want 503", a, c)
		}
	})

	t.Run("paging", func(t *testing.T) {
		t.Parallel()
		rows := make([]agents.PageRow, 30)
		for i := range rows {
			id := uuid.New()
			rows[i] = agents.PageRow{Path: "/p" + strconv.Itoa(i+1), EntityID: &id, Hits: int64(100 - i)}
		}
		g := answersRig(t, &fakeAgentStats{answers: rows}, seedAnswerEntities(t))
		count := func(target string) (int, string) {
			body := g.do("GET", target, "owner-token", nil, nil).Body.String()
			return strings.Count(cardOf(t, body, "w-an-list"), "Not checked"), body
		}
		n, body := count("/admin/analytics/answers")
		if n != 25 || !strings.Contains(body, "apage=2") {
			t.Errorf("page 1: %d rows, apage link %v", n, strings.Contains(body, "apage=2"))
		}
		// Row links carry ?page=<id>; the pager links must not.
		for _, href := range regexp.MustCompile(`href="([^"]*apage=[^"]*)"`).FindAllStringSubmatch(body, -1) {
			if strings.Contains(href[1], "?page=") || strings.Contains(href[1], "&amp;page=") {
				t.Errorf("pager link uses the page param: %s", href[1])
			}
		}
		if n, _ := count("/admin/analytics/answers?apage=2"); n != 5 {
			t.Errorf("page 2: %d rows, want 5", n)
		}
		if n, _ := count("/admin/analytics/answers?apage=9"); n != 5 {
			t.Errorf("page 9 clamps to the last page: %d rows, want 5", n)
		}
	})

	t.Run("no entity store", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{}, nil)
		rec := g.do("GET", "/admin/analytics/answers", "owner-token", nil, nil)
		if rec.Code != 200 || strings.Count(rec.Body.String(), "Not checked") != 3 {
			t.Errorf("status %d, want 200 with three Not checked rows", rec.Code)
		}
	})

	t.Run("authz", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{}, seedAnswerEntities(t))
		for _, token := range []string{"", "owner-token", "editor-token"} {
			a := g.do("GET", "/admin/analytics/answers", token, nil, nil)
			c := g.do("GET", "/admin/analytics/content", token, nil, nil)
			if a.Code != c.Code {
				t.Errorf("token %q: answers %d, content %d", token, a.Code, c.Code)
			}
			if token == "" && (a.Code != http.StatusSeeOther || !strings.Contains(a.Header().Get("Location"), "/login")) {
				t.Errorf("anon: %d %s", a.Code, a.Header().Get("Location"))
			}
		}
	})
}
