package server

import (
	"context"
	"strings"

	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/wpimport"
)

// wordpressFiles forwards the old address of an imported WordPress file
// (/wp-content/uploads/2025/03/photo.jpg, or a generated size of it such as
// photo-300x200.jpg) to the file in the media library, read from the import's
// id map. Search engines and other sites link to pictures and PDFs directly.
type wordpressFiles struct{ s *Server }

func (wordpressFiles) Name() string  { return "WPFiles" }
func (wordpressFiles) Priority() int { return redirect.PriorityWPFiles }

func (p wordpressFiles) Resolve(ctx context.Context, path string) (*redirect.Match, string) {
	if t := p.s.wordpressFileTarget(ctx, path); t != "" {
		return &redirect.Match{Target: t, Status: 301, Rule: "wp-imported-file"}, "exact"
	}
	return nil, ""
}

// wordpressFileTarget is "" when no import brought the file, when it is
// private, or when two imported sites had different files at that address.
func (s *Server) wordpressFileTarget(ctx context.Context, path string) string {
	if s.db == nil || !strings.Contains(path, "/wp-content/uploads/") || len(path) > 1024 {
		return ""
	}
	rows, err := s.db.Pool().Query(ctx, `
		SELECT DISTINCT f.public_url FROM hatamoto_import_map m
		JOIN hatamoto_media f ON f.id = m.target_id
		WHERE m.kind = 'media' AND m.source_id = $1 AND m.source LIKE 'wordpress:%'
		  AND f.public_url IS NOT NULL AND f.public_url <> ''
		LIMIT 2`, wpimport.OldFileSourceID(path))
	if err != nil {
		return ""
	}
	defer rows.Close()
	var urls []string
	for rows.Next() {
		var u string
		if rows.Scan(&u) == nil {
			urls = append(urls, u)
		}
	}
	if rows.Err() != nil || len(urls) != 1 {
		return ""
	}
	return urls[0]
}
