package server

import (
	"context"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/taxonomy"
)

// wordpressQueryKeys are the query keys of WordPress's plain permalinks that
// name one post or page: /?p=12 and /?page_id=7.
var wordpressQueryKeys = [...]string{"p", "page_id"}

// wordpressTermKeys are the query keys of WordPress's plain permalinks that
// name a category or tag archive: /?cat=3 and /?tag=news, plus the slug and
// id forms WordPress also answers (?category_name=news, ?tag_id=5). byID marks
// a key whose value is the term's WordPress id rather than its slug.
var wordpressTermKeys = [...]struct {
	key, taxonomy string
	byID          bool
}{
	{"cat", "category", true},
	{"category_name", "category", false},
	{"tag", "post_tag", false},
	{"tag_id", "post_tag", true},
}

// wordpressQueryTarget is where an old WordPress plain permalink lands: the
// public address of the page a WordPress import made from that post or page,
// or of the category or tag archive made from that term, read from the
// import's id map. A redirect rule matches the path only, so these addresses,
// which are all "/" plus a query, could not be forwarded and showed the home
// page. It is "" when the query names nothing imported and public, or when two
// imported WordPress sites both had that id.
func (s *Server) wordpressQueryTarget(ctx context.Context, q url.Values) string {
	if s.db == nil {
		return ""
	}
	for _, k := range wordpressQueryKeys {
		if v := q.Get(k); v != "" {
			return s.wordpressEntityTarget(ctx, v)
		}
	}
	for _, k := range wordpressTermKeys {
		if v := q.Get(k.key); v != "" {
			return s.wordpressTermTarget(ctx, k.taxonomy, v, k.byID)
		}
	}
	return ""
}

// wordpressEntityTarget is the public address of the page imported from the
// WordPress post or page with that id.
func (s *Server) wordpressEntityTarget(ctx context.Context, id string) string {
	if !wordpressID(id) {
		return ""
	}
	target, ok := s.wordpressMapped(ctx, "entity", []string{id})
	if !ok {
		return ""
	}
	e, err := entity.NewPostgresPublicRepository(s.db).GetPublishedByID(ctx, target)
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

// wordpressTermTarget is the archive address of the term imported from the
// WordPress category or tag that v names, by id or by slug. The import maps a
// term by its WordPress slug as WordPress stores it, percent-encoded for a
// slug in another script, so a decoded slug is also looked up in that form.
// A nested category slug (?category_name=parent/child) names its last part.
func (s *Server) wordpressTermTarget(ctx context.Context, taxonomyName, v string, byID bool) string {
	kind, keys := "term_id", []string{taxonomyName + ":" + v}
	if byID {
		if !wordpressID(v) {
			return ""
		}
	} else {
		if i := strings.LastIndexByte(v, '/'); i >= 0 {
			v = v[i+1:]
		}
		// ?tag=a,b and ?tag=a+b are WordPress's any-of and all-of tag
		// queries: no one archive shows them.
		if v == "" || len(v) > 200 || strings.ContainsAny(v, ", +") {
			return ""
		}
		kind, keys = "term", []string{taxonomyName + ":" + v}
		if enc := strings.ToLower(url.PathEscape(v)); enc != v {
			keys = append(keys, taxonomyName+":"+enc)
		}
	}
	target, ok := s.wordpressMapped(ctx, kind, keys)
	if !ok {
		return ""
	}
	repo := taxonomy.NewPostgresRepository(s.db)
	t, err := repo.GetTerm(ctx, target)
	if err != nil || t == nil {
		return ""
	}
	if err := taxonomy.FillPaths(ctx, repo, t); err != nil {
		return ""
	}
	return s.urlSnapshot(ctx).Public(taxonomy.ArchivePrefix(t.Kind) + firstNonEmpty(t.Path, t.Slug))
}

// wordpressMapped is the one target a WordPress import mapped any of the
// source ids to, for that kind of the id map. ok is false when none matches
// or when two imported WordPress sites both had the id.
func (s *Server) wordpressMapped(ctx context.Context, kind string, sourceIDs []string) (uuid.UUID, bool) {
	rows, err := s.db.Pool().Query(ctx, `
		SELECT DISTINCT target_id FROM hatamoto_import_map
		WHERE kind = $1 AND source_id = ANY($2) AND source LIKE 'wordpress:%'
		LIMIT 2`, kind, sourceIDs)
	if err != nil {
		return uuid.Nil, false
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
		return uuid.Nil, false
	}
	return targets[0], true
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
