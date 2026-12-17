package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"hatamoto.dev/core/internal/kit"
)

// The wizard applies a kit in the background: installing its packages can take longer than a
// request may, so the POST starts a job and answers at once, and the progress page polls it.
// One job per site: the wizard applies one kit. The state is in memory; a restart loses it, which
// is safe because an apply can run again (finished items are skipped) and a finished one has
// already completed setup in the database.

type kitJobState string

const (
	kitJobRunning kitJobState = "running"
	kitJobDone    kitJobState = "done"
	kitJobFailed  kitJobState = "failed"
)

// kitJobTimeout bounds one background apply.
const kitJobTimeout = 15 * time.Minute

const (
	kitRowWaiting = "waiting"
	kitRowRunning = "running"
	kitRowDone    = "done"
	kitRowFailed  = "failed"

	kitContentKey   = "content"
	kitContentLabel = "Theme, pages, menus and forms"
)

// kitJobRow is one line of the progress list. Key is "plugin:<name>" or kitContentKey.
type kitJobRow struct{ Key, Label, State string }

type kitJob struct {
	Name, Title string
	form        url.Values    // the posted form minus "_csrf", re-posted by Try again
	done        chan struct{} // closed when the goroutine ends (tests wait on it)

	// Guarded by kitJobs.mu.
	state   kitJobState
	rows    []kitJobRow
	failure string // owner text for a failed run
	summary string // kitSummary of a finished run
}

type kitJobs struct {
	mu  sync.Mutex
	job *kitJob
}

// kitJobView is a copy of a job for rendering; the live job is never handed out.
type kitJobView struct {
	Name, Title string
	State       kitJobState
	Rows        []kitJobRow
	Failure     string
	Summary     string
	Form        url.Values
}

func (j *kitJob) view() kitJobView {
	form := make(url.Values, len(j.form))
	for k, v := range j.form {
		form[k] = append([]string(nil), v...)
	}
	return kitJobView{Name: j.Name, Title: j.Title, State: j.state, Rows: append([]kitJobRow(nil), j.rows...), Failure: j.failure, Summary: j.summary, Form: form}
}

// current is the job for the kit, when there is one.
func (k *kitJobs) current(name string) (kitJobView, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.job == nil || k.job.Name != name {
		return kitJobView{}, false
	}
	return k.job.view(), true
}

// active is the job that is running or done, whatever kit it applies.
func (k *kitJobs) active() (kitJobView, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.job == nil || k.job.state == kitJobFailed {
		return kitJobView{}, false
	}
	return k.job.view(), true
}

// begin installs job unless one is running or done (then that one is returned and started is
// false). A failed job is replaced: that is Try again.
func (k *kitJobs) begin(job *kitJob) (v kitJobView, started bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.job != nil && k.job.state != kitJobFailed {
		return k.job.view(), false
	}
	k.job = job
	return job.view(), true
}

func newKitJob(p *kitApplyPrep, form url.Values) *kitJob {
	job := &kitJob{Name: p.Name, Title: p.pl.Kit.DisplayTitle(), done: make(chan struct{}), state: kitJobRunning}
	job.form = url.Values{}
	for k, v := range form {
		if k != "_csrf" {
			job.form[k] = append([]string(nil), v...)
		}
	}
	for _, st := range p.pl.Plugins {
		if st.Action == kit.ActionInstall {
			job.rows = append(job.rows, kitJobRow{Key: "plugin:" + st.Name, Label: st.Name, State: kitRowWaiting})
		}
	}
	job.rows = append(job.rows, kitJobRow{Key: kitContentKey, Label: kitContentLabel, State: kitRowWaiting})
	return job
}

// progress records one step of the apply on the rows.
func (k *kitJobs) progress(job *kitJob, s kit.ApplyStep) {
	k.mu.Lock()
	defer k.mu.Unlock()
	key, state := kitContentKey, kitRowRunning
	if s.Phase == kit.PhasePlugins {
		if s.Name == "" {
			return // the phase itself: its installs say it all
		}
		key = "plugin:" + s.Name
	}
	if s.Done && s.Name != "" {
		state = kitRowDone
	} else if s.Done {
		return // a content phase ended; the next one (or success) moves the row
	}
	for i := range job.rows {
		if job.rows[i].Key == key {
			job.rows[i].State = state
		}
	}
}

// fail marks the job failed: the running row (or the content row) becomes failed. A failed
// package install reads "<name> could not be installed: <cause>." from err; any other failure
// shows msg.
func (k *kitJobs) fail(job *kitJob, err error, msg string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	at := len(job.rows) - 1
	for i := range job.rows {
		if job.rows[i].State == kitRowRunning {
			at = i
			break
		}
	}
	job.rows[at].State = kitRowFailed
	job.state = kitJobFailed
	job.failure = msg
	if err != nil && strings.HasPrefix(job.rows[at].Key, "plugin:") {
		cause := errors.Unwrap(err)
		if cause == nil {
			cause = err
		}
		job.failure = fmt.Sprintf("%s could not be installed: %s", job.rows[at].Label, fullStop(cause.Error()))
	}
}

func (k *kitJobs) succeed(job *kitJob, summary string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for i := range job.rows {
		job.rows[i].State = kitRowDone
	}
	job.state = kitJobDone
	job.summary = summary
}

// startKitJob applies the prepared kit in the background, then finishes setup like the
// synchronous wizard did: the kit first so its menus win over the core seed. It returns at once.
func (a *Admin) startKitJob(r *http.Request, p *kitApplyPrep) (v kitJobView, started bool) {
	job := newKitJob(p, r.PostForm)
	if v, started = a.kitJobs.begin(job); !started {
		return v, false
	}
	// The goroutine outlives the request: it gets a clone on a detached context, which keeps the
	// signed-in user and the headers the audit reads.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), kitJobTimeout)
	rj := r.Clone(ctx)
	go func() {
		defer close(job.done)
		defer cancel()
		defer func() {
			if v := recover(); v != nil {
				a.logger().Error("kit apply panicked", "kit", p.Name, "panic", v, "stack", string(debug.Stack()))
				a.kitJobs.fail(job, nil, kitFailureMessage(nil))
			}
		}()
		res, err := a.runKitApply(rj, p, func(s kit.ApplyStep) { a.kitJobs.progress(job, s) })
		if err != nil {
			a.logger().Error("kit apply", "kit", p.Name, "err", err)
			a.kitJobs.fail(job, err, kitFailureMessage(err))
			return
		}
		if res.Created["forms"] > 0 {
			a.defaultNotifyEmail(rj)
		}
		if err := a.finishSetup(rj); err != nil {
			a.logger().Error("kit apply: finishing setup", "kit", p.Name, "err", err)
			a.kitJobs.fail(job, nil, "The kit is applied, but we could not finish setup. Try again to finish.")
			return
		}
		a.kitJobs.succeed(job, kitSummary(res))
	}()
	return v, true
}
