package media

import (
	"context"
	"errors"
	"fmt"
	"hatamoto.dev/core/internal/jsonx"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"hatamoto.dev/core/internal/database"
)

// MaxPartBytes is the largest archive one bundle part may be (4 GiB). It is a
// variable so tests can use a small limit.
var MaxPartBytes int64 = 4 << 30

// Store-only ZIP64 archive overhead, per entry and per archive. These mirror
// the layout of the zipstream package, which writes the archive: a local
// header (30 + name + 20 ZIP64 extra), the data, a 24-byte ZIP64 data
// descriptor, and a central directory record (46 + name + 28 ZIP64 extra);
// then the ZIP64 end record (56), its locator (20) and the end record (22).
const (
	zipEntryFixed   = (30 + 20) + 24 + (46 + 28)
	zipArchiveFixed = 56 + 20 + 22
	// zipNameCopies is how often an entry's name appears: local and central header.
	zipNameCopies = 2
)

// zipEntrySize is what one entry adds to an archive.
func zipEntrySize(nameLen int, size int64) int64 {
	return zipEntryFixed + zipNameCopies*int64(nameLen) + size
}

// MaxBundleNameLen is the longest entry name, in characters.
const MaxBundleNameLen = 200

// BundleEntry is one file of a bundle part.
type BundleEntry struct {
	ID       uuid.UUID `json:"id"`
	Key      string    `json:"key"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	CRC      *uint32   `json:"crc,omitempty"`
	Modified time.Time `json:"modified"`
}

// BundlePart is one archive of a bundle. Bytes is the exact length of the
// archive of Entries.
type BundlePart struct {
	Bytes   int64         `json:"bytes"`
	Entries []BundleEntry `json:"entries"`
}

// Bundle is the persisted layout behind a /-/pm/ bundle link: the parts and
// their entries, so a link needs to carry only the bundle id and a part number.
type Bundle struct {
	ID        uuid.UUID
	Plugin    string
	Size      string
	Name      string
	Parts     []BundlePart
	ExpiresAt time.Time
}

// TooLargeError is returned by PlanParts for a single file that cannot fit in
// one part.
type TooLargeError struct{ ID uuid.UUID }

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("media: file %s does not fit in one bundle part", e.ID)
}

// PlanParts packs entries, in order, into parts of at most MaxPartBytes each.
// Packing is greedy: a part is closed when the next entry would not fit. The
// same input always gives the same parts.
func PlanParts(entries []BundleEntry) ([]BundlePart, error) {
	var parts []BundlePart
	var cur BundlePart
	size := int64(zipArchiveFixed)
	for _, e := range entries {
		add := zipEntrySize(len(e.Name), e.Size)
		if zipArchiveFixed+add > MaxPartBytes {
			return nil, &TooLargeError{ID: e.ID}
		}
		if len(cur.Entries) > 0 && size+add > MaxPartBytes {
			cur.Bytes = size
			parts = append(parts, cur)
			cur, size = BundlePart{}, zipArchiveFixed
		}
		cur.Entries = append(cur.Entries, e)
		size += add
	}
	if len(cur.Entries) > 0 {
		cur.Bytes = size
		parts = append(parts, cur)
	}
	return parts, nil
}

// EntryNames returns the archive name of each item, in order: its original
// file name made safe (no path separators or control characters, at most
// MaxBundleNameLen characters), with the extension of the copy that is
// archived, and made unique with " (2)", " (3)" before the extension. Names
// are compared ignoring case, so the archive also unpacks on case-insensitive
// file systems.
func EntryNames(items []*Media, size string) []string {
	used := map[string]bool{}
	out := make([]string, len(items))
	for i, m := range items {
		name := safeEntryName(m.OriginalFilename)
		if name == "" {
			name = safeEntryName(m.Filename)
		}
		if name == "" {
			name = "file"
		}
		if size != "original" && size != "" {
			// A copy keeps the original's type, so only a changed extension needs fixing.
			if ext := filepath.Ext(variantKey(m, size)); ext != "" && !strings.EqualFold(ext, filepath.Ext(name)) {
				name = strings.TrimSuffix(name, filepath.Ext(name)) + ext
			}
		}
		ext := filepath.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		cand := name
		for n := 2; used[strings.ToLower(cand)]; n++ {
			cand = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		used[strings.ToLower(cand)] = true
		out[i] = cand
	}
	return out
}

// variantKey is the key of the original-format copy of size, or the original's.
func variantKey(m *Media, size string) string {
	for _, v := range m.Variants {
		if v.Size == size && v.Format == "" {
			return v.Path
		}
	}
	return m.StoragePath
}

func safeEntryName(s string) string {
	s = strings.ToValidUTF8(s, "_")
	s = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == '"' || r < 0x20 || r == 0x7f {
			return '_'
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "." || s == ".." {
		return ""
	}
	if utf8.RuneCountInString(s) > MaxBundleNameLen {
		ext := filepath.Ext(s)
		if utf8.RuneCountInString(ext) > 20 {
			ext = ""
		}
		keep := MaxBundleNameLen - utf8.RuneCountInString(ext)
		r := []rune(strings.TrimSuffix(s, ext))
		s = string(r[:keep]) + ext
	}
	return s
}

// statWorkers bounds the concurrent size lookups of BundleEntries.
const statWorkers = 8

// BundleEntries describes the files of a bundle, in the order of items: the
// archive name, the key in the private store and the size of the copy of size.
// An original's size is read from the row; the size of a copy is looked up in
// the store (a HEAD request on object storage), 8 at a time. Every item must
// be private.
func (s *Service) BundleEntries(ctx context.Context, items []*Media, size string) ([]BundleEntry, error) {
	names := EntryNames(items, size)
	entries := make([]BundleEntry, len(items))
	stats := make([]Stater, len(items))
	for i, m := range items {
		st, key, err := s.PrivateObject(m, size)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.ID, err)
		}
		entries[i] = BundleEntry{ID: m.ID, Key: key, Name: names[i], Size: m.FileSize, Modified: m.CreatedAt}
		if key != m.StoragePath || m.FileSize <= 0 {
			sr, ok := st.(Stater)
			if !ok {
				return nil, errors.New("the private store cannot report object sizes")
			}
			stats[i] = sr
		}
	}
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		sem      = make(chan struct{}, statWorkers)
	)
	for i := range entries {
		if stats[i] == nil {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			info, err := stats[i].Stat(ctx, entries[i].Key)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: %w", entries[i].ID, err)
				}
				return
			}
			entries[i].Size = info.Size
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return entries, nil
}

// BundleStore persists bundle layouts in hatamoto_media_bundles.
type BundleStore struct{ db *database.DB }

// NewBundleStore returns a store over db.
func NewBundleStore(db *database.DB) *BundleStore { return &BundleStore{db: db} }

// ErrBundleNotFound is returned for an unknown or expired bundle.
var ErrBundleNotFound = errors.New("media: bundle not found")

// bundleKeep is how long an expired layout is kept before Create removes it.
const bundleKeep = time.Hour

// Create stores x and removes layouts that expired more than an hour ago.
func (b *BundleStore) Create(ctx context.Context, x *Bundle) error {
	parts, err := jsonx.Marshal(x.Parts)
	if err != nil {
		return fmt.Errorf("failed to marshal bundle parts: %w", err)
	}
	conn, err := b.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `DELETE FROM hatamoto_media_bundles WHERE expires_at < now() - $1::interval`,
		fmt.Sprintf("%d seconds", int(bundleKeep.Seconds()))); err != nil {
		return fmt.Errorf("failed to remove expired bundles: %w", err)
	}
	if _, err := conn.Exec(ctx, `
		INSERT INTO hatamoto_media_bundles (id, plugin, size, name, parts, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		x.ID, x.Plugin, x.Size, x.Name, parts, x.ExpiresAt); err != nil {
		return fmt.Errorf("failed to create bundle: %w", err)
	}
	return nil
}

// Get returns a bundle that has not expired.
func (b *BundleStore) Get(ctx context.Context, id uuid.UUID) (*Bundle, error) {
	conn, err := b.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	var x Bundle
	var parts []byte
	err = conn.QueryRow(ctx, `
		SELECT id, plugin, size, name, parts, expires_at FROM hatamoto_media_bundles
		WHERE id = $1 AND expires_at > now()`, id).Scan(&x.ID, &x.Plugin, &x.Size, &x.Name, &parts, &x.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrBundleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get bundle: %w", err)
	}
	if err := jsonx.Unmarshal(parts, &x.Parts, jsonx.StoredLoose); err != nil {
		return nil, fmt.Errorf("failed to read bundle parts: %w", err)
	}
	return &x, nil
}

// SaveCRCs stores CRC-32 values computed while streaming part, keyed by entry
// index, so a later request does not read those files again. A CRC already
// stored is kept.
func (b *BundleStore) SaveCRCs(ctx context.Context, id uuid.UUID, part int, crcs map[int]uint32) error {
	if len(crcs) == 0 {
		return nil
	}
	conn, err := b.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback after commit is a no-op
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT parts FROM hatamoto_media_bundles WHERE id = $1 FOR UPDATE`, id).Scan(&raw); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBundleNotFound
		}
		return fmt.Errorf("failed to read bundle: %w", err)
	}
	var parts []BundlePart
	if err := jsonx.Unmarshal(raw, &parts, jsonx.StoredLoose); err != nil {
		return fmt.Errorf("failed to read bundle parts: %w", err)
	}
	if part < 0 || part >= len(parts) {
		return fmt.Errorf("bundle %s has no part %d", id, part)
	}
	for i, crc := range crcs {
		if i < 0 || i >= len(parts[part].Entries) {
			return fmt.Errorf("bundle part %d has no entry %d", part, i)
		}
		if parts[part].Entries[i].CRC == nil {
			c := crc
			parts[part].Entries[i].CRC = &c
		}
	}
	out, err := jsonx.Marshal(parts)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE hatamoto_media_bundles SET parts = $2 WHERE id = $1`, id, out); err != nil {
		return fmt.Errorf("failed to save bundle CRCs: %w", err)
	}
	return tx.Commit(ctx)
}
