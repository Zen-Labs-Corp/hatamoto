//go:build integration

package server

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/auditctx"
	"hatamoto.dev/core/internal/auditstate"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/plugrun"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/siteconfig"
)

// The review service against a real database: a staged changeset with a risky
// redirect and two suggestions. Publish waits for every decision, an approved
// site_settings suggestion is applied, an unsupported kind can only be
// rejected, and Undo restores the setting and leaves an edited page alone.
func TestChangesetReviewIntegration(t *testing.T) {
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
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	tag := uuid.NewString()[:8]
	schemas := entity.NewPostgresSchemaRepository(db)
	sc, err := schemas.Create(ctx, &entity.CreateSchemaInput{Name: "rv " + tag, Slug: "rv-" + tag,
		Schema: jsontext.Value(`{"type":"object","properties":{"content":{"type":"string"}},"required":["content"]}`)})
	if err != nil {
		t.Fatal(err)
	}
	entSvc := entity.NewService(schemas, entity.NewPostgresEntityRepository(db), logger)
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('Review IT') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	store := siteconfig.NewStore(db, logger)
	orig, err := store.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	origTagline := orig.Tagline
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = store.Update(bg, siteconfig.UpdateInput{Tagline: &origTagline})
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, sc.ID)
		_ = schemas.Delete(bg, sc.ID)
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/' || $1 || '%'`, tag)
	})

	eng := &changeset.Engine{DB: db, Logger: logger, Writers: map[changeset.Kind]changeset.KindWriter{
		changeset.KindEntity:   changeset.EntityWriter{Svc: entSvc},
		changeset.KindRedirect: changeset.RedirectWriter{Svc: redirect.NewService(db, logger)},
	}}
	runs := &plugrun.Store{DB: db}
	rev := &changesetReviewer{eng: eng, runs: runs, settings: store, audit: func(context.Context, string, string, map[string]any) {}}

	plugin := "rv" + tag
	run, err := runs.Create(ctx, plugrun.Run{Plugin: plugin, Name: "import"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_runs WHERE id = $1`, run.ID) })
	cs, err := eng.Begin(ctx, run.ID, plugin)
	if err != nil {
		t.Fatal(err)
	}
	item := func(key, slug string) changeset.Item {
		p, _ := jsonx.Marshal(map[string]any{"schema": sc.Slug, "name": "N " + slug, "slug": slug, "attributes": map[string]any{"content": "x"}})
		return changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert, SourceKey: key, Payload: p}
	}
	redirect, _ := jsonx.Marshal(map[string]any{"source_path": "/" + tag + "-old", "target": "/elsewhere"})
	for _, it := range []changeset.Item{
		item("a-"+tag, "rv-a-"+tag), item("b-"+tag, "rv-b-"+tag),
		{Kind: changeset.KindRedirect, Op: changeset.OpUpsert, SourceKey: "r-" + tag, Payload: redirect},
	} {
		if err := eng.Stage(ctx, cs, it); err != nil {
			t.Fatal(err)
		}
	}
	newTagline := "Reviewed " + tag
	if err := runs.AddProposal(ctx, run.ID, "site_settings", jsontext.Value(`{"tagline":"`+newTagline+`"}`)); err != nil {
		t.Fatal(err)
	}
	if err := runs.AddProposal(ctx, run.ID, "url_patterns", jsontext.Value(`{"x":"/{slug}"}`)); err != nil {
		t.Fatal(err)
	}

	// The run is still staging: nothing can be reviewed, decided or published.
	if _, err := rev.Review(ctx, cs, 1); !errors.Is(err, admin.ErrReviewRunning) {
		t.Fatalf("review of a running run: %v", err)
	}
	if err := rev.Decide(ctx, cs, []int{3}, "approved"); !errors.Is(err, admin.ErrReviewRunning) {
		t.Fatalf("decide on a running run: %v", err)
	}
	if _, _, err := rev.Publish(ctx, cs); !errors.Is(err, admin.ErrReviewRunning) {
		t.Fatalf("publish of a running run: %v", err)
	}
	if h, err := rev.History(ctx, 5, 0); err != nil || len(h) == 0 || h[0].ID != cs || !h[0].Building {
		t.Fatalf("history of a running run = %+v, %v", h, err)
	}
	if err := runs.Finish(ctx, run.ID, jsontext.Value(`{}`)); err != nil {
		t.Fatal(err)
	}

	// The counts come from the items themselves, not the changeset's stored counter.
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_changesets SET item_count = 0 WHERE id = $1`, cs); err != nil {
		t.Fatal(err)
	}
	d, err := rev.Review(ctx, cs, 1)
	if err != nil {
		t.Fatal(err)
	}
	if d.PublishCount != 3 || d.DroppedCount != 0 {
		t.Fatalf("publish count = %d, dropped = %d, want 3 and 0", d.PublishCount, d.DroppedCount)
	}
	if d.RunName != "import" || d.Items != 3 || d.Pending != 1 || d.CanPublish || len(d.Risky) != 1 || len(d.Suggestions) != 2 {
		t.Fatalf("review = %+v", d)
	}
	site, other := d.Suggestions[0], d.Suggestions[1]
	if !site.Applicable || len(site.Fields) != 1 || site.Fields[0].Old != origTagline || site.Fields[0].New != newTagline || other.Applicable {
		t.Fatalf("suggestions = %+v", d.Suggestions)
	}

	// Nothing is decided: publish is refused and writes nothing.
	if _, _, err := rev.Publish(ctx, cs); !errors.Is(err, admin.ErrReviewUndecided) {
		t.Fatalf("publish undecided: %v", err)
	}
	if err := rev.Decide(ctx, cs, []int{3}, "dropped"); err != nil {
		t.Fatal(err)
	}
	if d, _ = rev.Review(ctx, cs, 1); d.Items != 3 || d.PublishCount != 2 || d.DroppedCount != 1 {
		t.Fatalf("after a drop: total %d, publish %d, dropped %d, want 3, 2, 1", d.Items, d.PublishCount, d.DroppedCount)
	}
	if err := rev.Decide(ctx, cs, []int{3}, "approved"); err != nil {
		t.Fatal(err)
	}
	// The items are decided, the suggestions are not.
	if _, _, err := rev.Publish(ctx, cs); !errors.Is(err, admin.ErrReviewUndecided) {
		t.Fatalf("publish with undecided suggestions: %v", err)
	}
	// An unsupported kind cannot be approved, only rejected.
	if err := rev.DecideSuggestion(ctx, cs, other.ID, plugrun.ProposalApproved); !errors.Is(err, admin.ErrReviewNotApplicable) {
		t.Fatalf("approve unsupported: %v", err)
	}
	if err := rev.DecideSuggestion(ctx, cs, other.ID, plugrun.ProposalRejected); err != nil {
		t.Fatal(err)
	}
	if err := rev.DecideSuggestion(ctx, cs, site.ID, plugrun.ProposalApproved); err != nil {
		t.Fatal(err)
	}
	// An approval only records the decision: the setting changes at publish.
	if cfg, _ := store.Get(ctx); cfg.Tagline != origTagline {
		t.Fatalf("tagline = %q after approval, want it untouched until publish", cfg.Tagline)
	}
	if d, _ = rev.Review(ctx, cs, 1); !d.CanPublish {
		t.Fatalf("cannot publish: %+v", d)
	}
	applied, dropped, err := rev.Publish(ctx, cs)
	if err != nil || applied != 3 || dropped != 0 {
		t.Fatalf("publish = %d, %d, %v", applied, dropped, err)
	}
	if cfg, _ := store.Get(ctx); cfg.Tagline != newTagline {
		t.Fatalf("tagline = %q after publish, want the approved one", cfg.Tagline)
	}

	// The history names who published it: the signed-in user of the audit row.
	uid := uuid.New()
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_users (id, email, name) VALUES ($1, $2, 'Pat Publisher')`, uid, "pub-"+tag+"@example.com"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_admin_audit WHERE actor_id = $1`, uid)
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_users WHERE id = $1`, uid)
	})
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_admin_audit (actor_id, actor, action, target) VALUES ($1, 'x', 'changeset.publish', $2)`, uid, changesetTarget(cs)); err != nil {
		t.Fatal(err)
	}
	if h, err := rev.History(ctx, 5, 0); err != nil || len(h) == 0 || h[0].ID != cs || h[0].By != "Pat Publisher" {
		t.Fatalf("history by = %+v, %v", h, err)
	}

	// The owner edits one page, then undoes the changeset.
	if _, err := db.Pool().Exec(ctx, `UPDATE hatamoto_entities SET name = 'Owner edit' WHERE schema_id = $1 AND slug = $2`, sc.ID, "rv-b-"+tag); err != nil {
		t.Fatal(err)
	}
	pre, err := rev.UndoPreview(ctx, cs)
	if err != nil || pre.Applied != 3 || pre.EditedSince != 1 || pre.Settings != 1 {
		t.Fatalf("preview = %+v, %v", pre, err)
	}
	restored, kept, err := rev.Undo(ctx, cs)
	if err != nil || restored != 2 || kept != 1 {
		t.Fatalf("undo = %d, %d, %v", restored, kept, err)
	}
	if cfg, _ := store.Get(ctx); cfg.Tagline != origTagline {
		t.Errorf("tagline = %q after undo, want %q", cfg.Tagline, origTagline)
	}
	var n int
	db.Pool().QueryRow(ctx, `SELECT count(*) FROM hatamoto_entities WHERE schema_id = $1 AND name = 'Owner edit'`, sc.ID).Scan(&n)
	if n != 1 {
		t.Errorf("the edited page was removed by the undo")
	}
	// A revert that left an edited page stays open, so the owner can retry.
	if h, err := rev.History(ctx, 5, 0); err != nil || len(h) == 0 || h[0].ID != cs || h[0].State != changeset.StatePublished || h[0].Applied != 3 {
		t.Errorf("history = %+v, %v", h, err)
	}
	if restored, kept, err := rev.Undo(ctx, cs); err != nil || restored != 0 || kept != 1 {
		t.Errorf("second undo = %d, %d, %v", restored, kept, err)
	}
	if _, _, err := rev.Undo(ctx, cs+1000000); !errors.Is(err, admin.ErrReviewNotFound) {
		t.Errorf("undo of an unknown changeset: %v", err)
	}
}

// An approved suggestion changes nothing until publish, so discarding the
// changeset afterwards leaves the site settings as they were.
func TestChangesetReviewDiscardKeepsApprovedSettingsOut(t *testing.T) {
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
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('Review IT') ON CONFLICT (id) DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	store := siteconfig.NewStore(db, logger)
	orig, err := store.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	origTagline := orig.Tagline
	t.Cleanup(func() { _, _ = store.Update(context.Background(), siteconfig.UpdateInput{Tagline: &origTagline}) })

	eng := &changeset.Engine{DB: db, Logger: logger, Writers: map[changeset.Kind]changeset.KindWriter{}}
	runs := &plugrun.Store{DB: db}
	rev := &changesetReviewer{eng: eng, runs: runs, settings: store, audit: func(context.Context, string, string, map[string]any) {}}
	plugin := "rd" + uuid.NewString()[:8]
	run, err := runs.Create(ctx, plugrun.Run{Plugin: plugin, Name: "import"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_runs WHERE id = $1`, run.ID) })
	cs, err := eng.Begin(ctx, run.ID, plugin)
	if err != nil {
		t.Fatal(err)
	}
	if err := runs.AddProposal(ctx, run.ID, "site_settings", jsontext.Value(`{"tagline":"Discarded tagline"}`)); err != nil {
		t.Fatal(err)
	}
	if err := runs.Finish(ctx, run.ID, jsontext.Value(`{}`)); err != nil {
		t.Fatal(err)
	}
	props, err := runs.Proposals(ctx, run.ID)
	if err != nil || len(props) != 1 {
		t.Fatalf("proposals = %+v, %v", props, err)
	}
	if err := rev.DecideSuggestion(ctx, cs, props[0].ID, plugrun.ProposalApproved); err != nil {
		t.Fatal(err)
	}
	if err := rev.Discard(ctx, cs); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := store.Get(ctx); cfg.Tagline != origTagline {
		t.Fatalf("tagline = %q after discard, want %q", cfg.Tagline, origTagline)
	}
}

// More risky items than one review page holds: every page is reachable, so all
// of them can be decided and the changeset can be published.
func TestChangesetReviewPagesRiskyItems(t *testing.T) {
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
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tag := uuid.NewString()[:8]
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/' || $1 || '%'`, tag)
	})
	eng := &changeset.Engine{DB: db, Logger: logger, Writers: map[changeset.Kind]changeset.KindWriter{
		changeset.KindRedirect: changeset.RedirectWriter{Svc: redirect.NewService(db, logger)},
	}}
	runs := &plugrun.Store{DB: db}
	rev := &changesetReviewer{eng: eng, runs: runs, audit: func(context.Context, string, string, map[string]any) {}}
	plugin := "pg" + tag
	run, err := runs.Create(ctx, plugrun.Run{Plugin: plugin, Name: "import"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_runs WHERE id = $1`, run.ID) })
	cs, err := eng.Begin(ctx, run.ID, plugin)
	if err != nil {
		t.Fatal(err)
	}
	total := reviewRiskyLimit + 50
	for i := range total {
		p, _ := jsonx.Marshal(map[string]any{"source_path": fmt.Sprintf("/%s-%d", tag, i), "target": "/elsewhere"})
		if err := eng.Stage(ctx, cs, changeset.Item{Kind: changeset.KindRedirect, Op: changeset.OpUpsert, SourceKey: fmt.Sprintf("r-%s-%d", tag, i), Payload: p}); err != nil {
			t.Fatal(err)
		}
	}
	if err := runs.Finish(ctx, run.ID, jsontext.Value(`{}`)); err != nil {
		t.Fatal(err)
	}
	var seen []int
	for page, want := range map[int]int{1: reviewRiskyLimit, 2: 50, 3: 0} {
		d, err := rev.Review(ctx, cs, page)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Risky) != want || d.RiskyTotal != total || d.RiskyPerPage != reviewRiskyLimit {
			t.Fatalf("page %d: %d rows (want %d), total %d, per page %d", page, len(d.Risky), want, d.RiskyTotal, d.RiskyPerPage)
		}
		for _, it := range d.Risky {
			seen = append(seen, it.Seq)
		}
	}
	if len(slices.Compact(slices.Sorted(slices.Values(seen)))) != total {
		t.Fatalf("pages overlap or miss rows: %d distinct of %d", len(slices.Compact(slices.Sorted(slices.Values(seen)))), total)
	}
	if err := rev.Decide(ctx, cs, seen, "approved"); err != nil {
		t.Fatal(err)
	}
	if d, _ := rev.Review(ctx, cs, 1); !d.CanPublish {
		t.Fatalf("cannot publish once every page is decided: %+v", d)
	}
	if applied, _, err := rev.Publish(ctx, cs); err != nil || applied != total {
		t.Fatalf("publish = %d, %v", applied, err)
	}
}

// A redirect that is dropped along with its page counts as dropped, so the
// numbers on the review page are what the publish applies.
func TestChangesetReviewCountsRedirectsDroppedWithPage(t *testing.T) {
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
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	tag := uuid.NewString()[:8]
	schemas := entity.NewPostgresSchemaRepository(db)
	sc, err := schemas.Create(ctx, &entity.CreateSchemaInput{Name: "rg " + tag, Slug: "rg-" + tag,
		Schema: jsontext.Value(`{"type":"object","properties":{"content":{"type":"string"}},"required":["content"]}`)})
	if err != nil {
		t.Fatal(err)
	}
	entSvc := entity.NewService(schemas, entity.NewPostgresEntityRepository(db), logger)
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, sc.ID)
		_ = schemas.Delete(bg, sc.ID)
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_redirects WHERE source_path LIKE '/' || $1 || '%'`, tag)
	})
	eng := &changeset.Engine{DB: db, Logger: logger, Writers: map[changeset.Kind]changeset.KindWriter{
		changeset.KindEntity:   changeset.EntityWriter{Svc: entSvc},
		changeset.KindRedirect: changeset.RedirectWriter{Svc: redirect.NewService(db, logger)},
	}}
	runs := &plugrun.Store{DB: db}
	rev := &changesetReviewer{eng: eng, runs: runs, audit: func(context.Context, string, string, map[string]any) {}}
	plugin := "rg" + tag
	run, err := runs.Create(ctx, plugrun.Run{Plugin: plugin, Name: "import"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_runs WHERE id = $1`, run.ID) })
	cs, err := eng.Begin(ctx, run.ID, plugin)
	if err != nil {
		t.Fatal(err)
	}
	page := func(slug, content string) changeset.Item {
		p, _ := jsonx.Marshal(map[string]any{"schema": sc.Slug, "name": "N " + slug, "slug": slug, "attributes": map[string]any{"content": content}})
		return changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert, SourceKey: slug, Payload: p}
	}
	redir := func(from, to string) changeset.Item {
		p, _ := jsonx.Marshal(map[string]any{"source_path": "/" + tag + from, "target": "/" + to})
		return changeset.Item{Kind: changeset.KindRedirect, Op: changeset.OpUpsert, SourceKey: tag + from, Payload: p}
	}
	embed, plain := "rg-embed-"+tag, "rg-plain-"+tag
	// Seqs 1 and 2 are the pages, 3 and 4 the redirects to them.
	for _, it := range []changeset.Item{
		page(embed, `<iframe src="https://example.com/v"></iframe>`), page(plain, "x"),
		redir("-old-embed", embed), redir("-old-plain", plain),
	} {
		if err := eng.Stage(ctx, cs, it); err != nil {
			t.Fatal(err)
		}
	}
	if err := runs.Finish(ctx, run.ID, jsontext.Value(`{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := rev.Review(ctx, cs, 1); err != nil {
		t.Fatal(err)
	}
	// Keep both redirects, drop the page the first one points to.
	if err := rev.Decide(ctx, cs, []int{3, 4}, "approved"); err != nil {
		t.Fatal(err)
	}
	if err := rev.Decide(ctx, cs, []int{1}, "dropped"); err != nil {
		t.Fatal(err)
	}
	d, err := rev.Review(ctx, cs, 1)
	if err != nil {
		t.Fatal(err)
	}
	if d.Items != 4 || d.DroppedCount != 2 || d.PublishCount != 2 {
		t.Fatalf("review: items %d, dropped %d, publish %d, want 4, 2, 2", d.Items, d.DroppedCount, d.PublishCount)
	}
	applied, dropped, err := rev.Publish(ctx, cs)
	if err != nil {
		t.Fatal(err)
	}
	if applied != d.PublishCount || dropped != d.DroppedCount {
		t.Fatalf("publish applied %d and dropped %d, but the review said %d and %d", applied, dropped, d.PublishCount, d.DroppedCount)
	}
}

// reviewPublishFixture is a staged changeset ready to publish through the
// review service, wired like production (s.changesetAuditTx).
type reviewPublishFixture struct {
	ctx    context.Context
	db     *database.DB
	rev    *changesetReviewer
	runs   *plugrun.Store
	runID  uuid.UUID
	cs     int64
	uid    uuid.UUID
	email  string
	schema *entity.EntitySchema
}

func newReviewPublishFixture(t *testing.T) *reviewPublishFixture {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: dsn, MaxConnections: 1, MinConnections: 1,
		MaxConnLifetime: time.Minute, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Server{db: db, logger: logger}

	tag := uuid.NewString()[:8]
	schemas := entity.NewPostgresSchemaRepository(db)
	sc, err := schemas.Create(ctx, &entity.CreateSchemaInput{Name: "ra " + tag, Slug: "ra-" + tag,
		Schema: jsontext.Value(`{"type":"object","properties":{"content":{"type":"string"}},"required":["content"]}`)})
	if err != nil {
		t.Fatal(err)
	}
	uid := uuid.New()
	email := "pub-" + tag + "@example.com"
	if _, err := db.Pool().Exec(ctx, `INSERT INTO hatamoto_users (id, email, name) VALUES ($1, $2, 'Pat Publisher')`, uid, email); err != nil {
		t.Fatal(err)
	}
	plugin := "ra" + tag
	var cs int64
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_admin_audit WHERE actor_id = $1`, uid)
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_users WHERE id = $1`, uid)
		_, _ = db.Pool().Exec(bg, `DELETE FROM hatamoto_entities WHERE schema_id = $1`, sc.ID)
		_ = schemas.Delete(bg, sc.ID)
	})

	entSvc := entity.NewService(schemas, entity.NewPostgresEntityRepository(db), logger)
	eng := &changeset.Engine{DB: db, Logger: logger, AuditTx: s.changesetAuditTx, Writers: map[changeset.Kind]changeset.KindWriter{
		changeset.KindEntity: changeset.EntityWriter{Svc: entSvc},
	}}
	runs := &plugrun.Store{DB: db}
	rev := &changesetReviewer{eng: eng, runs: runs, audit: s.changesetAudit}
	run, err := runs.Create(ctx, plugrun.Run{Plugin: plugin, Name: "import"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_runs WHERE id = $1`, run.ID) })
	if cs, err = eng.Begin(ctx, run.ID, plugin); err != nil {
		t.Fatal(err)
	}
	p, _ := jsonx.Marshal(map[string]any{"schema": sc.Slug, "name": "N", "slug": "ra-" + tag, "attributes": map[string]any{"content": "x"}})
	if err := eng.Stage(ctx, cs, changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert, SourceKey: "a-" + tag, Payload: p}); err != nil {
		t.Fatal(err)
	}
	return &reviewPublishFixture{ctx: ctx, db: db, rev: rev, runs: runs, runID: run.ID, cs: cs, uid: uid, email: email, schema: sc}
}

// A publish through the review flow writes exactly one changeset.publish row,
// from the engine, inside the publish transaction. The actor is the user (id
// and email) so the history still names who published it. The pool has a
// single connection, so the actor lookup must run on the publish transaction.
func TestChangesetReviewPublishWritesOneAuditRow(t *testing.T) {
	f := newReviewPublishFixture(t)
	ctx, db, rev, runs, cs, uid, email := f.ctx, f.db, f.rev, f.runs, f.cs, f.uid, f.email
	if err := runs.Finish(ctx, f.runID, jsontext.Value(`{}`)); err != nil {
		t.Fatal(err)
	}
	// The pool has one connection: reading the actor email on a second one
	// while the publish tx holds the first would block until the timeout.
	pubCtx, cancel := context.WithTimeout(database.WithUser(ctx, uid), 20*time.Second)
	defer cancel()
	if _, _, err := rev.Publish(pubCtx, cs); err != nil {
		t.Fatal(err)
	}
	var n int
	var actor string
	var actorID uuid.UUID
	rows, err := db.Pool().Query(ctx, `SELECT actor, actor_id FROM hatamoto_admin_audit WHERE action = 'changeset.publish' AND target IN ($1, $2)`, changesetTarget(cs), fmt.Sprint(cs))
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		n++
		if err := rows.Scan(&actor, &actorID); err != nil {
			t.Fatal(err)
		}
	}
	rows.Close()
	if n != 1 || actor != email || actorID != uid {
		t.Fatalf("publish audit rows = %d (actor %q, id %s), want 1 by %q (%s)", n, actor, actorID, email, uid)
	}
	t.Cleanup(func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_admin_audit WHERE target = $1`, changesetTarget(cs))
	})
	if h, err := rev.History(ctx, 5, 0); err != nil || len(h) == 0 || h[0].ID != cs || h[0].By != "Pat Publisher" {
		t.Fatalf("history by = %+v, %v", h, err)
	}
}

// A publish by an API key is audited as the key (kind and key id), not as the
// key's creator, whom the REST middleware also puts on the context.
func TestChangesetReviewPublishAuditsTheKey(t *testing.T) {
	f := newReviewPublishFixture(t)
	if err := f.runs.Finish(f.ctx, f.runID, jsontext.Value(`{}`)); err != nil {
		t.Fatal(err)
	}
	keyID := uuid.New()
	ctx := auditctx.With(database.WithUser(f.ctx, f.uid), auditctx.Actor{
		ID: f.uid.String(), Name: "api-key:agent", Kind: "api_key", KeyID: keyID.String(), Via: "api"})
	if _, _, err := f.rev.Publish(ctx, f.cs); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_admin_audit WHERE target = $1`, changesetTarget(f.cs))
	})
	var actor, kind string
	var gotKey *string
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT actor, actor_kind, actor_key_id::text FROM hatamoto_admin_audit
		WHERE action = 'changeset.publish' AND target IN ($1, $2)`, changesetTarget(f.cs), fmt.Sprint(f.cs)).Scan(&actor, &kind, &gotKey); err != nil {
		t.Fatal(err)
	}
	if kind != "api_key" || gotKey == nil || *gotKey != keyID.String() || actor != "api-key:agent" {
		t.Fatalf("audit actor %q kind %q key %v, want api-key:agent, api_key, %s", actor, kind, gotKey, keyID)
	}
}

// A registered sink that refuses must fail the publish through the production
// wiring (s.changesetAuditTx): swallowing the sink error there would commit
// the entity and write the row.
func TestChangesetReviewPublishRefusedBySink(t *testing.T) {
	f := newReviewPublishFixture(t)
	auditstate.Register(refusingSink{})
	t.Cleanup(auditstate.Reset)
	if err := f.runs.Finish(f.ctx, f.runID, jsontext.Value(`{}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.rev.Publish(database.WithUser(f.ctx, f.uid), f.cs); !errors.Is(err, audit.ErrSink) {
		t.Fatalf("Publish err = %v, want ErrSink", err)
	}
	var ents, rows int
	var state string
	q := func(dst *int, sql string, args ...any) {
		if err := f.db.Pool().QueryRow(f.ctx, sql, args...).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	q(&ents, `SELECT count(*) FROM hatamoto_entities WHERE schema_id = $1`, f.schema.ID)
	q(&rows, `SELECT count(*) FROM hatamoto_admin_audit WHERE action = 'changeset.publish' AND target = $1`, changesetTarget(f.cs))
	if err := f.db.Pool().QueryRow(f.ctx, `SELECT state FROM hatamoto_changesets WHERE id = $1`, f.cs).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if ents != 0 || rows != 0 || state != "staged" {
		t.Fatalf("entities %d, publish rows %d, state %q: want 0, 0, staged (rolled back)", ents, rows, state)
	}
}

type refusingSink struct{}

func (refusingSink) Record(context.Context, pgx.Tx, audit.Event) error { return errors.New("refused") }

// A suggested edit is listed apart from the risky rows with the entry's current
// value, holds the publish until it is decided, and an Accept applies it.
func TestChangesetReviewSuggestedEdits(t *testing.T) {
	f := newReviewPublishFixture(t)
	ctx := f.ctx
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	entSvc := entity.NewService(entity.NewPostgresSchemaRepository(f.db), entity.NewPostgresEntityRepository(f.db), logger)
	ent, err := entSvc.CreateEntity(ctx, nil, &entity.CreateEntityInput{SchemaID: f.schema.ID, Name: "Sample entry",
		Attributes: jsontext.Value(`{"content":"before"}`)})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := jsonx.Marshal(map[string]any{"schema": f.schema.Slug, "fields": []string{"content"},
		"attributes": map[string]any{"content": "after"}})
	if err := f.rev.eng.Stage(ctx, f.cs, changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert,
		TargetID: ent.ID.String(), Suggested: true, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if err := f.runs.Finish(ctx, f.runID, jsontext.Value(`{}`)); err != nil {
		t.Fatal(err)
	}
	// The entry changes after the suggestion: the review shows the current value.
	if _, err := f.db.Pool().Exec(ctx, `UPDATE hatamoto_entities SET attributes = '{"content":"edited"}' WHERE id = $1`, ent.ID); err != nil {
		t.Fatal(err)
	}

	d, err := f.rev.Review(ctx, f.cs, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.SuggestedEdits) != 1 || d.SuggestedUndecided != 1 {
		t.Fatalf("suggested edits = %+v, undecided %d", d.SuggestedEdits, d.SuggestedUndecided)
	}
	se := d.SuggestedEdits[0]
	if se.Entry != "Sample entry" || se.Plugin == "" || len(se.Fields) != 1 || se.Fields[0] != (admin.SuggestionField{Name: "content", Old: "edited", New: "after"}) {
		t.Fatalf("suggested edit = %+v", se)
	}
	if len(d.Risky) != 0 || d.High != 0 || d.Pending != 0 {
		t.Errorf("suggestion leaked into the risky rows: risky %d high %d pending %d", len(d.Risky), d.High, d.Pending)
	}
	if d.CanPublish {
		t.Fatal("CanPublish before the suggestion is decided")
	}

	if err := f.rev.Decide(ctx, f.cs, []int{se.Seq}, "approved"); err != nil {
		t.Fatal(err)
	}
	if d, err = f.rev.Review(ctx, f.cs, 1); err != nil || !d.CanPublish || d.SuggestedUndecided != 0 || d.SuggestedEdits[0].Decision != "approved" {
		t.Fatalf("after deciding: %+v, %v", d, err)
	}
	t.Cleanup(func() {
		_, _ = f.db.Pool().Exec(context.Background(), `DELETE FROM hatamoto_admin_audit WHERE target = $1`, changesetTarget(f.cs))
	})
	if _, _, err := f.rev.Publish(database.WithUser(ctx, f.uid), f.cs); err != nil {
		t.Fatal(err)
	}
	var content, origin string
	if err := f.db.Pool().QueryRow(ctx, `SELECT attributes->>'content', origin FROM hatamoto_entities WHERE id = $1`, ent.ID).Scan(&content, &origin); err != nil {
		t.Fatal(err)
	}
	if content != "after" || origin != "owner" {
		t.Errorf("entry content %q origin %q, want after and owner", content, origin)
	}
}
