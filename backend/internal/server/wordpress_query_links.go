package server

import (
	"context"
	"net/url"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
)

// wordpressQueryKeys are the query keys of WordPress's plain permalinks that
// name one post or page: /?p=12 and /?page_id=7.
var wordpressQueryKeys = [...]string{"p", "page_id"}

// wordpressQueryTarget is where an old WordPress plain permalink lands: the
// public address of the page a WordPress import made from that post or page,
// read from the import's id map. A redirect rule matches the path only, so
// these addresses, which are all "/" plus a query, could not be forwarded and
// showed the home page. It is "" when the query names no imported, published
// item, or when two imported WordPress sites both had that id.
func (s *Server) wordpressQueryTarget(ctx context.Context, q url.Values) string {
	id := ""
	for _, k := range wordpressQueryKeys {
		if v := q.Get(k); v != "" {
			id = v
			break
		}
	}
	if !wordpressID(id) || s.db == nil {
		return ""
	}
	rows, err := s.db.Pool().Query(ctx, `
		SELECT target_id FROM hatamoto_import_map
		WHERE kind = 'entity' AND source_id = $1 AND source LIKE 'wordpress:%'
		LIMIT 2`, id)
	if err != nil {
		return ""
	}
	var targets []uuid.UUID
	for rows.Next() {
		var t uuid.UUID
		if rows.Scan(&t) == nil {
			targets = append(targets, t)
		}
	}
	rows.Close()
	if rows.Err() != nil || len(targets) != 1 {
		return ""
	}
	e, err := entity.NewPostgresPublicRepository(s.db).GetPublishedByID(ctx, targets[0])
	if err != nil || e == nil {
		return ""
	}
	snap := s.urlSnapshot(ctx)
	p := locateEntity(ctx, snap, entity.NewPostgresPublicRepository(s.db), e).Path
	if p == "" {
		return ""
	}
	return snap.Public(snap.WithLocale(e.Locale, p))
}

// wordpressID reports a WordPress post id: 1 to 20 digits.
func wordpressID(s string) bool {
	if s == "" || len(s) > 20 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
