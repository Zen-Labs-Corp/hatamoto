//go:build integration

package server

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/seopanel"
	"hatamoto.dev/core/internal/wasmhost"
	"hatamoto.dev/sdk"
)

// fakeRewriteRuntime is a rewrite source with a canned answer.
type fakeRewriteRuntime struct {
	plugin  string
	n       int
	texts   []sdk.RewriteText
	err     error
	called  int
	lastIn  sdk.AnswersRewriteValue
	lastCtx context.Context
}

func (f *fakeRewriteRuntime) RewriteSource() (pluginhost.RewriteSourceInfo, int) {
	return pluginhost.RewriteSourceInfo{Plugin: f.plugin}, f.n
}

func (f *fakeRewriteRuntime) RewriteUngranted() string { return "" }

func (f *fakeRewriteRuntime) Rewrite(ctx context.Context, _ string, in sdk.AnswersRewriteValue) ([]sdk.RewriteText, error) {
	f.called++
	f.lastIn, f.lastCtx = in, ctx
	return f.texts, f.err
}

// TestAnswerMakeDraft runs a press in the handler's order against a real
// database: the draft is one suggested edit that leaves the page alone until it
// is approved, a second press is refused, and the approved body holds the
// escaped rewrite with every other byte as it was.
func TestAnswerMakeDraft(t *testing.T) {
	t.Setenv("HATAMOTO_DEVELOPER_REGISTRY_URL", "off")
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 6, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))

	tag := uuid.NewString()[:8]
	plugin := "rw" + tag
	schemas := entity.NewPostgresSchemaRepository(db)
	sc, err := schemas.Create(ctx, &entity.CreateSchemaInput{Name: "ad " + tag, Slug: "ad-" + tag,
		Schema: jsontext.Value(`{"type":"object","properties":{"content":{"type":"string"}},"required":["content"]}`)})
	if err != nil {
		t.Fatal(err)
	}
	entSvc := entity.NewService(schemas, entity.NewPostgresEntityRepository(db), logger)
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_runs WHERE plugin = $1`, plugin)
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, sc.ID)
		_ = schemas.Delete(bg, sc.ID)
	})

	const sentence = "We are a very popular company that offers many great solutions."
	const body = `<p class='a'>` + sentence + `</p><!-- keep --><p>Second &amp; last.</p>`
	id := uuid.New()
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_entities (id, schema_id, name, slug, locale, status, published_at, attributes)
		VALUES ($1, $2, 'Draft page', $3, 'en', 'published', now(), jsonb_build_object('content', $4::text))`, id, sc.ID, "ad-"+tag, body); err != nil {
		t.Fatal(err)
	}

	eng := &changeset.Engine{DB: db, Logger: logger, Writers: map[changeset.Kind]changeset.KindWriter{
		changeset.KindEntity: changeset.EntityWriter{Svc: entSvc},
	}}
	rt := &fakeRewriteRuntime{plugin: plugin, n: 1, texts: []sdk.RewriteText{{ID: "s0", Text: "We serve 40 firms <b>well</b> & fast."}}}
	var d admin.AnswerDrafter = &answerDrafts{rt: rt, eng: eng, schemas: entSvc, log: logger}

	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := db.Pool().QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	openItems := func() int {
		return count(`SELECT count(*) FROM hatamoto_changeset_items WHERE suggested_by = $1 AND target_id = $2 AND result IS NULL`, "plugin:"+plugin, id.String())
	}

	// press does what handleAnswerDraft does after the lock.
	press := func() (int64, error) {
		t.Helper()
		p, n := d.Source()
		if n != 1 {
			t.Fatalf("source = %q, %d", p, n)
		}
		if _, open, err := d.OpenDraft(ctx, p, id); err != nil || open {
			t.Fatalf("open draft = %v, %v", open, err)
		}
		e, err := entSvc.GetEntity(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		qa := seopanel.PageQuotability(body, "en")
		var cand sdk.RewriteSentence
		for i, sn := range qa.Sentences {
			if !sn.Quotable {
				cand = sdk.RewriteSentence{ID: fmt.Sprintf("s%d", i), Text: sn.Text, Reason: sn.Reason}
				break
			}
		}
		if cand.Text != sentence || !seopanel.RewriteSpots(body, []string{cand.Text})[0] {
			t.Fatalf("candidate = %+v", cand)
		}
		texts, err := d.Rewrite(ctx, p, sdk.AnswersRewriteValue{Locale: "en", Sentences: []sdk.RewriteSentence{cand}})
		if err != nil {
			t.Fatal(err)
		}
		newBody, done := seopanel.ApplyRewrites(body, []seopanel.Rewrite{{Old: cand.Text, New: texts[0].Text}})
		if !done[0] {
			t.Fatal("rewrite not applied")
		}
		return d.StageDraft(ctx, p, e, "content", newBody)
	}

	cs, err := press()
	if err != nil {
		t.Fatal(err)
	}
	if n := openItems(); n != 1 {
		t.Fatalf("%d open items, want 1", n)
	}
	var attrs string
	if err := db.Pool().QueryRow(ctx, `SELECT attributes->>'content' FROM hatamoto_entities WHERE id = $1`, id).Scan(&attrs); err != nil || attrs != body {
		t.Fatalf("the page changed on staging: %q, %v", attrs, err)
	}
	if o, ok, err := d.OpenDraft(ctx, plugin, id); err != nil || !ok || o.ChangesetID != cs || time.Until(o.ExpiresAt) < 71*time.Hour {
		t.Errorf("open draft = %+v, %v, %v", o, ok, err)
	}
	edits, err := eng.ReviewSuggestedEdits(ctx, cs)
	if err != nil || len(edits) != 1 || edits[0].TargetID != id.String() {
		t.Fatalf("suggested edits = %+v, %v", edits, err)
	}

	// A second press while the first is open: refused, still one open item.
	before := count(`SELECT count(*) FROM hatamoto_changesets WHERE plugin = $1`, plugin)
	e, err := entSvc.GetEntity(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.StageDraft(ctx, plugin, e, "content", "<p>other</p>"); !errors.Is(err, admin.ErrAnswerDraftOpen) {
		t.Fatalf("second stage = %v, want ErrAnswerDraftOpen", err)
	}
	if n, after := openItems(), count(`SELECT count(*) FROM hatamoto_changesets WHERE plugin = $1`, plugin); n != 1 || after != before {
		t.Errorf("%d open items, changesets %d -> %d", n, before, after)
	}

	// What is staged holds the escaped rewrite and every other byte as it was.
	want := strings.Replace(body, sentence, "We serve 40 firms &lt;b&gt;well&lt;/b&gt; &amp; fast.", 1)
	var staged string
	if err := db.Pool().QueryRow(ctx, `SELECT payload->'attributes'->>'content' FROM hatamoto_changeset_items WHERE changeset_id = $1`, cs).Scan(&staged); err != nil || staged != want {
		t.Errorf("staged body = %q, want %q (%v)", staged, want, err)
	}

	// Approve and publish: the entity service tidies markup on write, so the
	// published body holds the escaped rewrite and the other paragraph.
	if err := eng.SetDecisions(ctx, cs, []int{1}, changeset.DecisionApproved); err != nil {
		t.Fatal(err)
	}
	if res, err := eng.PublishReviewed(ctx, cs); err != nil || res.Applied != 1 {
		t.Fatalf("publish = %+v, %v", res, err)
	}
	if err := db.Pool().QueryRow(ctx, `SELECT attributes->>'content' FROM hatamoto_entities WHERE id = $1`, id).Scan(&attrs); err != nil ||
		!strings.Contains(attrs, "We serve 40 firms &lt;b&gt;well&lt;/b&gt; &amp; fast.") || !strings.Contains(attrs, "<p>Second &amp; last.</p>") || strings.Contains(attrs, sentence) {
		t.Errorf("published body = %q, %v", attrs, err)
	}
	if _, ok, _ := d.OpenDraft(ctx, plugin, id); ok {
		t.Error("a decided draft still reads as open")
	}

	// The per-entry lock.
	release, ok := d.Begin(id)
	if !ok {
		t.Fatal("first Begin refused")
	}
	if _, ok := d.Begin(id); ok {
		t.Error("second Begin granted")
	}
	release()
	if release, ok = d.Begin(id); !ok {
		t.Error("Begin refused after release")
	} else {
		release()
	}

	// A failing plugin whose error quotes the sentence: only the class is returned and logged.
	rt.err = fmt.Errorf("%w: upstream said %q", pluginhost.ErrRewriteFailed, sentence)
	_, err = d.Rewrite(ctx, plugin, sdk.AnswersRewriteValue{})
	if !errors.Is(err, admin.ErrAnswerRewriteFailed) || strings.Contains(err.Error(), "popular") || strings.Contains(logs.String(), "popular") {
		t.Errorf("err = %v, logs = %s", err, logs.String())
	}
}

func TestMapRewriteErr(t *testing.T) {
	t.Parallel()
	quoted := errors.New("the plugin said: we are very popular")
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"no source", fmt.Errorf("%w", pluginhost.ErrNoRewriteSource), admin.ErrAnswerNoSource},
		{"timeout", fmt.Errorf("%w: %w", pluginhost.ErrRewriteFailed, context.DeadlineExceeded), admin.ErrAnswerRewriteTimeout},
		{"paused", fmt.Errorf("%w: %w", pluginhost.ErrRewriteFailed, wasmhost.ErrCircuitOpen), admin.ErrAnswerRewritePaused},
		{"busy", fmt.Errorf("%w: %w", pluginhost.ErrRewriteFailed, wasmhost.ErrSaturated), admin.ErrAnswerRewriteBusy},
		{"canceled", fmt.Errorf("%w: %w", pluginhost.ErrRewriteFailed, context.Canceled), admin.ErrAnswerRewriteFailed},
		{"too large", fmt.Errorf("%w: %w", pluginhost.ErrRewriteFailed, wasmhost.ErrOutputTooLarge), admin.ErrAnswerRewriteFailed},
		{"input", pluginhost.ErrRewriteInput, admin.ErrAnswerRewriteFailed},
		{"other", fmt.Errorf("%w: %w", pluginhost.ErrRewriteFailed, quoted), admin.ErrAnswerRewriteFailed},
	} {
		got := mapRewriteErr(tc.err)
		if got != tc.want { //nolint:errorlint // the mapped value is the sentinel itself
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
		if strings.Contains(got.Error(), "popular") {
			t.Errorf("%s: the result carries the plugin's text", tc.name)
		}
	}
}
