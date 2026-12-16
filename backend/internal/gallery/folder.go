package gallery

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"hatamoto.dev/core/internal/jsonx"
)

const (
	resultFile = "result.json"
	indexFile  = "index.json"
	currentRef = "current"
	// strayAge is how old an abandoned staging directory must be before gc removes it, so a
	// build that is still running is never cut from under its own process.
	strayAge = time.Hour
)

var (
	themeNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	versionRe   = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)
)

// Result is the outcome of one build, stored as result.json in the version folder.
type Result struct {
	Theme       string       `json:"theme"`
	Version     string       `json:"version"`
	Status      Status       `json:"status"`
	Reasons     []string     `json:"reasons"`
	Warnings    []string     `json:"warnings"`
	Kinds       []KindResult `json:"kinds"`
	Files       int          `json:"files"`
	Bytes       int64        `json:"bytes"`
	DurationMS  int64        `json:"duration_ms"`
	Limits      ResultLimits `json:"limits"`
	CoreVersion string       `json:"core_version"`
	StartedAt   time.Time    `json:"started_at"`
	FinishedAt  time.Time    `json:"finished_at"`
}

// ResultLimits is the form of Limits stored in result.json: encoding/json/v2 has no default
// representation for a time.Duration, and whole seconds read better in a report anyway.
type ResultLimits struct {
	TimeoutSeconds int   `json:"timeout_seconds"`
	MaxFiles       int   `json:"max_files"`
	MaxBytes       int64 `json:"max_bytes"`
}

// Stored returns l in the form result.json keeps.
func (l Limits) Stored() ResultLimits {
	return ResultLimits{TimeoutSeconds: int(l.Timeout.Seconds()), MaxFiles: l.MaxFiles, MaxBytes: l.MaxBytes}
}

// Folder is the demos tree: <Root>/<theme>/<version>/ plus a "current" symlink per theme.
type Folder struct{ Root string }

// ThemeDir returns the directory that holds every version of theme.
func (f Folder) ThemeDir(theme string) string { return filepath.Join(f.Root, theme) }

// themeDir validates theme before it is joined into a path.
func (f Folder) themeDir(theme string) (string, error) {
	if !themeNameRe.MatchString(theme) {
		return "", fmt.Errorf("invalid theme name %q", theme)
	}
	return f.ThemeDir(theme), nil
}

// versionDir validates both names before they are joined into a path.
func (f Folder) versionDir(theme, version string) (string, error) {
	td, err := f.themeDir(theme)
	if err != nil {
		return "", err
	}
	// These names belong to the theme folder itself: publishing "current" would link it to itself.
	if !versionRe.MatchString(version) || version == currentRef || version == indexFile ||
		strings.HasPrefix(version, currentRef+".tmp-") {
		return "", fmt.Errorf("invalid version %q", version)
	}
	return filepath.Join(td, version), nil
}

// Existing reads the result of a version folder. ok is false when the folder does not exist.
func (f Folder) Existing(theme, version string) (*Result, bool, error) {
	dir, err := f.versionDir(theme, version)
	if err != nil {
		return nil, false, err
	}
	r, err := readResult(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return r, true, nil
}

func readResult(dir string) (*Result, error) {
	raw, err := os.ReadFile(filepath.Join(dir, resultFile))
	if err != nil {
		return nil, err
	}
	var r Result
	if err := jsonx.Unmarshal(raw, &r, jsonx.Stored); err != nil {
		return nil, fmt.Errorf("read %s: %w", filepath.Join(dir, resultFile), err)
	}
	return &r, nil
}

// Stage creates an empty staging directory beside the version folders. A build renders into it
// and Commit renames it, so a reader never sees a half-written version.
func (f Folder) Stage(theme, version string) (string, error) {
	if _, err := f.versionDir(theme, version); err != nil {
		return "", err
	}
	td := f.ThemeDir(theme)
	if err := os.MkdirAll(td, 0o755); err != nil {
		return "", fmt.Errorf("create theme folder: %w", err)
	}
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	dir := filepath.Join(td, "."+version+".tmp-"+hex.EncodeToString(b))
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", fmt.Errorf("create staging folder: %w", err)
	}
	return dir, nil
}

// Commit writes result.json into the staged folder and renames it to <version>. It replaces a
// failed version, never a built one: a built version is immutable, so rolling forward means a
// new version number. The caller writes manifest.json before Commit.
func (f Folder) Commit(staged, theme, version string, r Result) error {
	dir, err := f.versionDir(theme, version)
	if err != nil {
		return err
	}
	if filepath.Dir(filepath.Clean(staged)) != f.ThemeDir(theme) {
		return fmt.Errorf("staged folder %q is not inside %q", staged, f.ThemeDir(theme))
	}
	if r.Status != StatusBuilt && r.Status != StatusFailed {
		return fmt.Errorf("cannot commit status %q", r.Status)
	}
	r.Theme, r.Version = theme, version
	if r.Reasons == nil {
		r.Reasons = []string{}
	}
	if r.Warnings == nil {
		r.Warnings = []string{}
	}
	if r.Kinds == nil {
		r.Kinds = []KindResult{}
	}
	raw, err := jsonx.Indent(r)
	if err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	if err := writeSynced(filepath.Join(staged, resultFile), raw); err != nil {
		return err
	}

	var trash string
	switch old, ok, err := f.Existing(theme, version); {
	case err != nil:
		return fmt.Errorf("version %s@%s exists and is unreadable: %w", theme, version, err)
	case ok && old.Status == StatusBuilt:
		return fmt.Errorf("version %s@%s is already built and immutable", theme, version)
	case ok:
		// Park the failed folder first so the rename of the new one cannot hit a non-empty target.
		trash = filepath.Join(f.ThemeDir(theme), ".old-"+filepath.Base(staged))
		if err := os.Rename(dir, trash); err != nil {
			return fmt.Errorf("replace failed version: %w", err)
		}
	default:
		if _, err := os.Lstat(dir); err == nil {
			return fmt.Errorf("version folder %s exists without a result", dir)
		}
	}
	if err := os.Rename(staged, dir); err != nil {
		if trash != "" {
			_ = os.Rename(trash, dir)
		}
		return fmt.Errorf("commit version: %w", err)
	}
	if trash != "" {
		_ = os.RemoveAll(trash)
	}
	return nil
}

// Publish points current at version. It refuses a version whose result is not built, and swaps
// the symlink with a rename so a request sees the old or the new target, never neither.
// Publishing an older version is the rollback.
func (f Folder) Publish(theme, version string) error {
	if _, err := f.versionDir(theme, version); err != nil {
		return err
	}
	r, ok, err := f.Existing(theme, version)
	switch {
	case err != nil:
		return err
	case !ok:
		return fmt.Errorf("version %s@%s has not been built", theme, version)
	case r.Status != StatusBuilt:
		return fmt.Errorf("version %s@%s is %s, only a built version can be published", theme, version, r.Status)
	}
	td := f.ThemeDir(theme)
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	tmp := filepath.Join(td, currentRef+".tmp-"+hex.EncodeToString(b))
	// The target is relative so the whole demos tree can be moved or mounted elsewhere.
	if err := os.Symlink(version, tmp); err != nil {
		return fmt.Errorf("create symlink: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(td, currentRef)); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("swap current: %w", err)
	}
	return nil
}

// Current returns the version current points at. ok is false when nothing is published.
func (f Folder) Current(theme string) (string, bool, error) {
	td, err := f.themeDir(theme)
	if err != nil {
		return "", false, err
	}
	target, err := os.Readlink(filepath.Join(td, currentRef))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read current: %w", err)
	}
	if !versionRe.MatchString(target) {
		return "", false, fmt.Errorf("current points at %q, which is not a version", target)
	}
	return target, true, nil
}

// IndexEntry is one version in index.json.
type IndexEntry struct {
	Version    string    `json:"version"`
	Status     Status    `json:"status"`
	FinishedAt time.Time `json:"finished_at"`
	Files      int       `json:"files"`
	Bytes      int64     `json:"bytes"`
}

// Index is index.json: what the gallery front end lists for one theme. It is rebuilt from the
// result.json files, so it can always be regenerated.
type Index struct {
	Theme    string       `json:"theme"`
	Current  string       `json:"current"`
	Versions []IndexEntry `json:"versions"`
}

// versions lists the version folders that have a readable result, newest first.
func (f Folder) versions(theme string) ([]*Result, error) {
	td, err := f.themeDir(theme)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(td)
	if err != nil {
		return nil, fmt.Errorf("list versions: %w", err)
	}
	var out []*Result
	for _, e := range entries {
		if !e.IsDir() || !versionRe.MatchString(e.Name()) {
			continue
		}
		r, err := readResult(filepath.Join(td, e.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		r.Version = e.Name()
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].FinishedAt.Equal(out[j].FinishedAt) {
			return out[i].FinishedAt.After(out[j].FinishedAt)
		}
		return out[i].Version > out[j].Version
	})
	return out, nil
}

// WriteIndex rewrites <theme>/index.json from the version folders.
func (f Folder) WriteIndex(theme string) error {
	rs, err := f.versions(theme)
	if err != nil {
		return err
	}
	cur, _, err := f.Current(theme)
	if err != nil {
		return err
	}
	idx := Index{Theme: theme, Current: cur, Versions: []IndexEntry{}}
	for _, r := range rs {
		idx.Versions = append(idx.Versions, IndexEntry{Version: r.Version, Status: r.Status,
			FinishedAt: r.FinishedAt, Files: r.Files, Bytes: r.Bytes})
	}
	raw, err := jsonx.Indent(idx)
	if err != nil {
		return fmt.Errorf("encode index: %w", err)
	}
	p := filepath.Join(f.ThemeDir(theme), indexFile)
	tmp := p + ".tmp"
	if err := writeSynced(tmp, raw); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// GC removes failed versions, abandoned staging folders and built versions beyond the newest
// keep. The version current points at is never removed, whatever its age. It returns the names
// removed and refreshes index.json.
func (f Folder) GC(theme string, keep int) (removed []string, err error) {
	td, err := f.themeDir(theme)
	if err != nil {
		return nil, err
	}
	if keep < 1 {
		return nil, fmt.Errorf("keep must be at least 1, got %d", keep)
	}
	cur, _, err := f.Current(theme)
	if err != nil {
		return nil, err
	}
	rs, err := f.versions(theme)
	if err != nil {
		return nil, err
	}
	drop := func(name string) error {
		// RemoveAll does not follow symlinks, and name came from a directory listing of td.
		if err := os.RemoveAll(filepath.Join(td, name)); err != nil {
			return fmt.Errorf("remove %s: %w", name, err)
		}
		removed = append(removed, name)
		return nil
	}
	built := 0
	for _, r := range rs {
		if r.Version == cur {
			built++
			continue
		}
		if r.Status == StatusBuilt {
			built++
			if built <= keep {
				continue
			}
		}
		if err := drop(r.Version); err != nil {
			return removed, err
		}
	}

	entries, err := os.ReadDir(td)
	if err != nil {
		return removed, fmt.Errorf("list %s: %w", td, err)
	}
	for _, e := range entries {
		// Staging folders and the parked replaced folders start with a dot; a half-made symlink
		// starts with "current.tmp-". Real versions start with a letter or digit.
		stray := (strings.HasPrefix(e.Name(), ".") && strings.Contains(e.Name(), ".tmp-")) ||
			strings.HasPrefix(e.Name(), currentRef+".tmp-")
		if !stray {
			continue
		}
		if info, err := e.Info(); err != nil || time.Since(info.ModTime()) < strayAge {
			continue
		}
		if err := drop(e.Name()); err != nil {
			return removed, err
		}
	}
	sort.Strings(removed)
	return removed, f.WriteIndex(theme)
}

// CopyScreenshot copies assets/screenshot.png of the theme package to screenshots/screenshot.png
// under dst. It reports false when the package ships none.
func CopyScreenshot(pkg fs.FS, dst string) (bool, error) {
	raw, err := fs.ReadFile(pkg, "assets/screenshot.png")
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read package screenshot: %w", err)
	}
	dir := filepath.Join(dst, "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	return true, writeSynced(filepath.Join(dir, "screenshot.png"), raw)
}

// writeSynced writes data and flushes it to disk before the caller renames the file into place.
func writeSynced(path string, data []byte) (err error) {
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := fh.Close(); err == nil {
			err = cerr
		}
	}()
	if _, err = fh.Write(data); err != nil {
		return err
	}
	return fh.Sync()
}
