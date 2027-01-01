package admin

import (
	"crypto/rand"
	"encoding/hex"
	"path"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/wpimport"
)

// keptFilesTTL and keptFilesCap bound the files an import options form holds
// on to: an owner fixes a refused file within minutes, and only a handful of
// imports wait at a time.
const (
	keptFilesTTL = 30 * time.Minute
	keptFilesCap = 16
)

// keptFile is a settings or redirects file the options form accepted while it
// refused another one. Only the parsed values are held, in memory, for one
// run and one user: the raw bytes are never kept, sent back or stored.
type keptFile struct {
	run  uuid.UUID
	user string
	name string
	seo  *wpimport.SEOFile
	rule *wpimport.RedirectsFile
	at   time.Time
}

// keptFileStore holds keptFile values under random tokens. The zero value is
// ready to use.
type keptFileStore struct {
	mu    sync.Mutex
	items map[string]keptFile
}

// put stores f and returns its token, "" when no token could be made.
func (s *keptFileStore) put(f keptFile) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	token := hex.EncodeToString(b[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.items == nil {
		s.items = map[string]keptFile{}
	}
	for k, v := range s.items {
		if now.Sub(v.at) > keptFilesTTL {
			delete(s.items, k)
		}
	}
	for len(s.items) >= keptFilesCap {
		oldest := ""
		for k, v := range s.items {
			if oldest == "" || v.at.Before(s.items[oldest].at) {
				oldest = k
			}
		}
		delete(s.items, oldest)
	}
	f.at = now
	s.items[token] = f
	return token
}

// get returns the file kept under token for this run and user.
func (s *keptFileStore) get(token string, run uuid.UUID, user string) (keptFile, bool) {
	if token == "" {
		return keptFile{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.items[token]
	if !ok || f.run != run || f.user != user || time.Since(f.at) > keptFilesTTL {
		return keptFile{}, false
	}
	return f, true
}

// keptFileName is the file's own name as the options form shows it: no
// folders, at most 80 characters.
func keptFileName(l i18n.Localizer, name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
	if name == "." || name == "/" || !utf8.ValidString(name) {
		return l.T(msgImportTheFile)
	}
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	return name
}

// keptFileView is a kept file as the options form offers it again.
type keptFileView struct {
	Token string
	Label string
}
