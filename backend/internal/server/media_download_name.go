package server

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
)

// mediaNameFunc returns the uploaded file name of the public media file at rel
// (relative to /media/), or "" when no row is known.
type mediaNameFunc func(ctx context.Context, rel string) (string, error)

// mediaNameTimeout bounds a lookup that only decorates a response.
const mediaNameTimeout = 250 * time.Millisecond

const (
	mediaNameTTL = 60 * time.Second
	mediaNameCap = 10000
)

// docNameExts are the extensions whose public files carry a download name.
// Web images, video and audio are shown inline and never cost a lookup; HEIC
// and HEIF are listed because most browsers download them.
var docNameExts = map[string]bool{
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".odt": true, ".ods": true, ".odp": true, ".rtf": true, ".txt": true, ".csv": true, ".zip": true, ".epub": true,
	".heic": true, ".heif": true,
}

// dbMediaName looks the name up by the public URL suffix, a prefix range scan
// on the reverse(public_url) index. The row whose URL is exactly /media/rel
// wins over a longer URL that merely ends with it, then the newest.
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
			ORDER BY (public_url = $2) DESC, created_at DESC LIMIT 1`,
			likeEscaper.Replace(reverseString("/"+rel))+"%", "/media/"+rel).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return name, err
	}
}

// readableName is original made safe for a Content-Disposition filename, with
// the served file's extension; "" when nothing usable is left.
func readableName(original, servedExt string) string {
	if !utf8.ValidString(original) {
		return ""
	}
	name := path.Base(strings.ReplaceAll(original, `\`, "/"))
	name = strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) || strings.ContainsRune(`/\"';:*?<>|`, c) {
			return -1
		}
		return c
	}, name))
	if name == "" || strings.HasPrefix(name, ".") {
		return ""
	}
	// The extension is split off before truncating, so a cut name keeps it.
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if r := []rune(stem); len(r) > 120 {
		stem = strings.TrimSpace(string(r[:120]))
	}
	if !strings.EqualFold(ext, servedExt) {
		ext = servedExt
	}
	return stem + ext
}

// cachedMediaName memoises names, misses ("" answers) included, for
// mediaNameTTL, so a document served again does not reach the database. An
// error is not cached. When full, expired entries go first, then all.
func cachedMediaName(lookup mediaNameFunc, now func() time.Time) mediaNameFunc {
	type entry struct {
		name    string
		expires time.Time
	}
	var mu sync.Mutex
	m := map[string]entry{}
	return func(ctx context.Context, rel string) (string, error) {
		mu.Lock()
		e, ok := m[rel]
		mu.Unlock()
		if ok && now().Before(e.expires) {
			return e.name, nil
		}
		name, err := lookup(ctx, rel)
		if err != nil {
			return "", err
		}
		mu.Lock()
		defer mu.Unlock()
		t := now()
		if len(m) >= mediaNameCap {
			for k, e := range m {
				if !t.Before(e.expires) {
					delete(m, k)
				}
			}
			if len(m) >= mediaNameCap {
				clear(m)
			}
		}
		m[rel] = entry{name, t.Add(mediaNameTTL)}
		return name, nil
	}
}

// publicMediaPolicy is the policy of a public /media file: a document gets its
// original name, looked up only when apply writes a whole answer, so a 404 or
// a conditional request (answered 304) costs no query. The lookup fails open:
// any error serves the file unnamed.
func (s *Server) publicMediaPolicy(r *http.Request, rel string) servePolicy {
	ext := strings.ToLower(path.Ext(rel))
	if s.mediaNames == nil || !docNameExts[ext] {
		return servePolicy{}
	}
	return servePolicy{Name: func() string {
		if r.Header.Get("If-None-Match") != "" || r.Header.Get("If-Modified-Since") != "" {
			return ""
		}
		ctx, cancel := context.WithTimeout(r.Context(), mediaNameTimeout)
		defer cancel()
		name, err := s.mediaNames(ctx, rel)
		if err != nil {
			s.logger.Debug("media download name lookup failed", "error", err)
			return ""
		}
		return readableName(name, ext)
	}}
}
