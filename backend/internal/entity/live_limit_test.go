package entity

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/authztest"
)

func limited(role string, me uuid.UUID) context.Context { return WithLiveLimit(asRole(role, me)) }

func wantLiveLimit(t *testing.T, err error, act authz.Action) {
	t.Helper()
	var ll *LiveLimitError
	if !errors.As(err, &ll) || ll.Action != act || !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("err = %v, want LiveLimitError for %s wrapping ErrNotAllowed", err, act)
	}
}

func wantNoReview(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrNoReviewStep) || !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("err = %v, want ErrNoReviewStep", err)
	}
}

func TestLiveLimitPublishUnpublish(t *testing.T) {
	g := newAuthzRig(t)
	authztest.Use(t, &authztest.Recorder{})
	me := uuid.New()
	ctx := limited("author", me)

	d := g.entity(t, &me, StatusDraft)
	_, err := g.svc.UpdateEntityStatus(ctx, d.ID, &me, StatusPublished)
	wantLiveLimit(t, err, authz.ActionEntityPublish)
	if d.Status != StatusDraft {
		t.Errorf("status = %s, want draft", d.Status)
	}

	_, err = g.svc.ScheduleEntity(ctx, d.ID, &me, time.Now().Add(time.Hour))
	wantLiveLimit(t, err, authz.ActionEntityPublish)
	if g.repo.scheduled != 0 {
		t.Error("repo Schedule was called")
	}

	p := g.entity(t, &me, StatusPublished)
	_, err = g.svc.UpdateEntityStatus(ctx, p.ID, &me, StatusDraft)
	wantLiveLimit(t, err, authz.ActionEntityUnpublish)
	if p.Status != StatusPublished {
		t.Errorf("status = %s, want published", p.Status)
	}

	// Without the marker the same calls succeed.
	plain := asRole("author", me)
	if _, err := g.svc.UpdateEntityStatus(plain, d.ID, &me, StatusPublished); err != nil {
		t.Fatalf("unmarked publish: %v", err)
	}
	if _, err := g.svc.UpdateEntityStatus(plain, p.ID, &me, StatusDraft); err != nil {
		t.Fatalf("unmarked unpublish: %v", err)
	}

	// A role that cannot publish keeps its own refusal.
	c := g.entity(t, &me, StatusDraft)
	_, err = g.svc.UpdateEntityStatus(limited("contributor", me), c.ID, &me, StatusPublished)
	var na *NotAllowedError
	var ll *LiveLimitError
	if !errors.As(err, &na) || errors.As(err, &ll) {
		t.Fatalf("contributor err = %v, want the role's NotAllowedError", err)
	}
}

func TestLiveLimitHeldPublishStillStages(t *testing.T) {
	g, _, rec := gateRig(t, true)
	me := uuid.New()
	for _, role := range []string{"author", "contributor"} {
		d := g.entity(t, &me, StatusDraft)
		_, err := g.svc.UpdateEntityStatus(limited(role, me), d.ID, &me, StatusPublished)
		sent(t, err, 42)
	}
	if !asked(rec, authz.ActionEntityReviewRequest) || asked(rec, authz.ActionEntityPublish) {
		t.Errorf("asked %v", rec.Calls())
	}
}

func TestLiveLimitUnheldLiveEdit(t *testing.T) {
	g := newAuthzRig(t)
	authztest.Use(t, &authztest.Recorder{})
	me, other := uuid.New(), uuid.New()
	name := "Changed"
	in := func() *UpdateEntityInput { return &UpdateEntityInput{Name: &name} }

	for _, role := range []string{"author", "contributor"} {
		own := g.entity(t, &me, StatusPublished)
		_, err := g.svc.UpdateEntity(limited(role, me), own.ID, &me, in())
		wantNoReview(t, err)
		_, err = g.svc.DryRunUpdate(limited(role, me), own.ID, &me, in())
		wantNoReview(t, err)
	}
	if g.repo.updated != 0 {
		t.Errorf("repo updated %d times", g.repo.updated)
	}

	// Another person's live entry is the role's refusal, not the review text.
	theirs := g.entity(t, &other, StatusPublished)
	_, err := g.svc.UpdateEntity(limited("author", me), theirs.ID, &me, in())
	var na *NotAllowedError
	if !errors.As(err, &na) || errors.Is(err, ErrNoReviewStep) {
		t.Fatalf("other's: err = %v, want NotAllowedError", err)
	}

	// An own draft is not live content.
	draft := g.entity(t, &me, StatusDraft)
	if _, err := g.svc.UpdateEntity(limited("author", me), draft.ID, &me, in()); err != nil {
		t.Fatalf("own draft: %v", err)
	}
	if g.repo.updated != 1 {
		t.Errorf("updated = %d, want 1", g.repo.updated)
	}

	// Restore of an own published entry.
	p := g.entity(t, &me, StatusPublished)
	old := jsontext.Value(`{"title":"Old","body":"B"}`)
	g.repo.versions[p.ID] = []*EntityVersion{{ID: uuid.New(), EntityID: p.ID, Version: 1, Attributes: old}}
	_, err = g.svc.RestoreVersion(limited("author", me), p.ID, &me, 1)
	wantNoReview(t, err)

	// A held change is staged instead.
	hg, _, _ := gateRig(t, true)
	hp := hg.entity(t, &me, StatusPublished)
	_, err = hg.svc.UpdateEntity(limited("author", me), hp.ID, &me, in())
	sent(t, err, 42)
	hg.repo.versions[hp.ID] = []*EntityVersion{{ID: uuid.New(), EntityID: hp.ID, Version: 1, Attributes: old}}
	_, err = hg.svc.RestoreVersion(limited("author", me), hp.ID, &me, 1)
	sent(t, err, 42)
}

func TestLiveLimitRefuseLiveFlag(t *testing.T) {
	g := newAuthzRig(t)
	authztest.Use(t, &authztest.Recorder{})
	me := uuid.New()
	name := "Changed"
	old := jsontext.Value(`{"title":"Old","body":"B"}`)
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{"limited author", limited("author", me), true},
		{"limited contributor", limited("contributor", me), true},
		{"author without the marker", asRole("author", me), false},
		{"editor without the marker", asRole("editor", me), false},
	} {
		d := g.entity(t, &me, StatusDraft)
		g.repo.last = nil
		if _, err := g.svc.UpdateEntity(tc.ctx, d.ID, &me, &UpdateEntityInput{Name: &name}); err != nil {
			t.Fatalf("%s update: %v", tc.name, err)
		}
		if g.repo.last == nil || g.repo.last.RefuseLive != tc.want {
			t.Errorf("%s update: RefuseLive = %v, want %v", tc.name, g.repo.last != nil && g.repo.last.RefuseLive, tc.want)
		}

		g.repo.versions[d.ID] = []*EntityVersion{{ID: uuid.New(), EntityID: d.ID, Version: 1, Attributes: old}}
		g.repo.last = nil
		if _, err := g.svc.RestoreVersion(tc.ctx, d.ID, &me, 1); err != nil {
			t.Fatalf("%s restore: %v", tc.name, err)
		}
		if g.repo.last == nil || g.repo.last.RefuseLive != tc.want {
			t.Errorf("%s restore: RefuseLive = %v, want %v", tc.name, g.repo.last != nil && g.repo.last.RefuseLive, tc.want)
		}
	}
}

// orderRepo adds the OrderStore methods MoveEntity needs to the rig's repository.
type orderRepo struct{ *scheduleRepo }

func (orderRepo) SetPosition(context.Context, uuid.UUID, int) (int, int, error) { return 1, 1, nil }
func (orderRepo) OrderRows(context.Context, uuid.UUID, string) ([]*Entity, error) {
	return nil, nil
}

func TestLiveLimitMoveUnderAnotherParent(t *testing.T) {
	g := newAuthzRig(t)
	authztest.Use(t, &authztest.Recorder{})
	me := uuid.New()
	svc := NewService(g.sr, orderRepo{g.repo}, testLogger())
	parent := g.entity(t, &me, StatusDraft)
	e := g.entity(t, &me, StatusPublished)
	_, err := svc.MoveEntity(limited("author", me), e.ID, &me, MoveInput{ParentID: &parent.ID, Position: 1})
	wantNoReview(t, err)
	if g.repo.updated != 0 {
		t.Error("the move was written")
	}
}

func TestLiveLimitPerson(t *testing.T) {
	g := newAuthzRig(t)
	authztest.Use(t, &authztest.Recorder{})
	person := seedSchema(t, g.sr, func(s *EntitySchema) { s.Name, s.Slug = "Person", personSchemaSlug })
	me := uuid.New()
	ctx := limited("author", me)
	public := jsontext.Value(`{"title":"x","public":true}`)
	hidden := jsontext.Value(`{"title":"x","public":false}`)
	name := "Renamed"
	p := seedEntity(t, g.repo.mockEntityRepository, person, func(e *Entity) { e.CreatedBy = &me; e.Status = StatusDraft })

	_, err := g.svc.UpdateEntity(ctx, p.ID, &me, &UpdateEntityInput{Attributes: &public})
	wantLiveLimit(t, err, authz.ActionEntityPublish)

	if _, err := g.svc.UpdateEntity(ctx, p.ID, &me, &UpdateEntityInput{Name: &name, Attributes: &hidden}); err != nil {
		t.Fatalf("draft person edit: %v", err)
	}

	// A live person staying live is an edit nothing holds, not a publish.
	p.Status = StatusPublished
	p.Attributes = public
	_, err = g.svc.UpdateEntity(ctx, p.ID, &me, &UpdateEntityInput{Name: &name})
	wantNoReview(t, err)
	var ll *LiveLimitError
	if errors.As(err, &ll) {
		t.Fatalf("live person edit worded as a limit: %v", err)
	}

	_, err = g.svc.UpdateEntity(ctx, p.ID, &me, &UpdateEntityInput{Attributes: &hidden})
	wantLiveLimit(t, err, authz.ActionEntityUnpublish)

	_, err = g.svc.CreateEntity(ctx, &me, &CreateEntityInput{SchemaID: person.ID, Name: "P1", Slug: "p1", Attributes: public})
	wantLiveLimit(t, err, authz.ActionEntityPublish)
	if _, err := g.svc.CreateEntity(ctx, &me, &CreateEntityInput{SchemaID: person.ID, Name: "P2", Slug: "p2", Attributes: hidden}); err != nil {
		t.Fatalf("private person: %v", err)
	}
}

func TestLiveLimitBlock(t *testing.T) {
	g, _, _ := gateRig(t, true)
	block := seedSchema(t, g.sr, func(s *EntitySchema) { s.Name, s.Slug, s.IsBuiltin = "Block", BlockSchemaSlug, true })
	me := uuid.New()
	e := seedEntity(t, g.repo.mockEntityRepository, block, func(e *Entity) { e.CreatedBy = &me; e.Status = StatusDraft })
	name := "N"
	old := jsontext.Value(`{"title":"Old","body":"B"}`)
	g.repo.versions[e.ID] = []*EntityVersion{{ID: uuid.New(), EntityID: e.ID, Version: 1, Attributes: old}}

	for _, role := range []string{"author", "contributor"} {
		_, err := g.svc.UpdateEntity(limited(role, me), e.ID, &me, &UpdateEntityInput{Name: &name})
		wantNoReview(t, err)
	}
	_, err := g.svc.RestoreVersion(limited("author", me), e.ID, &me, 1)
	wantNoReview(t, err)

	if _, err := g.svc.CreateEntity(limited("author", me), &me, &CreateEntityInput{
		SchemaID: block.ID, Name: "New block", Slug: "new-block", Attributes: jsontext.Value(`{"title":"x"}`),
	}); err != nil {
		t.Fatalf("create block: %v", err)
	}
}

func TestLiveLimitNotLimitedWithoutMarker(t *testing.T) {
	g := newAuthzRig(t)
	authztest.Use(t, &authztest.Recorder{})
	me := uuid.New()
	for _, role := range []string{"editor", "owner", "reviewer"} {
		d := g.entity(t, &me, StatusDraft)
		if _, err := g.svc.UpdateEntityStatus(asRole(role, me), d.ID, &me, StatusPublished); err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		if d.Status != StatusPublished {
			t.Errorf("%s: status = %s", role, d.Status)
		}
	}
}
