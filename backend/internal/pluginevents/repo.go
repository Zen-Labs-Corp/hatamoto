package pluginevents

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/idle"
)

const (
	// MaxPending caps the waiting deliveries of one subscriber; a fuller
	// subscriber gets no more until it drains.
	MaxPending = 5000
	// LeaseSeconds is how long a claimed delivery stays ours before a dead
	// worker's attempt is counted and the row is released.
	LeaseSeconds = 60
	// MaxTries is the number of tries a delivery gets before it is dead.
	MaxTries = 5
	// KeepDelivered is how long delivered and skipped deliveries (and events
	// left without deliveries) are kept; KeepDead is the same for dead ones.
	KeepDelivered = 7 * 24 * time.Hour
	KeepDead      = 30 * 24 * time.Hour
)

// Emitted is an event as its emitter produced it. Public is the payload with
// personal fields removed; nil when the payload holds none.
type Emitted struct {
	Emitter, Name, Key string
	Payload, Public    []byte
	Hop                int
}

// Delivery is a claimed row: what a try needs. Attempts is the number of
// tries already made.
type Delivery struct {
	ID, EventID, Subscriber string
	Emitter, Name, Key      string
	Payload, Public         []byte
	Hop, Attempts           int
	EmittedAt               time.Time
}

// Counts are the delivery counts of one subscriber: delivered, waiting
// (pending) and failed (dead).
type Counts struct{ Delivered, Waiting, Failed int }

// Repo is the Postgres access to the plugin event tables.
type Repo struct {
	db  *database.DB
	due idle.DueLookup
}

// NewRepo returns a Repo on db.
func NewRepo(db *database.DB) *Repo { return &Repo{db: db} }

// Publish stores the event and one pending delivery per subscriber, in one
// transaction. A repeat of (emitter, key) stores nothing and reports false.
// A subscriber whose link from the emitter is switched off, or whose backlog is
// at MaxPending, gets no delivery.
func (r *Repo) Publish(ctx context.Context, e Emitted, subscribers []string) (string, bool, error) {
	tx, err := r.db.Pool().Begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var key, public any
	if e.Key != "" {
		key = e.Key
	}
	if e.Public != nil {
		public = e.Public
	}
	id := uuid.NewString()
	var stored string
	err = tx.QueryRow(ctx, `INSERT INTO hatamoto_plugin_events (id, emitter, name, idem_key, payload, payload_public, hop)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT ON CONSTRAINT hatamoto_plugin_events_key DO NOTHING RETURNING id`,
		id, e.Emitter, e.Name, key, e.Payload, public, e.Hop).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	subs := slices.Clone(subscribers)
	slices.Sort(subs)
	subs = slices.Compact(subs)
	if len(subs) > 0 {
		ids := make([]string, len(subs))
		for i := range ids {
			ids[i] = uuid.NewString()
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hatamoto_plugin_event_deliveries (id, event_id, subscriber)
			SELECT u.id::uuid, $1, u.sub FROM unnest($2::text[], $3::text[]) AS u(id, sub)
			 WHERE NOT EXISTS (SELECT 1 FROM hatamoto_plugin_event_links_off l WHERE l.emitter = $4 AND l.subscriber = u.sub)
			   AND (SELECT count(*) FROM hatamoto_plugin_event_deliveries d WHERE d.subscriber = u.sub AND d.status = 'pending') < $5`,
			stored, ids, subs, e.Emitter, MaxPending); err != nil {
			return "", false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", false, err
	}
	return stored, true, nil
}

// ClaimOne leases the oldest due delivery of a subscriber not in skip, or
// returns nil. Claiming is atomic (FOR UPDATE SKIP LOCKED) and one row at a
// time, so a run that stops early leaves nothing leased. The database clock
// decides what is due.
func (r *Repo) ClaimOne(ctx context.Context, skip []string) (*Delivery, error) {
	if skip == nil {
		skip = []string{}
	}
	var d Delivery
	var public []byte
	err := r.db.Pool().QueryRow(ctx, `WITH next AS (
		  SELECT id FROM hatamoto_plugin_event_deliveries
		   WHERE status = 'pending' AND leased_until IS NULL AND next_attempt_at <= now() AND subscriber <> ALL($1::text[])
		   ORDER BY next_attempt_at, created_at LIMIT 1 FOR UPDATE SKIP LOCKED),
		claimed AS (
		  UPDATE hatamoto_plugin_event_deliveries d SET leased_until = now() + make_interval(secs => $2)
		    FROM next WHERE d.id = next.id
		  RETURNING d.id, d.event_id, d.subscriber, d.attempts)
		SELECT c.id, c.event_id, c.subscriber, c.attempts, e.emitter, e.name, coalesce(e.idem_key, ''),
		       e.payload::text, e.payload_public::text, e.hop, e.created_at
		  FROM claimed c JOIN hatamoto_plugin_events e ON e.id = c.event_id`,
		skip, LeaseSeconds).Scan(&d.ID, &d.EventID, &d.Subscriber, &d.Attempts, &d.Emitter, &d.Name, &d.Key,
		&d.Payload, &public, &d.Hop, &d.EmittedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.Public = public
	return &d, nil
}

// SettleDead counts the try of every delivery whose lease ran out (the worker
// that claimed it died, possibly after the subscriber ran): the try is spent,
// and a delivery that keeps killing its try ends up dead.
func (r *Repo) SettleDead(ctx context.Context) (int64, error) {
	tag, err := r.db.Pool().Exec(ctx, `UPDATE hatamoto_plugin_event_deliveries SET attempts = attempts + 1, leased_until = NULL,
		last_attempt_at = now(), next_attempt_at = now(),
		error = 'the try did not finish (the call timed out or stopped)',
		status = CASE WHEN attempts + 1 >= $1 THEN 'dead' ELSE 'pending' END,
		finished_at = CASE WHEN attempts + 1 >= $1 THEN now() END
		WHERE status = 'pending' AND leased_until IS NOT NULL AND leased_until <= now()`, MaxTries)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// MarkDelivered records a successful try.
func (r *Repo) MarkDelivered(ctx context.Context, id string) error {
	return r.exec(ctx, `UPDATE hatamoto_plugin_event_deliveries SET status = 'delivered', attempts = attempts + 1, error = '',
		leased_until = NULL, last_attempt_at = now(), finished_at = now() WHERE id = $1`, id)
}

// MarkSkipped ends a delivery without a try (link off, plugin gone).
func (r *Repo) MarkSkipped(ctx context.Context, id, reason string) error {
	return r.exec(ctx, `UPDATE hatamoto_plugin_event_deliveries SET status = 'skipped', error = $2,
		leased_until = NULL, finished_at = now() WHERE id = $1`, id, reason)
}

// MarkRetry records a failed try and schedules the next one after the delay.
func (r *Repo) MarkRetry(ctx context.Context, id, errMsg string, after time.Duration) error {
	return r.exec(ctx, `UPDATE hatamoto_plugin_event_deliveries SET attempts = attempts + 1, error = $2, leased_until = NULL,
		last_attempt_at = now(), next_attempt_at = clock_timestamp() + make_interval(secs => $3) WHERE id = $1`,
		id, errMsg, after.Seconds())
}

// MarkDead records the last failed try: the delivery is dead.
func (r *Repo) MarkDead(ctx context.Context, id, errMsg string) error {
	return r.exec(ctx, `UPDATE hatamoto_plugin_event_deliveries SET status = 'dead', attempts = attempts + 1, error = $2,
		leased_until = NULL, last_attempt_at = now(), finished_at = now() WHERE id = $1`, id, errMsg)
}

// NextDue reports when the earliest pending delivery is due: its next try, or
// for a leased one the end of its lease. A query error reports due now.
func (r *Repo) NextDue(ctx context.Context) (time.Time, bool) {
	var t *time.Time
	err := r.db.Pool().QueryRow(ctx, `SELECT min(CASE WHEN leased_until IS NULL THEN next_attempt_at ELSE leased_until END)
		FROM hatamoto_plugin_event_deliveries WHERE status = 'pending'`).Scan(&t)
	return r.due.Result(t, err, time.Now(), nil, "plugin events")
}

// SetLink switches the emitter-to-subscriber link. Links are on by default, so
// only an off link is stored.
func (r *Repo) SetLink(ctx context.Context, emitter, subscriber string, on bool) error {
	if on {
		return r.exec(ctx, `DELETE FROM hatamoto_plugin_event_links_off WHERE emitter = $1 AND subscriber = $2`, emitter, subscriber)
	}
	return r.exec(ctx, `INSERT INTO hatamoto_plugin_event_links_off (emitter, subscriber) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		emitter, subscriber)
}

// LinkOn reports whether the link is on.
func (r *Repo) LinkOn(ctx context.Context, emitter, subscriber string) (bool, error) {
	var off bool
	err := r.db.Pool().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hatamoto_plugin_event_links_off WHERE emitter = $1 AND subscriber = $2)`,
		emitter, subscriber).Scan(&off)
	return !off, err
}

// LinksOff returns the switched-off links with plugin on either side, keyed
// by {emitter, subscriber}.
func (r *Repo) LinksOff(ctx context.Context, plugin string) (map[[2]string]bool, error) {
	rows, err := r.db.Pool().Query(ctx, `SELECT emitter, subscriber FROM hatamoto_plugin_event_links_off
		WHERE emitter = $1 OR subscriber = $1`, plugin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[2]string]bool{}
	for rows.Next() {
		var k [2]string
		if err := rows.Scan(&k[0], &k[1]); err != nil {
			return nil, err
		}
		out[k] = true
	}
	return out, rows.Err()
}

// Counts returns the delivery counts of one subscriber.
func (r *Repo) Counts(ctx context.Context, subscriber string) (Counts, error) {
	var c Counts
	err := r.db.Pool().QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE status = 'delivered'),
		count(*) FILTER (WHERE status = 'pending'),
		count(*) FILTER (WHERE status = 'dead')
		FROM hatamoto_plugin_event_deliveries WHERE subscriber = $1`, subscriber).Scan(&c.Delivered, &c.Waiting, &c.Failed)
	return c, err
}

// RetryDead puts the dead deliveries of a subscriber back in the queue with a
// fresh set of tries and returns how many it requeued.
func (r *Repo) RetryDead(ctx context.Context, subscriber string) (int, error) {
	tag, err := r.db.Pool().Exec(ctx, `UPDATE hatamoto_plugin_event_deliveries SET status = 'pending', attempts = 0,
		leased_until = NULL, next_attempt_at = now(), finished_at = NULL WHERE subscriber = $1 AND status = 'dead'`, subscriber)
	return int(tag.RowsAffected()), err
}

// Prune keeps the queue bounded: delivered and skipped deliveries go after
// KeepDelivered, dead ones after KeepDead, and events left without deliveries
// after KeepDelivered. Pending deliveries are never pruned.
func (r *Repo) Prune(ctx context.Context) error {
	if err := r.exec(ctx, `DELETE FROM hatamoto_plugin_event_deliveries
		WHERE (status IN ('delivered', 'skipped') AND coalesce(finished_at, created_at) < now() - make_interval(secs => $1))
		   OR (status = 'dead' AND coalesce(finished_at, created_at) < now() - make_interval(secs => $2))`,
		KeepDelivered.Seconds(), KeepDead.Seconds()); err != nil {
		return err
	}
	return r.exec(ctx, `DELETE FROM hatamoto_plugin_events e WHERE e.created_at < now() - make_interval(secs => $1)
		AND NOT EXISTS (SELECT 1 FROM hatamoto_plugin_event_deliveries d WHERE d.event_id = e.id)`, KeepDelivered.Seconds())
}

func (r *Repo) exec(ctx context.Context, sql string, args ...any) error {
	_, err := r.db.Pool().Exec(ctx, sql, args...)
	return err
}
