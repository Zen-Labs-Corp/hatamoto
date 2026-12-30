package form

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
)

type removal struct {
	formID uuid.UUID
	slug   string
	ids    []uuid.UUID
	reason string
}

type recordingObserver struct{ got []removal }

func (o *recordingObserver) SubmissionsRemoved(_ context.Context, formID uuid.UUID, slug string, ids []uuid.UUID, reason string) {
	o.got = append(o.got, removal{formID, slug, append([]uuid.UUID(nil), ids...), reason})
}

// observerFixture is a service with no file store (the observer alone must
// trigger the row lookups) over the in-memory fileRepo.
func observerFixture() (*Service, *fileRepo, *recordingObserver) {
	f := &Form{ID: uuid.New(), Slug: "contact"}
	repo := &fileRepo{form: f, subs: map[uuid.UUID]*FormSubmission{}}
	svc := NewService(repo, slog.New(slog.NewTextHandler(io.Discard, nil)))
	obs := &recordingObserver{}
	svc.SetObserver(obs)
	return svc, repo, obs
}

func TestObserverDeleteSubmission(t *testing.T) {
	t.Parallel()
	svc, repo, obs := observerFixture()
	id := uuid.New()
	repo.subs[id] = &FormSubmission{ID: id, FormID: repo.form.ID, Data: map[string]any{"email": "a@b.c"}}
	if err := svc.DeleteSubmission(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if len(obs.got) != 1 {
		t.Fatalf("observer calls = %d, want 1", len(obs.got))
	}
	g := obs.got[0]
	if g.formID != repo.form.ID || g.slug != "contact" || g.reason != ReasonDeleted || len(g.ids) != 1 || g.ids[0] != id {
		t.Errorf("removal = %+v", g)
	}
}

func TestObserverNotToldOfFailedDelete(t *testing.T) {
	t.Parallel()
	svc, repo, obs := observerFixture()
	id := uuid.New()
	repo.subs[id] = &FormSubmission{ID: id, FormID: repo.form.ID}
	repo.deleteErr = ErrSubmissionNotFound
	if err := svc.DeleteSubmission(context.Background(), id); err == nil {
		t.Fatal("want the delete error")
	}
	if len(obs.got) != 0 {
		t.Errorf("observer told of a delete that failed: %+v", obs.got)
	}
}

func TestObserverNilKeepsServiceQuiet(t *testing.T) {
	t.Parallel()
	svc, repo, _ := observerFixture()
	svc.SetObserver(nil)
	id := uuid.New()
	// No row stored: without an observer and a file store the service must
	// not look it up, so the delete still reaches the repository.
	if err := svc.DeleteSubmission(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if len(repo.deleted) != 1 {
		t.Errorf("repository deletes = %d, want 1", len(repo.deleted))
	}
}

func TestObserverPurge(t *testing.T) {
	t.Parallel()
	svc, repo, obs := observerFixture()
	other := uuid.New()
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	repo.purgedRows = []PurgedSubmission{
		{ID: a, FormID: repo.form.ID, FormSlug: "contact"},
		{ID: c, FormID: other, FormSlug: "jobs"},
		{ID: b, FormID: repo.form.ID, FormSlug: "contact"},
	}
	if _, err := svc.PurgeExpiredSubmissions(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(obs.got) != 2 {
		t.Fatalf("observer calls = %d, want one per form: %+v", len(obs.got), obs.got)
	}
	if g := obs.got[0]; g.slug != "contact" || g.reason != ReasonPurged || len(g.ids) != 2 || g.ids[0] != a || g.ids[1] != b {
		t.Errorf("first removal = %+v", g)
	}
	if g := obs.got[1]; g.formID != other || g.slug != "jobs" || len(g.ids) != 1 || g.ids[0] != c {
		t.Errorf("second removal = %+v", g)
	}
}

func TestObserverDeleteFormBatches(t *testing.T) {
	t.Parallel()
	svc, repo, obs := observerFixture()
	for range removedBatchSize + 5 {
		repo.ids = append(repo.ids, uuid.New())
	}
	if err := svc.DeleteForm(context.Background(), repo.form.ID); err != nil {
		t.Fatal(err)
	}
	if len(obs.got) != 2 || len(obs.got[0].ids) != removedBatchSize || len(obs.got[1].ids) != 5 {
		t.Fatalf("batches = %+v", obs.got)
	}
	for _, g := range obs.got {
		if g.reason != ReasonFormDeleted || g.slug != "contact" || g.formID != repo.form.ID {
			t.Errorf("removal = %+v", g)
		}
	}
}

func TestObserverDeleteFormWithoutSubmissionsIsQuiet(t *testing.T) {
	t.Parallel()
	svc, repo, obs := observerFixture()
	if err := svc.DeleteForm(context.Background(), repo.form.ID); err != nil {
		t.Fatal(err)
	}
	if len(obs.got) != 0 {
		t.Errorf("observer told of an empty form: %+v", obs.got)
	}
}

func TestRemovalBatchFiresOncePerForm(t *testing.T) {
	t.Parallel()
	svc, repo, obs := observerFixture()
	ctx, batch := WithRemovalBatch(context.Background())
	var want []uuid.UUID
	for range 3 {
		id := uuid.New()
		want = append(want, id)
		repo.subs[id] = &FormSubmission{ID: id, FormID: repo.form.ID}
		if err := svc.DeleteSubmission(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if len(obs.got) != 0 {
		t.Fatalf("observer told before Flush: %+v", obs.got)
	}
	batch.Flush(ctx)
	if len(obs.got) != 1 || len(obs.got[0].ids) != 3 || obs.got[0].reason != ReasonDeleted || obs.got[0].ids[2] != want[2] {
		t.Fatalf("after Flush = %+v", obs.got)
	}
	batch.Flush(ctx)
	if len(obs.got) != 1 {
		t.Errorf("second Flush repeated the event: %+v", obs.got)
	}
}
