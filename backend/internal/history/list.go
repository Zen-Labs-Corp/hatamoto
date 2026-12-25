package history

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/core/internal/database"
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

// ErrBadCursor reports a list cursor that was not issued by List.
var ErrBadCursor = errors.New("history: bad cursor")

// ErrUnknownKind reports a kind filter that is not a recorded kind.
var ErrUnknownKind = errors.New("history: unknown kind")

// ListQuery filters the raw history, newest first.
type ListQuery struct {
	Kind     Kind      // "" = every kind
	ObjectID string    // needs Kind
	From, To time.Time // zero = open; on valid_from: From <= valid_from < To
	Cursor   string    // opaque, from ListPage.Next
	Limit    int       // default 50, max 200
}

// ListPage is one page of versions without snapshots; Next is "" on the last page.
type ListPage struct {
	Versions []Version
	Next     string
}

type listCursor struct {
	at time.Time
	id int64
}

func (c listCursor) encode() string {
	return strconv.FormatInt(c.at.UnixMicro(), 10) + "." + strconv.FormatInt(c.id, 10)
}

func decodeListCursor(s string) (listCursor, error) {
	us, id, ok := strings.Cut(s, ".")
	if !ok {
		return listCursor{}, ErrBadCursor
	}
	u, err := strconv.ParseInt(us, 10, 64)
	if err != nil {
		return listCursor{}, ErrBadCursor
	}
	i, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return listCursor{}, ErrBadCursor
	}
	return listCursor{at: time.UnixMicro(u).UTC(), id: i}, nil
}

func listLimit(n int) int {
	if n <= 0 {
		return defaultListLimit
	}
	return min(n, maxListLimit)
}

// List returns raw history versions, newest first, baseline rows included.
// Snapshots are not loaded: every Version.Snapshot is the JSON null.
func (s *Store) List(ctx context.Context, q ListQuery) (ListPage, error) {
	if q.Kind != "" && !q.Kind.Valid() {
		return ListPage{}, ErrUnknownKind
	}
	if q.ObjectID != "" && q.Kind == "" {
		return ListPage{}, errors.New("history: object id needs a kind")
	}
	limit := listLimit(q.Limit)
	var after *listCursor
	if q.Cursor != "" {
		c, err := decodeListCursor(q.Cursor)
		if err != nil {
			return ListPage{}, err
		}
		after = &c
	}
	var cAt *time.Time
	var cID int64
	if after != nil {
		cAt, cID = &after.at, after.id
	}

	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return ListPage{}, fmt.Errorf("acquire db conn: %w", err)
	}
	defer conn.Release()

	rows, err := conn.Query(ctx, `SELECT id, kind, object_id, 'null'::jsonb, op, valid_from, valid_to, changed_by, ended_by
		FROM hatamoto_history
		WHERE ($1 = '' OR kind = $1) AND ($2 = '' OR object_id = $2)
		  AND ($3::timestamptz IS NULL OR valid_from >= $3)
		  AND ($4::timestamptz IS NULL OR valid_from < $4)
		  AND ($5::timestamptz IS NULL OR (valid_from, id) < ($5, $6))
		ORDER BY valid_from DESC, id DESC LIMIT $7`,
		string(q.Kind), q.ObjectID, nullTime(q.From), nullTime(q.To), cAt, cID, limit+1)
	if err != nil {
		return ListPage{}, fmt.Errorf("history list: %w", err)
	}
	defer rows.Close()
	var page ListPage
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return ListPage{}, fmt.Errorf("scan history: %w", err)
		}
		page.Versions = append(page.Versions, v)
	}
	if err := rows.Err(); err != nil {
		return ListPage{}, fmt.Errorf("history list: %w", err)
	}
	if len(page.Versions) > limit {
		page.Versions = page.Versions[:limit]
		last := page.Versions[limit-1]
		page.Next = listCursor{at: last.ValidFrom, id: last.ID}.encode()
	}
	return page, nil
}
