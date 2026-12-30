package reviewflow

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/authzctx"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/reviewstate"
	"hatamoto.dev/core/internal/siteconfig"
)

// BranchStages is the review chain of a branch request: the union, in first-seen order, of the stages
// reviewstate.StagesFor gives each entity item for the signed-in requester. Other kinds add none.
// Without a subject, or with review off and no policy, it returns none.
func (f *Flow) BranchStages(ctx context.Context, items []changeset.BranchItem) ([]changeset.StageSpec, error) {
	out, _, err := f.branchChain(ctx, items)
	return out, err
}

// BranchGated is the number of entity items of a branch that need review for the signed-in requester.
func (f *Flow) BranchGated(ctx context.Context, items []changeset.BranchItem) (int, error) {
	_, n, err := f.branchChain(ctx, items)
	return n, err
}

// branchChain is the review chain of items and how many entity items asked for a stage.
func (f *Flow) branchChain(ctx context.Context, items []changeset.BranchItem) ([]changeset.StageSpec, int, error) {
	s, ok := authzctx.From(ctx)
	if !ok {
		return nil, 0, nil
	}
	on, err := f.Switch.ReviewEnabled(ctx)
	if errors.Is(err, siteconfig.ErrNotConfigured) {
		on, err = false, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("failed to read the review switch: %w", err)
	}
	if !on && !reviewstate.Registered() {
		return nil, 0, nil
	}
	var out []changeset.StageSpec
	gated := 0
	for _, it := range items {
		if it.Kind != changeset.KindEntity {
			continue
		}
		stages, err := f.itemStages(ctx, s, on, it)
		if err != nil {
			return nil, 0, err
		}
		if len(stages) > 0 {
			gated++
		}
		for _, st := range stages {
			spec := changeset.StageSpec{Name: st.Name, Group: st.Group}
			if !slices.Contains(out, spec) {
				out = append(out, spec)
			}
		}
	}
	return out, gated, nil
}

// branchPayload is the part of an entity item the review chain reads.
type branchPayload struct {
	Schema   string     `json:"schema"`
	Slug     string     `json:"slug"`
	Locale   string     `json:"locale"`
	ParentID *uuid.UUID `json:"parent_id"`
}

// itemStages is the chain reviewstate gives one entity item of a branch.
func (f *Flow) itemStages(ctx context.Context, s authz.Subject, on bool, it changeset.BranchItem) ([]reviewstate.Stage, error) {
	var p branchPayload
	if len(it.Payload) > 0 {
		if err := jsonx.Unmarshal(it.Payload, &p); err != nil {
			return nil, fmt.Errorf("failed to read the item: %w", err)
		}
	}
	// A new entry has no live row: ask about the entry the payload describes.
	e := &entity.Entity{Slug: p.Slug, Locale: p.Locale, ParentID: p.ParentID, Schema: &entity.EntitySchema{Slug: p.Schema}}
	obj := authz.Object{Kind: "entity"}
	if it.TargetID != "" {
		id, err := uuid.Parse(it.TargetID)
		if err != nil {
			return nil, fmt.Errorf("failed to read the item target: %w", err)
		}
		live, err := f.Entities.GetEntity(ctx, id)
		if errors.Is(err, entity.ErrEntityNotFound) {
			// Deleted on live since the branch saved it: a conflict the merge refuses, so it asks for no review.
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read the live entry: %w", err)
		}
		e, obj = live, live.AuthzObject()
	}
	bypass, err := authz.Can(ctx, s, authz.ActionEntityReviewBypass, obj)
	if err != nil {
		return nil, fmt.Errorf("failed to check the review bypass: %w", err)
	}
	ed := reviewstate.Edit{
		Requester:     s.UserID,
		EntityID:      it.TargetID,
		Schema:        schemaSlug(e),
		Locale:        e.Locale,
		Delete:        it.Op == changeset.OpDelete,
		RequesterRole: requesterRole(s),
		Bypass:        bypass,
		ReviewEnabled: on,
	}
	if reviewstate.Registered() && f.Section != nil {
		if ed.Section, err = f.Section(ctx, e); err != nil {
			return nil, fmt.Errorf("%w: the section of the entry is unknown: %w", reviewstate.ErrPolicy, err)
		}
	}
	return reviewstate.StagesFor(ctx, ed)
}

// MayDecideBranch checks that the signed-in subject may decide a stage of group for every entity item.
func (f *Flow) MayDecideBranch(ctx context.Context, group string, items []changeset.BranchItem) error {
	s, err := subject(ctx)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Kind != changeset.KindEntity {
			continue
		}
		if err := mayDecide(ctx, s, group, it.Key()); err != nil {
			return err
		}
	}
	return nil
}
