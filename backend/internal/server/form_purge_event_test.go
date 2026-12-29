package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/hooks"
	"hatamoto.dev/sdk"
)

type purgeEventRepo struct {
	fakeFormRepo
	sub *form.FormSubmission
}

func (r *purgeEventRepo) GetSubmissionByID(_ context.Context, id uuid.UUID) (*form.FormSubmission, error) {
	if r.sub != nil && r.sub.ID == id {
		return r.sub, nil
	}
	return nil, form.ErrSubmissionNotFound
}

func (r *purgeEventRepo) DeleteSubmission(context.Context, uuid.UUID) error { return nil }

func (r *purgeEventRepo) PurgeExpiredSubmissions(context.Context) (int64, []form.PurgedFile, []form.PurgedSubmission, error) {
	return 1, nil, []form.PurgedSubmission{{ID: r.sub.ID, FormID: r.sub.FormID, FormSlug: "contact"}}, nil
}

func newPurgeEventServer(t *testing.T) (*Server, *purgeEventRepo, func() []sdk.FormSubmissionPurgedEvent) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	f := &form.Form{ID: uuid.New(), Slug: "contact", Status: form.StatusActive}
	repo := &purgeEventRepo{fakeFormRepo: fakeFormRepo{forms: map[string]*form.Form{"contact": f}},
		sub: &form.FormSubmission{ID: uuid.New(), FormID: f.ID, Data: map[string]any{"email": "a@b.c"}}}
	engine := hooks.New(logger)
	var mu sync.Mutex
	var got []sdk.FormSubmissionPurgedEvent
	hooks.OnAction(engine, sdk.FormSubmissionPurged, 0, func(_ context.Context, ev sdk.FormSubmissionPurgedEvent) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	svc := form.NewService(repo, logger)
	svc.SetObserver(formPurgeObserver{hooks: engine})
	srv := &Server{cfg: &config.Config{}, logger: logger, formService: svc, hooks: engine}
	return srv, repo, func() []sdk.FormSubmissionPurgedEvent {
		engine.Wait()
		mu.Lock()
		defer mu.Unlock()
		return append([]sdk.FormSubmissionPurgedEvent(nil), got...)
	}
}

func TestRESTDeleteSubmissionFiresPurged(t *testing.T) {
	t.Parallel()
	srv, repo, events := newPurgeEventServer(t)
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/forms/x/submissions/y", nil)
	req.SetPathValue("submissionId", repo.sub.ID.String())
	rec := httptest.NewRecorder()
	srv.handleDeleteFormSubmission(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body)
	}
	got := events()
	if len(got) != 1 {
		t.Fatalf("events = %+v, want 1", got)
	}
	ev := got[0]
	if ev.FormID != repo.sub.FormID.String() || ev.FormSlug != "contact" || ev.Reason != sdk.FormPurgeDeleted ||
		len(ev.SubmissionIDs) != 1 || ev.SubmissionIDs[0] != repo.sub.ID.String() {
		t.Errorf("event = %+v", ev)
	}
}

func TestRetentionPurgeFiresPurgedQueued(t *testing.T) {
	t.Parallel()
	srv, repo, events := newPurgeEventServer(t)
	if _, err := srv.formService.PurgeExpiredSubmissions(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := events()
	if len(got) != 1 || got[0].Reason != sdk.FormPurgePurged || got[0].SubmissionIDs[0] != repo.sub.ID.String() {
		t.Fatalf("events = %+v", got)
	}
}

func TestFormPurgeObserverNilHooksIsSafe(t *testing.T) {
	t.Parallel()
	formPurgeObserver{}.SubmissionsRemoved(context.Background(), uuid.New(), "contact", []uuid.UUID{uuid.New()}, form.ReasonDeleted)
}
