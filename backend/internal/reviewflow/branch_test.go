package reviewflow

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/authztest"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/reviewstate"
)

// liveEntities answers every read with the test entity.
type liveEntities struct{}

func (liveEntities) GetEntity(context.Context, uuid.UUID) (*entity.Entity, error) {
	return testEntity(), nil
}

func TestBranchStagesUnion(t *testing.T) {
	authztest.Use(t, &authztest.Recorder{})
	reviewstate.Reset()
	t.Cleanup(reviewstate.Reset)
	live := changeset.BranchItem{Kind: changeset.KindEntity, Op: changeset.OpUpsert, TargetID: testEntity().ID.String(),
		Payload: []byte(`{"attributes":{"content":"x"}}`)}
	fresh := changeset.BranchItem{Kind: changeset.KindEntity, Op: changeset.OpUpsert, SourceKey: "n1",
		Payload: []byte(`{"schema":"post","slug":"x","locale":"fr"}`)}
	menu := changeset.BranchItem{Kind: changeset.KindMenu, Op: changeset.OpUpsert, SourceKey: "m1", Payload: []byte(`{"name":"M"}`)}
	f := &Flow{Switch: fakeSwitch{on: false}, Entities: liveEntities{}}

	// Review off and no policy: nothing is needed.
	if got, err := f.BranchStages(session("editor"), []changeset.BranchItem{live, fresh}); err != nil || got != nil {
		t.Fatalf("review off = %v, %v; want none", got, err)
	}

	reviewstate.Register(policyFunc(func(_ context.Context, e reviewstate.Edit) ([]reviewstate.Stage, error) {
		if e.Schema == "page" {
			return []reviewstate.Stage{{Name: "Legal", Group: "legal"}, {Name: "Editors", Group: "editors"}}, nil
		}
		return []reviewstate.Stage{{Name: "Editors", Group: "editors"}, {Name: "Brand", Group: "brand"}}, nil
	}))
	got, err := f.BranchStages(session("editor"), []changeset.BranchItem{live, menu, fresh})
	want := []changeset.StageSpec{{Name: "Legal", Group: "legal"}, {Name: "Editors", Group: "editors"}, {Name: "Brand", Group: "brand"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("union = %v, %v; want %v", got, err, want)
	}
	if got, err := f.BranchStages(session("editor"), []changeset.BranchItem{menu}); err != nil || got != nil {
		t.Fatalf("menu alone = %v, %v; want none", got, err)
	}
	if n, err := f.BranchGated(session("editor"), []changeset.BranchItem{live, menu, fresh}); err != nil || n != 2 {
		t.Fatalf("gated = %d, %v; want 2 entity items", n, err)
	}
}

// goneEntities answers every read as a live entry that was deleted.
type goneEntities struct{}

func (goneEntities) GetEntity(context.Context, uuid.UUID) (*entity.Entity, error) {
	return nil, entity.ErrEntityNotFound
}

func TestBranchStagesLiveEntryDeleted(t *testing.T) {
	authztest.Use(t, &authztest.Recorder{})
	reviewstate.Reset()
	t.Cleanup(reviewstate.Reset)
	reviewstate.Register(policyFunc(func(context.Context, reviewstate.Edit) ([]reviewstate.Stage, error) {
		return []reviewstate.Stage{{Name: "Editors", Group: "editors"}}, nil
	}))
	gone := changeset.BranchItem{Kind: changeset.KindEntity, Op: changeset.OpUpsert, TargetID: testEntity().ID.String(),
		Payload: []byte(`{"attributes":{"content":"x"}}`)}
	f := &Flow{Switch: fakeSwitch{on: true}, Entities: goneEntities{}}
	got, err := f.BranchStages(session("editor"), []changeset.BranchItem{gone})
	if err != nil || got != nil {
		t.Fatalf("deleted live entry = %v, %v; want no stages and no error", got, err)
	}
}
