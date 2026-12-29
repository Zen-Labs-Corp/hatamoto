package admin

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/a11y"
	"hatamoto.dev/core/internal/authztest"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/user"
)

// answerPageURL is the detail address of the first default answer page.
func answerPageURL(extra string) string {
	return "/admin/analytics/answers?page=" + answerIDs()[0].String() + extra
}

func TestAnswerPage(t *testing.T) {
	t.Parallel()

	t.Run("scored", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{fetch7d: 41, fetch30d: 180}, seedAnswerEntities(t))
		rec := g.do("GET", answerPageURL("&from=2026-01-01&to=2026-01-03"), "owner-token", nil, nil)
		body := rec.Body.String()
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		for _, want := range []string{
			"<h1>Entity 1</h1>", "AI fetches, last 30 days", "AI fetches, last 7 days", "180", "41",
			"Likely quoted", "Likely skipped", "hm-badge--success", "hm-badge--warning",
			`Vague: &#34;`, "Quotable facts", "Edit this page",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("detail missing %q", want)
			}
		}
		fix := cardOf(t, body, "w-an-fix")
		if !strings.Contains(fix, "<ol>") || !strings.Contains(fix, "Replace &#34;") {
			t.Errorf("fixes card = %s", fix)
		}
		current := regexp.MustCompile(`(?s)aria-current="page">.*?<span>([^<]*)</span>`).FindStringSubmatch(body[strings.Index(body, `class="hm-subnav"`):])
		if current == nil || current[1] != "Answers" {
			t.Errorf("current sub nav item = %v, want Answers", current)
		}
		if !strings.Contains(body, `href="/admin/analytics/answers?from=2026-01-01&amp;to=2026-01-03"`) {
			t.Error("crumb back to the list lost the range")
		}
	})

	t.Run("escaping", func(t *testing.T) {
		t.Parallel()
		ents := seedAnswerEntities(t)
		schema := ents.schemas[0]
		raw, err := jsonx.Marshal(map[string]any{"content": `<p>We opened in 2014 &lt;b&gt;bold&lt;/b&gt; in a town of 900 people.</p><script>alert(1)</script><p>Our <b>team</b> grew to 40 people in March 2020.</p>`})
		if err != nil {
			t.Fatal(err)
		}
		e := ents.addEntity(9, schema, "Escaped", "escaped", entity.StatusPublished, string(raw), t0)
		g := answersRig(t, &fakeAgentStats{}, ents)
		rec := g.do("GET", "/admin/analytics/answers?page="+e.ID.String(), "owner-token", nil, nil)
		body := rec.Body.String()
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		text := cardOf(t, body, "w-an-text")
		if strings.Contains(body, "alert(1)") || strings.Contains(body, "<script>alert") {
			t.Error("body script reached the page")
		}
		if !strings.Contains(text, "&lt;b&gt;bold&lt;/b&gt;") || strings.Contains(text, "<b>") {
			t.Errorf("sentence text is not escaped: %s", text)
		}
		if !strings.Contains(text, "team") {
			t.Error("text of an inline tag is missing")
		}
	})

	t.Run("states", func(t *testing.T) {
		t.Parallel()
		ents := seedAnswerEntities(t)
		raw, err := jsonx.Marshal(map[string]any{"page_doc": map[string]any{"blocks": []any{"x"}}})
		if err != nil {
			t.Fatal(err)
		}
		blocks := ents.addEntity(9, ents.schemas[0], "Blocks", "blocks", entity.StatusPublished, string(raw), t0)
		g := answersRig(t, &fakeAgentStats{}, ents)
		get := func(id uuid.UUID) string {
			rec := g.do("GET", "/admin/analytics/answers?page="+id.String(), "owner-token", nil, nil)
			if rec.Code != 200 {
				t.Fatalf("status %d", rec.Code)
			}
			return rec.Body.String()
		}
		if body := get(answerIDs()[2]); !strings.Contains(body, "Quotability is checked for English text only.") || strings.Contains(body, "Likely quoted") {
			t.Error("nl page is not marked English only")
		}
		if body := get(answerIDs()[1]); !strings.Contains(body, "This page has no paragraph text to score.") || strings.Contains(body, "0%") {
			t.Error("empty page is not marked as having no text")
		}
		if body := get(blocks.ID); !strings.Contains(body, "Built with blocks") || strings.Contains(body, "Likely quoted") {
			t.Error("page-builder page is not marked as not scored")
		}
	})

	t.Run("draft note", func(t *testing.T) {
		t.Parallel()
		ents := seedAnswerEntities(t)
		ents.ents[answerIDs()[0]].Status = entity.StatusDraft
		g := answersRig(t, &fakeAgentStats{}, ents)
		if body := g.do("GET", answerPageURL(""), "owner-token", nil, nil).Body.String(); !strings.Contains(body, "Not published: AI agents cannot fetch this page.") {
			t.Error("draft has no note")
		}
	})

	t.Run("not found and unavailable", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{}, seedAnswerEntities(t))
		for _, id := range []string{"nope", uuid.NewString()} {
			rec := g.do("GET", "/admin/analytics/answers?page="+id, "owner-token", nil, nil)
			if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "Back to Answers") {
				t.Errorf("page=%s: status %d", id, rec.Code)
			}
		}
		if rec := newRig(t).do("GET", answerPageURL(""), "owner-token", nil, nil); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("no stats: status %d, want 503", rec.Code)
		}
		nostore := answersRig(t, &fakeAgentStats{}, nil)
		if rec := nostore.do("GET", answerPageURL(""), "owner-token", nil, nil); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("no entity store: status %d, want 503", rec.Code)
		}
	})

	t.Run("fetch error", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{fetchErr: http.ErrAbortHandler}, seedAnswerEntities(t))
		rec := g.do("GET", answerPageURL(""), "owner-token", nil, nil)
		body := rec.Body.String()
		if rec.Code != 200 || strings.Count(body, "Not available") != 2 || !strings.Contains(body, "Likely skipped") {
			t.Errorf("status %d, not available x%d", rec.Code, strings.Count(body, "Not available"))
		}
	})

	t.Run("edit link", func(t *testing.T) {
		t.Parallel()
		var readOnly uuid.UUID
		g := newRig(t, func(d *Deps) {
			d.Growth.Agents, d.Growth.Referrals = &fakeAgentStats{}, fakeReferrals{}
			d.Content.Entities = seedAnswerEntities(t)
			u := &user.User{ID: uuid.New(), Email: "ro@example.com", Role: user.RoleReadOnly}
			d.Users.(fakeUsers)[u.ID] = u
			readOnly = u.ID
		})
		id := answerIDs()[0].String()
		body := g.do("GET", answerPageURL(""), "owner-token", nil, nil).Body.String()
		if !regexp.MustCompile(`href="/admin/entities/` + id + `(/edit)?"[^>]*><span>Edit this page`).MatchString(body) {
			t.Error("owner has no edit link to the entity")
		}
		rec := g.do("GET", answerPageURL(""), g.freshToken(readOnly), nil, nil)
		switch rec.Code {
		case 200:
			if strings.Contains(rec.Body.String(), "Edit this page") {
				t.Error("read-only user sees the edit button")
			}
		default:
			t.Errorf("read-only user: status %d", rec.Code)
		}
	})

	t.Run("list link", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{}, seedAnswerEntities(t))
		body := g.do("GET", "/admin/analytics/answers?from=2026-01-01&to=2026-01-03", "owner-token", nil, nil).Body.String()
		want := `href="/admin/analytics/answers?from=2026-01-01&amp;page=` + answerIDs()[0].String() + `&amp;to=2026-01-03"`
		if !strings.Contains(body, want) {
			t.Errorf("list has no detail link %s", want)
		}
	})

	t.Run("a11y", func(t *testing.T) {
		t.Parallel()
		g := answersRig(t, &fakeAgentStats{fetch7d: 1, fetch30d: 2}, seedAnswerEntities(t))
		body := g.do("GET", answerPageURL(""), "owner-token", nil, nil).Body.String()
		if issues := a11y.Check(body, a11y.Options{Page: true}); len(issues) > 0 {
			t.Errorf("a11y: %v", issues)
		}
	})
}

// answerSchemaFreeStore fails every schema read: the detail must use the
// schema GetEntity already joined, not read it again.
type answerSchemaFreeStore struct{ *fakeEntities }

func (answerSchemaFreeStore) GetSchema(context.Context, uuid.UUID) (*entity.EntitySchema, error) {
	return nil, http.ErrAbortHandler
}

func TestAnswerPageKeepsLoadedSchema(t *testing.T) {
	t.Parallel()
	var gotSlug string
	g := newRig(t, func(d *Deps) {
		d.Growth.Agents, d.Growth.Referrals = &fakeAgentStats{}, fakeReferrals{}
		d.Content.Entities = answerSchemaFreeStore{seedAnswerEntities(t)}
		d.Content.PublicPath = func(_ context.Context, e *entity.Entity) string {
			if e.Schema != nil {
				gotSlug = e.Schema.Slug
			}
			return "/p/" + e.Slug
		}
	})
	rec := g.do("GET", answerPageURL(""), "owner-token", nil, nil)
	if rec.Code != 200 || gotSlug != "page" {
		t.Errorf("status %d, schema slug seen by PublicPath %q, want page", rec.Code, gotSlug)
	}
}

func TestAnswerPageNameFallsBackToPath(t *testing.T) {
	t.Parallel()
	ents := seedAnswerEntities(t)
	ents.ents[answerIDs()[0]].Name = ""
	g := answersRig(t, &fakeAgentStats{}, ents)
	rec := g.do("GET", answerPageURL(""), "owner-token", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<h1>/e1</h1>") {
		t.Errorf("status %d, heading is not the path", rec.Code)
	}
}

// A page the viewer may not read is the shared 404 and never shows its text.
// The authorizer is process-wide, so this test is not parallel.
func TestAnswerPageReadRefused(t *testing.T) {
	ents := seedAnswerEntities(t)
	ents.ents[answerIDs()[0]].Status = entity.StatusDraft
	g := answersRig(t, &fakeAgentStats{}, ents)
	authztest.Use(t, authztest.Func(func(ctx context.Context, s authz.Subject, a authz.Action, o authz.Object) (bool, error) {
		if a == authz.ActionEntityRead && o.Status == string(entity.StatusDraft) {
			return false, nil
		}
		return authz.Default().Can(ctx, s, a, o)
	}))
	rec := g.do("GET", answerPageURL(""), "owner-token", nil, nil)
	body := rec.Body.String()
	if rec.Code != http.StatusNotFound || !strings.Contains(body, "Back to Answers") || strings.Contains(body, "We opened in 2014") {
		t.Errorf("status %d, body leaks or lacks the 404 page", rec.Code)
	}
}
