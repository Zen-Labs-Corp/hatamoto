//go:build integration

package entity

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// publishOnce installs a before-save hook that publishes the entry the first
// time the named operation reaches it: after the service read the row, before
// the repository locks it.
func publishOnce(t *testing.T, svc *Service, id uuid.UUID, op string) {
	t.Helper()
	done := false
	svc.SetBeforeSave(func(_ context.Context, in *BeforeSaveInput) error {
		if in.Operation == op && !done {
			done = true
			if _, err := svc.entityRepo.UpdateStatus(context.Background(), id, nil, StatusPublished); err != nil {
				t.Errorf("publish: %v", err)
			}
		}
		return nil
	})
}

func liveLimitDraft(t *testing.T, svc *Service, schemaID uuid.UUID) *Entity {
	t.Helper()
	e, err := svc.CreateEntity(context.Background(), nil, &CreateEntityInput{SchemaID: schemaID, Name: "d", Attributes: jsontext.Value(`{"n":0}`)})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func wantRow(t *testing.T, svc *Service, id uuid.UUID, version int, attrs string) {
	t.Helper()
	got, err := svc.GetEntity(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusPublished || got.Version != version {
		t.Errorf("status %s version %d, want published version %d", got.Status, got.Version, version)
	}
	if strings.ReplaceAll(string(got.Attributes), " ", "") != attrs {
		t.Errorf("attributes %s, want %s", got.Attributes, attrs)
	}
}

// A limited update planned on a draft is refused when an editor publishes the
// entry before the write locks it.
func TestLiveLimitPublishedMeanwhileUpdateIntegration(t *testing.T) {
	svc, schemaID := condRig(t)
	e := liveLimitDraft(t, svc, schemaID)
	publishOnce(t, svc, e.ID, "update")

	a := jsontext.Value(`{"n":1}`)
	_, err := svc.UpdateEntity(WithLiveLimit(context.Background()), e.ID, nil, &UpdateEntityInput{Attributes: &a})
	if !errors.Is(err, ErrNoReviewStep) {
		t.Fatalf("update: %v, want ErrNoReviewStep", err)
	}
	wantRow(t, svc, e.ID, e.Version, `{"n":0}`)
}

// The same for a restore of an older version.
func TestLiveLimitPublishedMeanwhileRestoreIntegration(t *testing.T) {
	svc, schemaID := condRig(t)
	e := liveLimitDraft(t, svc, schemaID)
	cur, err := condEdit(svc, e.ID, e.Version, `{"n":1}`)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	publishOnce(t, svc, e.ID, "restore")

	_, err = svc.RestoreVersion(WithLiveLimit(context.Background()), e.ID, nil, e.Version)
	if !errors.Is(err, ErrNoReviewStep) {
		t.Fatalf("restore: %v, want ErrNoReviewStep", err)
	}
	wantRow(t, svc, e.ID, cur.Version, `{"n":1}`)
}

// Control: without the marker the same interleaving stores the update, so the
// hook really interleaves and unmarked callers are unchanged.
func TestLiveLimitPublishedMeanwhileUnmarkedIntegration(t *testing.T) {
	svc, schemaID := condRig(t)
	e := liveLimitDraft(t, svc, schemaID)
	publishOnce(t, svc, e.ID, "update")

	a := jsontext.Value(`{"n":1}`)
	got, err := svc.UpdateEntity(context.Background(), e.ID, nil, &UpdateEntityInput{Attributes: &a})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	wantRow(t, svc, e.ID, got.Version, `{"n":1}`)
}
