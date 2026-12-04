//go:build integration

package form_test

import (
	"context"
	"testing"
	"time"

	"hatamoto.dev/core/internal/form"
)

func TestSubmissionCreatedAtBackdated(t *testing.T) {
	ctx := context.Background()
	repo := form.NewPostgresRepository(testDB(t))
	f, err := repo.CreateForm(ctx, &form.CreateFormInput{Name: "Contact", Fields: []form.FormField{}})
	if err != nil {
		t.Fatal(err)
	}

	want := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	old, err := repo.CreateSubmission(ctx, f.ID, &form.CreateSubmissionInput{Data: map[string]any{"a": "b"}, CreatedAt: want})
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now().Add(-time.Minute)
	fresh, err := repo.CreateSubmission(ctx, f.ID, &form.CreateSubmissionInput{Data: map[string]any{"a": "c"}})
	if err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetSubmissionByID(ctx, old.ID)
	if err != nil || !got.CreatedAt.Equal(want) {
		t.Fatalf("backdated created_at = %v, %v; want %v", got.CreatedAt, err, want)
	}
	got, err = repo.GetSubmissionByID(ctx, fresh.ID)
	if err != nil || got.CreatedAt.Before(before) {
		t.Fatalf("default created_at = %v, %v; want about now", got.CreatedAt, err)
	}
}
