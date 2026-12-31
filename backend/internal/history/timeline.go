package history

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
)

// Verb is what a change did.
type Verb string

// The change verbs.
const (
	VerbAdded   Verb = "added"
	VerbChanged Verb = "changed"
	VerbRemoved Verb = "removed"
)

const (
	defaultTimelineLimit = 50
	maxTimelineLimit     = 200
	// foldWindow is how close consecutive events of one kind, verb and actor
	// must be to count as one change (a menu save writes every item).
	foldWindow = 2 * time.Second
)

// Cursor is the keyset position of the last event shown.
type Cursor struct {
	At  time.Time
	ID  int64
	End bool // the event is the end of a state, not the start of one
}

// Encode renders the cursor as "<unixnano>.<id>.<s|e>".
func (c Cursor) Encode() string {
	side := "s"
	if c.End {
		side = "e"
	}
	return strconv.FormatInt(c.At.UnixNano(), 10) + "." + strconv.FormatInt(c.ID, 10) + "." + side
}

// DecodeCursor parses Encode's output; it returns nil on bad input.
func DecodeCursor(s string) *Cursor {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return nil
	}
	nano, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return nil
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil
	}
	if parts[2] != "s" && parts[2] != "e" {
		return nil
	}
	return &Cursor{At: time.Unix(0, nano).UTC(), ID: id, End: parts[2] == "e"}
}

// TimelineQuery selects a page of changes.
type TimelineQuery struct {
	Kinds    []Kind    // empty = every kind
	Object   string    // "" = every object; a menu id also matches the events of its items
	From, To time.Time // From inclusive, To exclusive; zero = open
	Before   *Cursor   // continue after this event (older)
	Limit    int       // changes per page; default 50, max 200
}

// Change is one row of the timeline: one event, or consecutive events folded.
type Change struct {
	Kind     Kind
	Verb     Verb
	At       time.Time // the newest event of the change
	Label    string
	ObjectID string
	Parent   string // menu id for a menu_item event, else ""
	Count    int    // events folded into this change, at least 1
	Mixed    bool   // the folded events belong to more than one object
	Actor    *uuid.UUID
}

// TimelinePage is one page of changes, newest first. Next is nil on the last page.
type TimelinePage struct {
	Changes []Change
	Next    *Cursor
}

type event struct {
	id       int64
	kind     Kind
	objectID string
	parent   string
	at       time.Time
	ended    bool
	verb     Verb
	label    string
	actor    *uuid.UUID
}

func (e event) cursor() *Cursor { return &Cursor{At: e.at, ID: e.id, End: e.ended} }

func sameActor(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// fold groups consecutive events (same kind, verb and actor, within foldWindow
// of the first) into at most limit changes. It returns the cursor of the last
// event used, nil when evs is empty.
func fold(evs []event, limit int) ([]Change, *Cursor) {
	var out []Change
	var last *Cursor
	var first event
	for _, e := range evs {
		if n := len(out); n > 0 && e.kind == first.kind && e.parent == first.parent && e.verb == first.verb &&
			sameActor(e.actor, first.actor) && first.at.Sub(e.at) <= foldWindow {
			out[n-1].Count++
			out[n-1].Mixed = out[n-1].Mixed || e.objectID != out[n-1].ObjectID
			last = e.cursor()
			continue
		}
		if len(out) == limit {
			break
		}
		first = e
		out = append(out, Change{Kind: e.kind, Verb: e.verb, At: e.at, Label: e.label, ObjectID: e.objectID, Parent: e.parent, Count: 1, Actor: e.actor})
		last = e.cursor()
	}
	return out, last
}

const parentSQL = `CASE WHEN kind = 'menu_item' THEN coalesce(snapshot->>'menu_id', '') ELSE '' END`

const labelSQL = `btrim(coalesce(snapshot->>'name', snapshot->>'label', snapshot->>'source_path',
	snapshot->>'original_filename', snapshot->>'filename', '') ||
	CASE WHEN kind = 'theme_active' THEN ' ' || coalesce(snapshot->>'version', '') ELSE '' END)`

// timelineSQL lists starts (not baselines) and ends with no successor state,
// newest first with a keyset on (at, id, ended). $1 kinds, $2 from, $3 to,
// $4/$5/$6 the cursor (at, id, ended), $7 the row cap, $8 the object filter (NULL = all).
const timelineSQL = `SELECT id, kind, object_id, at, ended, op, actor, label, parent FROM (
	(SELECT id, kind, object_id, valid_from AS at, false AS ended, op, changed_by AS actor, ` + labelSQL + ` AS label, ` + parentSQL + ` AS parent
	 FROM hatamoto_history
	 WHERE op <> 'baseline'
	   AND ($1::text[] IS NULL OR kind = ANY($1))
	   AND ($8::text IS NULL OR object_id = $8 OR (kind = 'menu_item' AND snapshot->>'menu_id' = $8))
	   AND ($2::timestamptz IS NULL OR valid_from >= $2)
	   AND ($3::timestamptz IS NULL OR valid_from < $3)
	   AND ($4::timestamptz IS NULL OR (valid_from <= $4 AND (valid_from, id, false) < ($4, $5::bigint, $6::boolean)))
	 ORDER BY valid_from DESC, id DESC LIMIT $7)
	UNION ALL
	(SELECT h.id, h.kind, h.object_id, h.valid_to AS at, true AS ended, 'remove' AS op, h.ended_by AS actor, ` + labelSQL + ` AS label, ` + parentSQL + ` AS parent
	 FROM hatamoto_history h
	 WHERE h.valid_to IS NOT NULL
	   AND NOT EXISTS (SELECT 1 FROM hatamoto_history n
	                   WHERE n.kind = h.kind AND n.object_id = h.object_id AND n.valid_from = h.valid_to)
	   AND ($1::text[] IS NULL OR h.kind = ANY($1))
	   AND ($8::text IS NULL OR h.object_id = $8 OR (h.kind = 'menu_item' AND h.snapshot->>'menu_id' = $8))
	   AND ($2::timestamptz IS NULL OR h.valid_to >= $2)
	   AND ($3::timestamptz IS NULL OR h.valid_to < $3)
	   AND ($4::timestamptz IS NULL OR (h.valid_to <= $4 AND (h.valid_to, h.id, true) < ($4, $5::bigint, $6::boolean)))
	 ORDER BY h.valid_to DESC, h.id DESC LIMIT $7)
) e ORDER BY at DESC, id DESC, ended DESC LIMIT $7`

// Timeline returns the changes of every kind, newest first, one page at a time.
func (s *Store) Timeline(ctx context.Context, q TimelineQuery) (TimelinePage, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = defaultTimelineLimit
	}
	limit = min(limit, maxTimelineLimit)
	n := 4*limit + 1

	var kinds []string
	for _, k := range q.Kinds {
		kinds = append(kinds, string(k))
	}
	from, to := nullTime(q.From), nullTime(q.To)
	var before *time.Time
	var beforeID int64
	var beforeEnd bool
	if q.Before != nil {
		t := q.Before.At.Truncate(time.Microsecond)
		before, beforeID, beforeEnd = &t, q.Before.ID, q.Before.End
	}

	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return TimelinePage{}, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	var object *string
	if q.Object != "" {
		object = &q.Object
	}
	rows, err := conn.Query(ctx, timelineSQL, kinds, from, to, before, beforeID, beforeEnd, n, object)
	if err != nil {
		return TimelinePage{}, fmt.Errorf("history timeline: %w", err)
	}
	defer rows.Close()
	var evs []event
	for rows.Next() {
		var e event
		var kind, op string
		if err := rows.Scan(&e.id, &kind, &e.objectID, &e.at, &e.ended, &op, &e.actor, &e.label, &e.parent); err != nil {
			return TimelinePage{}, fmt.Errorf("scan history timeline: %w", err)
		}
		e.kind = Kind(kind)
		switch op {
		case "insert":
			e.verb = VerbAdded
		case "remove":
			e.verb = VerbRemoved
		default:
			e.verb = VerbChanged
		}
		evs = append(evs, e)
	}
	if err := rows.Err(); err != nil {
		return TimelinePage{}, fmt.Errorf("history timeline: %w", err)
	}

	changes, last := fold(evs, limit)
	page := TimelinePage{Changes: changes}
	if last != nil {
		tail := evs[len(evs)-1]
		more := len(evs) >= n || last.ID != tail.id || last.End != tail.ended || !last.At.Equal(tail.at)
		if more {
			page.Next = last
		}
	}
	return page, nil
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	t = t.Truncate(time.Microsecond)
	return &t
}

// adjacentSQL steps whole transactions. A change is a transaction's writes: inserts and
// updates by txid, removals by ended_txid, so a save that deletes and adds is one step.
// A removal recorded before ended_txid existed (NULL) stands alone. cur is the change on
// screen at $1; prev and next are the nearest other changes, reported at their last
// instant. Transactions can interleave, so prev is the last instant of that change
// before $1: stepping back always moves back.
const adjacentSQL = `WITH ev AS (
	SELECT valid_from AS at, 't' || txid AS k FROM hatamoto_history WHERE op <> 'baseline'
	UNION ALL
	SELECT h.valid_to, COALESCE('t' || h.ended_txid, 'e' || h.valid_to::text) FROM hatamoto_history h
	 WHERE h.valid_to IS NOT NULL
	   AND NOT EXISTS (SELECT 1 FROM hatamoto_history n
	                   WHERE n.kind = h.kind AND n.object_id = h.object_id AND n.valid_from = h.valid_to)
), cur AS (
	SELECT k FROM ev WHERE at <= $1 ORDER BY at DESC LIMIT 1
)
SELECT
	(SELECT max(at) FROM ev WHERE at < $1 AND k = (SELECT k FROM ev WHERE at < $1 AND k IS DISTINCT FROM (SELECT k FROM cur) ORDER BY at DESC LIMIT 1)),
	(SELECT max(at) FROM ev WHERE k = (SELECT k FROM ev WHERE at > $1 AND k IS DISTINCT FROM (SELECT k FROM cur) ORDER BY at LIMIT 1))`

// Adjacent returns the last instant of the change before the one shown at at, and of the
// change after it (nil when none). A change is a whole transaction. Baselines are not
// changes.
func (s *Store) Adjacent(ctx context.Context, at time.Time) (prev, next *time.Time, err error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, nil, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	if err := conn.QueryRow(ctx, adjacentSQL, at.Truncate(time.Microsecond)).Scan(&prev, &next); err != nil {
		return nil, nil, fmt.Errorf("history adjacent: %w", err)
	}
	return prev, next, nil
}
