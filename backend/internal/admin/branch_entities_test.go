package admin

import (
	"context"
	"errors"
	"testing"
	"time"

	"encoding/json/jsontext"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
)

// fakeEntityStore is the live entity store of the branch tests; it counts every write that reaches it.
type fakeEntityStore struct {
	EntityStore
	schema *entity.EntitySchema
	live   map[uuid.UUID]*entity.Entity
	writes int
}

func (f *fakeEntityStore) GetEntity(_ context.Context, id uuid.UUID) (*entity.Entity, error) {
	if e, ok := f.live[id]; ok {
		c := *e
		return &c, nil
	}
	return nil, entity.ErrEntityNotFound
}

func (f *fakeEntityStore) GetSchema(context.Context, uuid.UUID) (*entity.EntitySchema, error) {
	return f.schema, nil
}

func (f *fakeEntityStore) ListSchemas(context.Context) ([]*entity.EntitySchema, error) {
	return []*entity.EntitySchema{f.schema}, nil
}

func (f *fakeEntityStore) CreateEntity(context.Context, *uuid.UUID, *entity.CreateEntityInput) (*entity.Entity, error) {
	f.writes++
	return nil, nil
}

func (f *fakeEntityStore) UpdateEntity(context.Context, uuid.UUID, *uuid.UUID, *entity.UpdateEntityInput) (*entity.Entity, error) {
	f.writes++
	return nil, nil
}

func (f *fakeEntityStore) UpdateEntityStatus(context.Context, uuid.UUID, *uuid.UUID, entity.EntityStatus) (*entity.Entity, error) {
	f.writes++
	return nil, nil
}

func (f *fakeEntityStore) DeleteEntity(context.Context, uuid.UUID) error {
	f.writes++
	return nil
}

// branchEntityRig is a branchEntities over a live store with one published page, and a context on a branch.
func branchEntityRig(t *testing.T) (s branchEntities, inner *fakeEntityStore, bs *fakeBranches, live *entity.Entity, ctx func() context.Context) {
	t.Helper()
	fake, b := newFakeBranches("QA branch")
	schema := &entity.EntitySchema{ID: uuid.New(), Slug: "page"}
	live = &entity.Entity{ID: uuid.New(), SchemaID: schema.ID, Name: "About", Slug: "about", Locale: "en", Status: entity.StatusPublished,
		Attributes: jsontext.Value(`{"title":"About"}`), Version: 4, Schema: schema}
	inner = &fakeEntityStore{schema: schema, live: map[uuid.UUID]*entity.Entity{live.ID: live}}
	s = branchEntities{EntityStore: inner, br: fake, can: func(context.Context, authz.Action, authz.Object) bool { return true }}
	// Each call is one request: its own branchReq, as RequireSession builds it.
	return s, inner, fake, live, func() context.Context { return contextWithBranch(context.Background(), &branchReq{B: b}) }
}

func TestBranchEntitySaveStagesNotLive(t *testing.T) {
	s, inner, fake, live, ctx := branchEntityRig(t)
	name := "About us"
	saved, err := s.UpdateEntity(ctx(), live.ID, nil, &entity.UpdateEntityInput{Name: &name, ExpectedVersion: &live.Version})
	if err != nil {
		t.Fatal(err)
	}
	if inner.writes != 0 {
		t.Errorf("a live write ran %d times", inner.writes)
	}
	if len(fake.saves) != 1 || fake.saves[0].Item.TargetID != live.ID.String() || fake.saves[0].Item.Kind != changeset.KindEntity {
		t.Fatalf("saves = %+v, want one entity item for the entry", fake.saves)
	}
	if saved.Name != name || saved.Version != live.Version+1 {
		t.Errorf("saved = %q v%d, want %q v%d", saved.Name, saved.Version, name, live.Version+1)
	}
	if inner.live[live.ID].Name != "About" {
		t.Error("the live entry changed")
	}
	// The editor now reads the branch version, and posts it back as the next expected version.
	c := ctx()
	got, err := s.GetEntity(c, live.ID)
	if err != nil || got.Name != name || got.Version != live.Version+1 {
		t.Fatalf("GetEntity = %v, %v; want the branch version", got, err)
	}
	if tok := branchFrom(c).Token(changeset.KindEntity, live.ID.String()); tok != "1" {
		t.Errorf("noted token = %q, want 1", tok)
	}
	// Saving again keeps one item.
	again := "About us!"
	if _, err := s.UpdateEntity(ctx(), live.ID, nil, &entity.UpdateEntityInput{Name: &again, ExpectedVersion: &got.Version}); err != nil {
		t.Fatal(err)
	}
	if n := len(fake.items[fake.items0()]); n != 1 {
		t.Errorf("items = %d, want 1", n)
	}
	// Off a branch every method delegates.
	if _, err := s.UpdateEntity(context.Background(), live.ID, nil, &entity.UpdateEntityInput{Name: &name}); err != nil || inner.writes != 1 {
		t.Errorf("off a branch: err %v, live writes %d, want 1", err, inner.writes)
	}
}

func TestBranchSecondWriterConflict(t *testing.T) {
	s, _, _, live, ctx := branchEntityRig(t)
	a, b := uuid.New(), uuid.New()
	ctxA, ctxB := ctx(), ctx()
	if _, err := s.GetEntity(ctxA, live.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetEntity(ctxB, live.ID); err != nil {
		t.Fatal(err)
	}
	na, nb := "A's title", "B's title"
	if _, err := s.UpdateEntity(ctxA, live.ID, &a, &entity.UpdateEntityInput{Name: &na, ExpectedVersion: &live.Version}); err != nil {
		t.Fatal(err)
	}
	_, err := s.UpdateEntity(ctxB, live.ID, &b, &entity.UpdateEntityInput{Name: &nb, ExpectedVersion: &live.Version})
	var stale *changeset.BranchStaleError
	if !errors.As(err, &stale) || !errors.Is(err, changeset.ErrBranchStale) || stale.SavedBy == nil || *stale.SavedBy != a {
		t.Fatalf("second writer err = %v, want a stale error naming the first writer", err)
	}
}

func TestBranchEntityStatusPublishedStagesOnly(t *testing.T) {
	s, inner, fake, live, ctx := branchEntityRig(t)
	live.Status = entity.StatusDraft
	inner.live[live.ID].Status = entity.StatusDraft
	out, err := s.UpdateEntityStatus(ctx(), live.ID, nil, entity.StatusPublished)
	if err != nil {
		t.Fatal(err)
	}
	if inner.writes != 0 || len(fake.saves) != 1 {
		t.Fatalf("live writes %d, saves %d; want 0 and 1", inner.writes, len(fake.saves))
	}
	var p changeset.EntityPayload
	if err := jsonx.Unmarshal(fake.saves[0].Item.Payload, &p); err != nil || p.Status != "published" {
		t.Errorf("payload status = %q (%v), want published", p.Status, err)
	}
	if out.Status != entity.StatusPublished || inner.live[live.ID].Status != entity.StatusDraft {
		t.Error("the branch holds the status; live must stay a draft")
	}
}

func TestBranchNewEntrySyntheticID(t *testing.T) {
	s, inner, fake, live, ctx := branchEntityRig(t)
	created, err := s.CreateEntity(ctx(), nil, &entity.CreateEntityInput{SchemaID: live.SchemaID, Name: "Spring landing", Attributes: jsontext.Value(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	if inner.writes != 0 || len(fake.saves) != 1 || fake.saves[0].Item.SourceKey != newKeyPrefix+created.ID.String() || fake.saves[0].Item.TargetID != "" {
		t.Fatalf("create: live writes %d, saves %+v", inner.writes, fake.saves)
	}
	got, err := s.GetEntity(ctx(), created.ID)
	if err != nil || got.Name != "Spring landing" || got.SchemaID != live.SchemaID || got.Status != entity.StatusDraft {
		t.Fatalf("GetEntity(new id) = %+v, %v", got, err)
	}
	// Deleting it drops the item and the entry is gone again.
	if err := s.DeleteEntity(ctx(), created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetEntity(ctx(), created.ID); !errors.Is(err, entity.ErrEntityNotFound) {
		t.Errorf("deleted new entry: err = %v, want not found", err)
	}
	// Deleting a live entry stages a delete and hides it.
	if err := s.DeleteEntity(ctx(), live.ID); err != nil || inner.writes != 0 {
		t.Fatalf("delete live: %v, live writes %d", err, inner.writes)
	}
	if _, err := s.GetEntity(ctx(), live.ID); !errors.Is(err, entity.ErrEntityNotFound) {
		t.Errorf("deleted on the branch: err = %v, want not found", err)
	}
}

func TestBranchUnsupportedOps(t *testing.T) {
	s, inner, _, live, ctx := branchEntityRig(t)
	if _, err := s.ScheduleEntity(ctx(), live.ID, nil, time.Now()); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("schedule = %v", err)
	}
	if _, err := s.MoveEntity(ctx(), live.ID, nil, entity.MoveInput{}); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("move = %v", err)
	}
	if _, err := s.RestoreVersion(ctx(), live.ID, nil, 1); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("restore = %v", err)
	}
	author := uuid.New()
	if _, err := s.UpdateEntity(ctx(), live.ID, nil, &entity.UpdateEntityInput{AuthorID: &author}); !errors.Is(err, ErrBranchUnsupported) {
		t.Errorf("byline change = %v", err)
	}
	// A byline field that does not change is ignored.
	name := "About"
	if _, err := s.UpdateEntity(ctx(), live.ID, nil, &entity.UpdateEntityInput{Name: &name, ClearAuthor: true}); err != nil {
		t.Errorf("unchanged byline refused: %v", err)
	}
	if inner.writes != 0 {
		t.Errorf("a live write ran")
	}
}
