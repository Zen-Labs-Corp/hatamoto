//go:build integration

package importjob

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/wpimport"
)

// runWithReport inserts a run in the given status whose stored report is res.
func (r *rig) runWithReport(status string, res *wpimport.Result) uuid.UUID {
	r.t.Helper()
	raw, err := jsonx.Marshal(res)
	if err != nil {
		r.t.Fatal(err)
	}
	var id uuid.UUID
	err = r.pool.QueryRow(context.Background(), `INSERT INTO hatamoto_import_runs (source, source_ref, status, phase, options, report)
		VALUES ('wordpress', 'wordpress:old.example.test', $1, 'audit', '{"kind":"rest","url":"https://old.example.test"}', $2) RETURNING id`, status, raw).Scan(&id)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *rig) statusPhase(id uuid.UUID) (string, string) {
	r.t.Helper()
	var s, p string
	if err := r.pool.QueryRow(context.Background(), `SELECT status, phase FROM hatamoto_import_runs WHERE id = $1`, id).Scan(&s, &p); err != nil {
		r.t.Fatal(err)
	}
	return s, p
}

func TestRetryMediaJob(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	actor := Actor{}
	withFailure := func() *wpimport.Result {
		return &wpimport.Result{RunID: uuid.New(), Report: &wpimport.Report{Source: "wordpress:old.example.test", Site: wpimport.Site{URL: "https://old.example.test"}},
			MediaFailed: 1, Errors: []wpimport.ItemError{{Kind: "media", ID: "9", Title: "https://old.example.test/a.pdf", Err: "HTTP 404"}}}
	}
	started := make(chan struct{})
	finish := make(chan struct{})
	var retried atomicCount
	r.m.retryFn = func(ctx context.Context, id uuid.UUID, rec *record, prev *wpimport.Result, _ Actor, _ *job) {
		retried.add()
		// What the real job does at its end: completed again with the old phase.
		defer func() {
			_, _ = r.pool.Exec(context.Background(), `UPDATE hatamoto_import_runs SET status = 'completed', phase = $2 WHERE id = $1`, id, rec.phase)
		}()
		close(started)
		<-finish
	}

	id := r.runWithReport("completed", withFailure())
	n, err := r.m.RetryMedia(ctx, id, actor)
	if err != nil || n != 1 {
		t.Fatalf("RetryMedia = %d, %v", n, err)
	}
	<-started
	// The row stays completed, so a crash cannot make it look interrupted.
	if s, p := r.statusPhase(id); s != "completed" || p != PhaseRetryMedia {
		t.Fatalf("while retrying: %s/%s", s, p)
	}
	if run, err := r.m.Get(ctx, id); err != nil || run.Status != StatusRunning || run.Phase != PhaseRetryMedia {
		t.Fatalf("view while retrying = %+v, %v", run, err)
	}
	if _, err := r.m.RetryMedia(ctx, id, actor); !errors.Is(err, ErrBusy) {
		t.Fatalf("second call = %v, want ErrBusy", err)
	}
	close(finish)
	r.waitFree(id)
	if s, p := r.statusPhase(id); s != "completed" || p != "audit" {
		t.Fatalf("after retrying: %s/%s", s, p)
	}
	if retried.n() != 1 {
		t.Fatalf("retryFn ran %d times", retried.n())
	}

	if _, err := r.m.RetryMedia(ctx, r.runWithReport("scanned", withFailure()), actor); !errors.Is(err, ErrState) {
		t.Fatalf("scanned run = %v, want ErrState", err)
	}
	clean := withFailure()
	clean.Errors, clean.MediaFailed = nil, 0
	var ve *ValidationError
	if _, err := r.m.RetryMedia(ctx, r.runWithReport("completed", clean), actor); !errors.As(err, &ve) {
		t.Fatalf("run without media failures = %v, want *ValidationError", err)
	}
	if _, err := r.m.RetryMedia(ctx, uuid.New(), actor); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown run = %v, want ErrNotFound", err)
	}
}

// A retry the server never finished (killed, restarted) leaves a completed row
// in the media-retry phase: it shows as a normal completed run, offers no
// Resume or Stop, and can be retried again.
func TestStrandedRetryIsCompleted(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	res := &wpimport.Result{RunID: uuid.New(), Report: &wpimport.Report{Source: "wordpress:old.example.test", Site: wpimport.Site{URL: "https://old.example.test"}},
		MediaFailed: 1, Errors: []wpimport.ItemError{{Kind: "media", ID: "9", Title: "https://old.example.test/a.pdf", Err: "HTTP 404"}}}
	id := r.runWithReport("completed", res)
	if _, err := r.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET phase = $2 WHERE id = $1`, id, PhaseRetryMedia); err != nil {
		t.Fatal(err)
	}
	run, err := r.m.Get(ctx, id)
	if err != nil || run.Status != StatusCompleted || run.Phase != "audit" || run.Result == nil {
		t.Fatalf("stranded run = %+v, %v", run, err)
	}
	if err := r.m.Resume(ctx, id, Actor{}, "", nil); !errors.Is(err, ErrState) {
		t.Fatalf("Resume = %v, want ErrState", err)
	}
	if err := r.m.Cancel(ctx, id, Actor{}); !errors.Is(err, ErrState) {
		t.Fatalf("Cancel = %v, want ErrState", err)
	}
	if s, _ := r.statusPhase(id); s != "completed" {
		t.Fatalf("status = %s", s)
	}
	r.m.retryFn = func(context.Context, uuid.UUID, *record, *wpimport.Result, Actor, *job) {}
	if n, err := r.m.RetryMedia(ctx, id, Actor{}); err != nil || n != 1 {
		t.Fatalf("RetryMedia = %d, %v", n, err)
	}
	r.waitFree(id)
}

type atomicCount struct{ v atomic.Int32 }

func (c *atomicCount) add()   { c.v.Add(1) }
func (c *atomicCount) n() int { return int(c.v.Load()) }

// A panic inside the retry job ends the retry: the run stays completed (launch
// must not mark it failed) and the audit row says what happened.
func TestRetryMediaJobPanicKeepsRunCompleted(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	id := r.runWithReport("completed", &wpimport.Result{RunID: uuid.New()})
	rec, err := r.m.record(ctx, id, wpimport.SourceName)
	if err != nil {
		t.Fatal(err)
	}
	// A result without a report makes the job dereference nil.
	prev := &wpimport.Result{RunID: uuid.New()}
	j, err := r.m.reserve(id, false)
	if err != nil {
		t.Fatal(err)
	}
	j.retry = true
	r.m.launch(id, j, func(ctx context.Context, j *job) { r.m.retryMediaJob(ctx, id, rec, prev, Actor{}, j) })
	r.waitFree(id)
	if s, p := r.statusPhase(id); s != "completed" || p != "audit" {
		t.Fatalf("after a panic: %s/%s", s, p)
	}
	var detail string
	if err := r.pool.QueryRow(ctx, `SELECT detail::text FROM hatamoto_admin_audit WHERE action = 'import.retry_media.finished' AND target = $1`, "import_run:"+id.String()).Scan(&detail); err != nil || !strings.Contains(detail, "stopped unexpectedly") {
		t.Fatalf("audit detail = %q, %v", detail, err)
	}
}

// retryRig is a rig whose manager runs the real retryMediaJob against a local
// site, with a completed run whose one library file failed.
type retryRig struct {
	*rig
	srv   *httptest.Server
	actor Actor
	hit   chan string   // the path of each request, buffered
	stop  chan struct{} // closed to free the requests the server holds
	hold  atomic.Bool   // the server holds /fixed.pdf until stop or the client leaves
	auth  atomic.Value  // the Authorization header of the last request
}

func newRetryRig(t *testing.T) *retryRig {
	t.Helper()
	r := &retryRig{rig: newRig(t), hit: make(chan string, 16), stop: make(chan struct{})}
	ctx := context.Background()
	db, err := database.New(ctx, config.DatabaseConfig{URL: r.pool.Config().ConnString(), MaxConnections: 4, MinConnections: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := r.pool.Exec(ctx, `INSERT INTO hatamoto_site_config (company_name) VALUES ('retry test') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	r.m.cfg.Deps = wpimport.NewDeps(db, wpimport.DepsConfig{MediaDir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.m.AllowPrivate = true
	r.actor = Actor{ID: uuid.New(), Email: "owner@example.test"}
	if _, err := r.pool.Exec(ctx, `INSERT INTO hatamoto_users (id, email, name) VALUES ($1, $2, 'Owner')`, r.actor.ID, r.actor.Email); err != nil {
		t.Fatal(err)
	}
	r.m.retryFn = r.m.retryMediaJob
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.auth.Store(req.Header.Get("Authorization"))
		r.hit <- req.URL.Path
		if r.hold.Load() {
			select {
			case <-r.stop:
			case <-req.Context().Done():
				return
			}
		}
		if req.URL.Path != "/fixed.pdf" {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write([]byte("%PDF-1.4\nfixed\n%%EOF\n"))
	}))
	t.Cleanup(func() {
		close(r.stop)
		r.srv.Close()
	})
	return r
}

// run inserts a completed run of the site at siteURL with one failed library file.
func (r *retryRig) completedRun(siteURL string) uuid.UUID {
	r.t.Helper()
	site := wpimport.Site{URL: siteURL}
	res := &wpimport.Result{RunID: uuid.New(), MediaFailed: 1, Report: &wpimport.Report{Source: "wordpress", Site: site},
		Errors: []wpimport.ItemError{{Kind: "media", ID: "9", Title: r.srv.URL + "/fixed.pdf", Err: "HTTP 404"}}}
	raw, err := jsonx.Marshal(res)
	if err != nil {
		r.t.Fatal(err)
	}
	opts := `{"kind":"rest","url":"` + r.srv.URL + `"}`
	var id uuid.UUID
	err = r.pool.QueryRow(context.Background(), `INSERT INTO hatamoto_import_runs (source, source_ref, status, phase, options, report)
		VALUES ('wordpress', $1, 'completed', 'audit', $2, $3) RETURNING id`, wpimport.NewStore(r.pool, site.Key()).Ref(), opts, raw).Scan(&id)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *retryRig) result(id uuid.UUID) *wpimport.Result {
	r.t.Helper()
	run, err := r.m.Get(context.Background(), id)
	if err != nil || run.Result == nil {
		r.t.Fatalf("Get = %+v, %v", run, err)
	}
	return run.Result
}

func TestRetryMediaJobEnds(t *testing.T) {
	ctx := context.Background()
	t.Run("imports the file and restores the run", func(t *testing.T) {
		r := newRetryRig(t)
		id := r.completedRun(r.srv.URL)
		if n, err := r.m.RetryMedia(ctx, id, r.actor); err != nil || n != 1 {
			t.Fatalf("RetryMedia = %d, %v", n, err)
		}
		r.waitFree(id)
		if s, p := r.statusPhase(id); s != "completed" || p != "audit" {
			t.Fatalf("after: %s/%s", s, p)
		}
		if res := r.result(id); res.MediaRetried != 1 || res.MediaFailed != 0 || len(wpimport.FailedMedia(res)) != 0 {
			t.Fatalf("result = retried %d, failed %d, errors %v", res.MediaRetried, res.MediaFailed, res.Errors)
		}
	})
	t.Run("a stop mid-download leaves the file listed", func(t *testing.T) {
		r := newRetryRig(t)
		r.hold.Store(true)
		id := r.completedRun(r.srv.URL)
		if _, err := r.m.RetryMedia(ctx, id, r.actor); err != nil {
			t.Fatal(err)
		}
		<-r.hit
		if err := r.m.Cancel(ctx, id, r.actor); err != nil {
			t.Fatal(err)
		}
		r.waitFree(id)
		if s, p := r.statusPhase(id); s != "completed" || p != "audit" {
			t.Fatalf("after a stop: %s/%s", s, p)
		}
		if res := r.result(id); res.MediaRetried != 0 || res.MediaFailed != 1 || len(wpimport.FailedMedia(res)) != 1 {
			t.Fatalf("result = retried %d, failed %d, errors %v", res.MediaRetried, res.MediaFailed, res.Errors)
		}
	})
	t.Run("a runner that cannot start is completed with a warning", func(t *testing.T) {
		r := newRetryRig(t)
		id := r.completedRun("ftp://old.example.test")
		if _, err := r.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET options = '{"kind":"wxr"}' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := r.m.RetryMedia(ctx, id, r.actor); err != nil {
			t.Fatal(err)
		}
		r.waitFree(id)
		if s, p := r.statusPhase(id); s != "completed" || p != "audit" {
			t.Fatalf("after: %s/%s", s, p)
		}
		res := r.result(id)
		if len(wpimport.FailedMedia(res)) != 1 || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "stopped") {
			t.Fatalf("result = errors %v, warnings %v", res.Errors, res.Warnings)
		}
	})
	t.Run("a REST run sends its stored application password", func(t *testing.T) {
		r := newRetryRig(t)
		id := r.completedRun(r.srv.URL)
		if _, err := r.pool.Exec(ctx, `UPDATE hatamoto_import_runs SET options = $2 WHERE id = $1`, id, `{"kind":"rest","url":"`+r.srv.URL+`","user":"owner"}`); err != nil {
			t.Fatal(err)
		}
		if err := r.m.putSecret(ctx, id, "app-pass"); err != nil {
			t.Fatal(err)
		}
		if _, err := r.m.RetryMedia(ctx, id, r.actor); err != nil {
			t.Fatal(err)
		}
		r.waitFree(id)
		if got, want := r.auth.Load(), "Basic "+base64.StdEncoding.EncodeToString([]byte("owner:app-pass")); got != want {
			t.Fatalf("Authorization = %v, want %v", got, want)
		}
	})
}
