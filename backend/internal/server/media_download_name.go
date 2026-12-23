package server

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
)

// mediaNameFunc returns the uploaded file name of the public media file at rel
// (relative to /media/), or "" when no row is known.
type mediaNameFunc func(ctx context.Context, rel string) (string, error)

const mediaNameTimeout = 2 * time.Second

// docNameExts are the extensions whose public files carry a download name.
// Images, video and audio are shown inline and never cost a lookup.
var docNameExts = map[string]bool{
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".odt": true, ".ods": true, ".odp": true, ".rtf": true, ".txt": true, ".csv": true, ".zip": true, ".epub": true,
}

// dbMediaName looks the name up by the public URL suffix, a prefix range scan
// on the reverse(public_url) index.
func dbMediaName(db *database.DB) mediaNameFunc {
	return func(ctx context.Context, rel string) (string, error) {
		conn, err := db.GetConn(ctx)
		if err != nil {
			return "", err
		}
		defer conn.Release()
		var name string
		err = conn.QueryRow(ctx, `
			SELECT original_filename FROM hatamoto_media
			WHERE reverse(public_url) LIKE $1 AND NOT private
			ORDER BY created_at DESC LIMIT 1`,
			likeEscaper.Replace(reverseString("/"+rel))+"%").Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return name, err
	}
}

// readableName is original made safe for a Content-Disposition filename, with
// the served file's extension; "" when nothing usable is left.
func readableName(original, servedExt string) string {
	name := path.Base(strings.ReplaceAll(original, `\`, "/"))
	name = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) || strings.ContainsRune(`/\"';:*?<>|`, c) {
			return -1
		}
		return c
	}, name)
	if !utf8.ValidString(name) {
		return ""
	}
	if r := []rune(name); len(r) > 120 {
		name = string(r[:120])
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || strings.HasPrefix(name, ".") {
		return ""
	}
	if !strings.EqualFold(path.Ext(name), servedExt) {
		name = strings.TrimSuffix(name, path.Ext(name)) + servedExt
	}
	return name
}

// publicMediaPolicy is the policy of a public /media file: a document gets its
// original name. The lookup fails open: any error serves the file unnamed.
func (s *Server) publicMediaPolicy(r *http.Request, rel string) servePolicy {
	ext := strings.ToLower(path.Ext(rel))
	if s.mediaNames == nil || !docNameExts[ext] {
		return servePolicy{}
	}
	ctx, cancel := context.WithTimeout(r.Context(), mediaNameTimeout)
	defer cancel()
	name, err := s.mediaNames(ctx, rel)
	if err != nil {
		s.logger.Debug("media download name lookup failed", "error", err)
		return servePolicy{}
	}
	if n := readableName(name, ext); n != "" {
		return servePolicy{Filename: n}
	}
	return servePolicy{}
}
