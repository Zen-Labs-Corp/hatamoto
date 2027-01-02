//go:build integration

package branch

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/redirect"
)

// countingEngine counts the PublishWhole calls of the real engine.
type countingEngine struct {
	*changeset.Engine
	publishes atomic.Int32
	// before, when set, runs just before the real publish: the window a racing request slips into.
	before func()
	// beforeDecide, when set, runs just before the real stage decision.
	beforeDecide func()
}

// PublishWhole counts the call and runs the real one.
func (c *countingEngine) PublishWhole(ctx context.Context, csID int64, check changeset.BranchItemCheck, branchStatus string, afterPublish changeset.BranchPublishHook) (changeset.Result, error) {
	c.publishes.Add(1)
	if c.before != nil {
		c.before()
	}
	return c.Engine.PublishWhole(ctx, csID, check, branchStatus, afterPublish)
}

// DecideStage runs beforeDecide and then the real decision.
func (c *countingEngine) DecideStage(ctx context.Context, csID int64, d changeset.StageDecision) error {
	if c.beforeDecide != nil {
		c.beforeDecide()
	}
	return c.Engine.DecideStage(ctx, csID, d)
}

// mergeFx is a store on a scratch database with the entity, menu, redirect and theme writers.
type mergeFx struct {
	t     *testing.T
	ctx   context.Context
	s     *Store
	pool  *pgxpool.Pool
	eng   *changeset.Engine
	count *countingEngine
	owner uuid.UUID
	by    Actor
	slug  string
}

// newMergeFx builds the fixture; the context carries the owner as the signed-in user.
func newMergeFx(t *testing.T) *mergeFx {
	t.Helper()
	s, pool, owner := scratchStore(t)
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	schemas := entity.NewPostgresSchemaRepository(s.DB)
	tag := uuid.NewString()[:8]
	sc, err := schemas.Create(context.Background(), &entity.CreateSchemaInput{Name: "mg " + tag, Slug: "mg-" + tag,
		Schema: jsontext.Value(`{"type":"object","properties":{"content":{"type":"string"}},"required":["content"]}`)})
	if err != nil {
		t.Fatal(err)
	}
	entSvc := entity.NewService(schemas, entity.NewPostgresEntityRepository(s.DB), logger)
	eng := &changeset.Engine{
		DB: s.DB, Logger: logger,
		Writers: map[changeset.Kind]changeset.KindWriter{
			changeset.KindEntity:   changeset.EntityWriter{Svc: entSvc},
			changeset.KindMenu:     changeset.MenuWriter{Svc: menu.NewService(menu.NewPostgresRepository(s.DB), logger)},
			changeset.KindRedirect: changeset.RedirectWriter{Svc: redirect.NewService(s.DB, logger)},
			changeset.KindThemeSettings: changeset.ThemeSettingsWriter{
				Active: func() string { return "mgtheme" },
				Put: func(ctx context.Context, tx changeset.Tx, th string, v jsontext.Value) error {
					_, err := tx.Exec(ctx, `INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, $2::jsonb)
						ON CONFLICT (theme) DO UPDATE SET settings = EXCLUDED.settings`, th, v)
					return err
				},
				Reload:     func(context.Context, string) {},
				Invalidate: func(context.Context) {},
			},
		},
		AuditTx: func(ctx context.Context, tx pgx.Tx, action, target string, detail map[string]any) error {
			return audit.Record(ctx, tx, audit.Event{Actor: "system", ActorKind: audit.KindSystem, Action: action, Target: target, Detail: detail})
		},
	}
	s.Engine = eng
	count := &countingEngine{Engine: eng}
	s.merge = count
	return &mergeFx{
		t: t, ctx: database.WithUser(context.Background(), owner), s: s, pool: pool, eng: eng, count: count, owner: owner,
		by: Actor{ID: owner, Email: "ed@example.test"}, slug: sc.Slug,
	}
}

// liveEntity publishes a plain entity and returns its id.
func (f *mergeFx) liveEntity(slug string) string {
	f.t.Helper()
	cs, err := f.eng.Begin(f.ctx, uuid.New(), "alpha")
	if err != nil {
		f.t.Fatal(err)
	}
	it := changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert, SourceKey: "k-" + slug, Payload: mustJSON(map[string]any{
		"schema": f.slug, "name": "N " + slug, "slug": slug, "attributes": map[string]any{"content": "live"}})}
	if err := f.eng.Stage(f.ctx, cs, it); err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.eng.Publish(f.ctx, cs); err != nil {
		f.t.Fatal(err)
	}
	var id string
	if err := f.pool.QueryRow(f.ctx, `SELECT id::text FROM hatamoto_entities WHERE slug = $1`, slug).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// mustJSON encodes v or fails the test run.
func mustJSON(v any) jsontext.Value {
	b, err := jsonx.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// newBranch creates a branch owned by the fixture's owner.
func (f *mergeFx) newBranch(name string) *Branch {
	f.t.Helper()
	b, err := f.s.Create(f.ctx, name, f.owner, f.by.Email)
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

// saveEntity saves an edit of the live entity id with content on the branch.
func (f *mergeFx) saveEntity(b *Branch, id, content string) {
	f.t.Helper()
	it := changeset.Item{Kind: changeset.KindEntity, Op: changeset.OpUpsert, TargetID: id,
		Payload: mustJSON(map[string]any{"attributes": map[string]any{"content": content}})}
	if _, err := f.s.Save(f.ctx, b.ID, changeset.BranchSave{Item: it, By: f.owner}); err != nil {
		f.t.Fatal(err)
	}
}

// saveTheme saves a theme setting on the branch.
func (f *mergeFx) saveTheme(b *Branch) {
	f.t.Helper()
	it := changeset.Item{Kind: changeset.KindThemeSettings, Op: changeset.OpUpsert, TargetID: "mgtheme:accent",
		Payload: mustJSON(changeset.SettingPayload{Value: []byte(`"#123456"`)})}
	if _, err := f.s.Save(f.ctx, b.ID, changeset.BranchSave{Item: it, By: f.owner}); err != nil {
		f.t.Fatal(err)
	}
}

// content reads the live content attribute of an entity.
func (f *mergeFx) content(id string) string {
	f.t.Helper()
	var c string
	if err := f.pool.QueryRow(f.ctx, `SELECT COALESCE(attributes->>'content', '') FROM hatamoto_entities WHERE id = $1`, id).Scan(&c); err != nil {
		f.t.Fatal(err)
	}
	return c
}

// n runs a count query.
func (f *mergeFx) n(q string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.pool.QueryRow(f.ctx, q, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// audits counts the audit rows of action for target.
func (f *mergeFx) audits(action, target string) int {
	f.t.Helper()
	return f.n(`SELECT count(*) FROM hatamoto_admin_audit WHERE action = $1 AND target = $2`, action, target)
}

// csState reads the state of the branch's changeset.
func (f *mergeFx) csState(b *Branch) string {
	f.t.Helper()
	var s string
	if err := f.pool.QueryRow(f.ctx, `SELECT state FROM hatamoto_changesets WHERE id = $1`, b.ChangesetID).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}

// moveLive bumps the live version of an entity so a branch edit of it conflicts.
func (f *mergeFx) moveLive(id string) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.ctx, `UPDATE hatamoto_entities SET version = version + 1, updated_at = now() WHERE id = $1`, id); err != nil {
		f.t.Fatal(err)
	}
}

// csTarget is the audit target of a changeset.
func csTarget(b *Branch) string { return fmt.Sprintf("changeset:%d", b.ChangesetID) }

func TestBranchMergePublishesAll(t *testing.T) {
	f := newMergeFx(t)
	id := f.liveEntity("mg-a-" + f.slug)
	b := f.newBranch("spring")
	f.saveEntity(b, id, "from branch")
	menuIt := changeset.Item{Kind: changeset.KindMenu, Op: changeset.OpUpsert, SourceKey: "m1", Payload: mustJSON(map[string]any{"name": "M", "slug": f.slug + "-menu"})}
	redIt := changeset.Item{Kind: changeset.KindRedirect, Op: changeset.OpUpsert, SourceKey: "r1", Payload: mustJSON(map[string]any{"source_path": "/" + f.slug + "-old", "target": "/new"})}
	for _, it := range []changeset.Item{menuIt, redIt} {
		if _, err := f.s.Save(f.ctx, b.ID, changeset.BranchSave{Item: it, By: f.owner}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := f.s.Merge(f.ctx, b.ID, f.by, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Already || res.Applied != 3 || res.Kinds[changeset.KindEntity] != 1 || res.Kinds[changeset.KindMenu] != 1 || res.Kinds[changeset.KindRedirect] != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got := f.content(id); got != "from branch" {
		t.Errorf("live content = %q", got)
	}
	if f.n(`SELECT count(*) FROM hatamoto_menus WHERE slug = $1`, f.slug+"-menu") != 1 || f.n(`SELECT count(*) FROM hatamoto_redirects WHERE source_path = $1`, "/"+f.slug+"-old") != 1 {
		t.Error("menu or redirect not live")
	}
	got, err := f.s.Get(f.ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusMerged || got.MergedAt == nil || got.MergedBy == nil || *got.MergedBy != f.owner {
		t.Fatalf("branch = %+v", got)
	}
	if f.audits("branch.merge", b.ID.String()) != 1 || f.audits("changeset.edit_publish", csTarget(b)) != 1 {
		t.Error("want one branch.merge and one changeset.edit_publish row")
	}
	var label string
	var entities int
	if err := f.pool.QueryRow(f.ctx, `SELECT detail->>'label', (detail->'kinds'->>'entity')::int FROM hatamoto_admin_audit WHERE action = 'branch.merge' AND target = $1`, b.ID.String()).Scan(&label, &entities); err != nil {
		t.Fatal(err)
	}
	if label != "Merged branch spring" || entities != 1 {
		t.Errorf("audit label %q entities %d", label, entities)
	}
}

// conflictedBranch is an open branch whose one entity edit conflicts with live.
func (f *mergeFx) conflictedBranch() (*Branch, string) {
	f.t.Helper()
	id := f.liveEntity("mg-c-" + f.slug)
	b := f.newBranch("clash")
	f.saveEntity(b, id, "from branch")
	f.moveLive(id)
	return b, id
}

func TestBranchMergeRefusedWithConflicts(t *testing.T) {
	f := newMergeFx(t)
	b, id := f.conflictedBranch()
	if _, err := f.s.Merge(f.ctx, b.ID, f.by, nil); !errors.Is(err, ErrConflictsOpen) {
		t.Fatalf("err = %v, want ErrConflictsOpen", err)
	}
	if f.csState(b) != "staged" {
		t.Errorf("changeset state = %q", f.csState(b))
	}
	if f.n(`SELECT count(*) FROM hatamoto_changeset_items WHERE changeset_id = $1 AND result IS NOT NULL`, b.ChangesetID) != 0 {
		t.Error("an item got a result")
	}
	if got, _ := f.s.Get(f.ctx, b.ID); got.Status != StatusOpen {
		t.Errorf("status = %q", got.Status)
	}
	if f.content(id) != "live" {
		t.Error("live changed")
	}
}

func TestBranchMergeNeverCallsPublishOnConflict(t *testing.T) {
	f := newMergeFx(t)
	b, _ := f.conflictedBranch()
	if _, err := f.s.Merge(f.ctx, b.ID, f.by, nil); !errors.Is(err, ErrConflictsOpen) {
		t.Fatalf("err = %v", err)
	}
	if n := f.count.publishes.Load(); n != 0 {
		t.Fatalf("PublishWhole called %d times", n)
	}
}

func TestBranchMergeTwiceIsSafe(t *testing.T) {
	f := newMergeFx(t)
	id := f.liveEntity("mg-t-" + f.slug)
	b := f.newBranch("twice")
	f.saveEntity(b, id, "once")
	if _, err := f.s.Merge(f.ctx, b.ID, f.by, nil); err != nil {
		t.Fatal(err)
	}
	res, err := f.s.Merge(f.ctx, b.ID, f.by, nil)
	if err != nil || !res.Already {
		t.Fatalf("second merge = %+v (%v), want Already", res, err)
	}
	if n := f.audits("branch.merge", b.ID.String()); n != 1 {
		t.Fatalf("%d branch.merge rows", n)
	}
}

func TestBranchMergeRefusedWithoutItemPermission(t *testing.T) {
	f := newMergeFx(t)
	id := f.liveEntity("mg-p-" + f.slug)
	b := f.newBranch("perm")
	f.saveEntity(b, id, "from branch")
	f.saveTheme(b)
	refuseTheme := func(_ context.Context, items []changeset.BranchItem) error {
		for _, it := range items {
			if it.Kind == changeset.KindThemeSettings {
				return fmt.Errorf("%w: theme", ErrItemNotAllowed)
			}
		}
		return nil
	}
	assertUntouched := func(label string) {
		t.Helper()
		if f.content(id) != "live" || f.csState(b) != "staged" {
			t.Fatalf("%s: live changed or changeset not staged", label)
		}
		if got, _ := f.s.Get(f.ctx, b.ID); got.Status != StatusOpen {
			t.Fatalf("%s: status %q", label, got.Status)
		}
		if f.audits("branch.merge", b.ID.String()) != 0 {
			t.Fatalf("%s: branch.merge row written", label)
		}
	}
	if _, err := f.s.Merge(f.ctx, b.ID, f.by, refuseTheme); !errors.Is(err, ErrItemNotAllowed) {
		t.Fatalf("err = %v, want ErrItemNotAllowed", err)
	}
	if n := f.count.publishes.Load(); n != 0 {
		t.Fatalf("PublishWhole called %d times before the transaction", n)
	}
	assertUntouched("before")

	var calls int
	lateRefusal := func(ctx context.Context, items []changeset.BranchItem) error {
		calls++
		if calls == 2 {
			return refuseTheme(ctx, items)
		}
		return nil
	}
	if _, err := f.s.Merge(f.ctx, b.ID, f.by, lateRefusal); !errors.Is(err, ErrItemNotAllowed) {
		t.Fatalf("err = %v, want ErrItemNotAllowed", err)
	}
	if calls != 2 || f.count.publishes.Load() != 1 {
		t.Fatalf("check calls %d, PublishWhole calls %d, want 2 and 1", calls, f.count.publishes.Load())
	}
	assertUntouched("inside")
}

func TestBranchMergeRepairsStatus(t *testing.T) {
	f := newMergeFx(t)
	id := f.liveEntity("mg-r-" + f.slug)
	b := f.newBranch("repair")
	f.saveEntity(b, id, "by hand")
	if _, err := f.eng.Publish(f.ctx, b.ChangesetID); err != nil {
		t.Fatal(err)
	}
	res, err := f.s.Merge(f.ctx, b.ID, f.by, nil)
	if err != nil || res.Already || res.Branch.Status != StatusMerged {
		t.Fatalf("merge = %+v (%v)", res, err)
	}
	if n := f.count.publishes.Load(); n != 0 {
		t.Fatalf("PublishWhole called %d times", n)
	}
	if f.audits("branch.merge", b.ID.String()) != 1 {
		t.Error("want one branch.merge row")
	}
}

func TestBranchMergeRefusedWhenDiscardedMeanwhile(t *testing.T) {
	f := newMergeFx(t)
	id := f.liveEntity("mg-race-" + f.slug)
	b := f.newBranch("race")
	f.saveEntity(b, id, "from branch")
	f.count.before = func() {
		if err := f.s.Discard(f.ctx, b.ID, f.by); err != nil {
			t.Error(err)
		}
	}
	if _, err := f.s.Merge(f.ctx, b.ID, f.by, nil); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("merge after a racing discard = %v, want ErrNotOpen", err)
	}
	if got := f.content(id); got != "live" {
		t.Errorf("live content = %q, a discarded branch published", got)
	}
	if n := f.audits("branch.merge", b.ID.String()); n != 0 {
		t.Errorf("%d branch.merge rows", n)
	}
}

func TestBranchMergeDoubleSubmitIsAlready(t *testing.T) {
	f := newMergeFx(t)
	id := f.liveEntity("mg-dbl-" + f.slug)
	b := f.newBranch("double")
	f.saveEntity(b, id, "from branch")
	// The second request passes every check, then the first one merges before it publishes.
	f.count.before = func() {
		f.count.before = nil
		if _, err := f.s.Merge(f.ctx, b.ID, f.by, nil); err != nil {
			t.Error(err)
		}
	}
	res, err := f.s.Merge(f.ctx, b.ID, f.by, nil)
	if err != nil || !res.Already {
		t.Fatalf("second merge = %+v (%v), want Already and no error", res, err)
	}
	if n := f.audits("branch.merge", b.ID.String()); n != 1 {
		t.Fatalf("%d branch.merge rows", n)
	}
}
