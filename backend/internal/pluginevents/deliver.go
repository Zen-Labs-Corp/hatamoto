package pluginevents

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
)

// ErrSkip is what a Target returns when the delivery cannot run because the
// subscriber or the emitter is not loaded: the row is skipped, not retried.
var ErrSkip = errors.New("pluginevents: subscriber or emitter not loaded")

const (
	// runBatch bounds the deliveries tried in one run.
	runBatch = 50
	// runBudget is how long one run may take before the rest waits for the next.
	runBudget = 25 * time.Second
	// minTry is the least time left in a run worth starting another try for.
	minTry = 2 * time.Second
	// maxErrText bounds the error kept on a delivery row.
	maxErrText = 500
)

// Target runs one delivery: it calls the subscriber's export.
type Target interface {
	DeliverEvent(ctx context.Context, d Delivery) error
}

// store is the part of Repo the Deliverer uses.
type store interface {
	SettleDead(ctx context.Context) (int64, error)
	ClaimOne(ctx context.Context, skip []string) (*Delivery, error)
	LinkOn(ctx context.Context, emitter, subscriber string) (bool, error)
	MarkDelivered(ctx context.Context, id string) error
	MarkSkipped(ctx context.Context, id, reason string) error
	MarkRetry(ctx context.Context, id, errMsg string, after time.Duration) error
	MarkDead(ctx context.Context, id, errMsg string) error
}

// Deliverer runs the queued deliveries.
type Deliverer struct {
	repo   store
	target Target
	log    *slog.Logger
	budget time.Duration
	now    func() time.Time
}

// NewDeliverer returns a Deliverer that hands each due delivery to t.
func NewDeliverer(repo *Repo, t Target, log *slog.Logger) *Deliverer {
	return newDeliverer(repo, t, log)
}

func newDeliverer(repo store, t Target, log *slog.Logger) *Deliverer {
	if log == nil {
		log = slog.Default()
	}
	return &Deliverer{repo: repo, target: t, log: log, budget: runBudget, now: time.Now}
}

// Run settles lost tries, then delivers due rows one by one until none is due,
// runBatch were tried or the budget is nearly spent. A subscriber whose try
// failed is left alone for the rest of the run, so one broken plugin cannot
// starve the others.
func (d *Deliverer) Run(ctx context.Context) error {
	deadline := d.now().Add(d.budget)
	if _, err := d.repo.SettleDead(ctx); err != nil {
		return err
	}
	var skip []string
	for range runBatch {
		if deadline.Sub(d.now()) < minTry || ctx.Err() != nil {
			return ctx.Err() // the rest waits for the next run
		}
		del, err := d.repo.ClaimOne(ctx, skip)
		if err != nil || del == nil {
			return err
		}
		failed, err := d.deliver(ctx, *del)
		if err != nil {
			d.log.Warn("plugin events: could not record a delivery", "delivery", del.ID, "error", err)
		}
		if failed {
			skip = append(skip, del.Subscriber)
		}
	}
	return nil
}

// deliver runs one claimed delivery and records the outcome. failed reports a
// try that errored.
func (d *Deliverer) deliver(ctx context.Context, del Delivery) (failed bool, err error) {
	// The outcome is recorded even if the run is being cancelled; otherwise the
	// lease would expire and SettleDead would count the try blind.
	rec, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	on, err := d.repo.LinkOn(ctx, del.Emitter, del.Subscriber)
	if err != nil {
		return false, err
	}
	if !on {
		return false, d.repo.MarkSkipped(rec, del.ID, "link switched off")
	}
	callErr := d.target.DeliverEvent(ctx, del)
	switch {
	case callErr == nil:
		return false, d.repo.MarkDelivered(rec, del.ID)
	case errors.Is(callErr, ErrSkip):
		return false, d.repo.MarkSkipped(rec, del.ID, callErr.Error())
	}
	msg := clip(callErr.Error())
	if wait, more := RetryDelay(del.Attempts + 1); more {
		return true, d.repo.MarkRetry(rec, del.ID, msg, wait)
	}
	return true, d.repo.MarkDead(rec, del.ID, msg)
}

// clip bounds an error text and drops bytes Postgres text cannot hold.
func clip(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
	if len(s) > maxErrText {
		s = strings.ToValidUTF8(s[:maxErrText], "")
	}
	return s
}
