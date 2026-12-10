package media

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// ErrPrivateUnavailable is returned when a file would go into a private folder
// but this install has no safe place for private files. Private files are
// never written to the public store or prefix.
var ErrPrivateUnavailable = errors.New("media: private folders need private storage: on object storage set a media prefix")

// privateSuffix is appended to the media prefix (without its trailing slash)
// to name the sibling prefix that holds private objects.
const privateSuffix = "-private/"

// PrivatePrefix returns the object-storage prefix of private files for a media
// prefix: "media/" gives "media-private/". It is a sibling of the media prefix,
// so /media never serves it. An empty media prefix has no sibling, so private
// storage is unavailable there (false).
func PrivatePrefix(mediaPrefix string) (string, bool) {
	trimmed := strings.TrimSuffix(mediaPrefix, "/")
	if trimmed == "" {
		return "", false
	}
	return trimmed + privateSuffix, true
}

// PrivateAvailable reports nil when private files have somewhere to go, else
// the reason (ErrPrivateUnavailable or the configuration error).
func (s *Service) PrivateAvailable() error {
	if s.privErr != nil {
		return s.privErr
	}
	if s.privDir == "" && s.priv == nil {
		return ErrPrivateUnavailable
	}
	return nil
}

// storeFor returns the store (and, for a local one, its disk driver) that
// holds the bytes of a public or private file. It never falls back from the
// private store to the public one.
func (s *Service) storeFor(private bool) (BlobStore, *localStore, error) {
	if !private {
		return s.store, s.local, nil
	}
	if err := s.PrivateAvailable(); err != nil {
		return nil, nil, err
	}
	if s.privDir == "" { // configured up front: never written again
		return s.priv, s.privLocal, nil
	}
	s.privOnce.Do(func() {
		if err := os.MkdirAll(s.privDir, 0o700); err != nil {
			s.privInitErr = err
			return
		}
		resolved, err := filepath.EvalSymlinks(s.privDir)
		if err != nil {
			s.privInitErr = err
			return
		}
		if overlaps(resolved, s.uploadRoot()) {
			s.privInitErr = ErrPrivateUnavailable
			return
		}
		s.privLocal = &localStore{root: resolved}
		s.priv = s.privLocal
	})
	if s.privInitErr != nil {
		return nil, nil, s.privInitErr
	}
	return s.priv, s.privLocal, nil
}

// initPrivate sets the private side of a new Service from its Config.
func (s *Service) initPrivate(logger *slog.Logger) {
	c := s.config
	switch {
	case c.PrivateErr != nil:
		s.privErr = c.PrivateErr
	case c.PrivateStore != nil:
		s.priv = c.PrivateStore
		if ls, ok := c.PrivateStore.(*localStore); ok {
			s.privLocal = ls
		}
	case c.PrivateDir != "":
		dir := resolveLoose(c.PrivateDir)
		// A private root inside the upload dir would be served by /media, and
		// one that contains it would hold public files.
		if s.local != nil && overlaps(dir, s.uploadRoot()) {
			logger.Warn("media: private storage is unavailable: it overlaps the upload directory",
				slog.String("private", dir), slog.String("uploads", s.uploadRoot()))
			s.privErr = ErrPrivateUnavailable
			return
		}
		s.privDir = dir
	}
}

// resolveLoose resolves symlinks in the longest existing ancestor of p and
// keeps the rest, so a directory that does not exist yet still compares
// against resolved paths.
func resolveLoose(p string) string {
	p = filepath.Clean(p)
	var rest []string
	for cur := p; ; cur = filepath.Dir(cur) {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{r}, rest...)
			return filepath.Join(parts...)
		}
		if filepath.Dir(cur) == cur {
			return p
		}
		rest = append([]string{filepath.Base(cur)}, rest...)
	}
}

// overlaps reports whether either directory is inside, or the same as, the other.
func overlaps(a, b string) bool {
	within := func(child, parent string) bool {
		rel, err := filepath.Rel(parent, child)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	return within(a, b) || within(b, a)
}
