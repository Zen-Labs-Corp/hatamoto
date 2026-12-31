// Package previewsite stores shared links to a preview of the whole site,
// drafts included. A link is a 32-byte random bearer token; only its SHA-256 is
// persisted, so a database read cannot reveal a usable link, and the token is
// shown once on creation. An optional password is stored as an Argon2 hash.
package previewsite

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/database"
)

const (
	// MaxActive is the cap of live preview sites.
	MaxActive = 20
	// Grace is how long an ended site is kept before Sweep deletes it, so a
	// visitor still gets "this preview has ended" for a while.
	Grace = time.Hour
	// TokenLen is the length of a token (32 bytes, unpadded base64url).
	TokenLen = 43
	// DefaultLifetime is the pre-selected key of Lifetimes.
	DefaultLifetime = "7d"
	// tailLen is how many token characters are kept to tell sites apart.
	tailLen = 4
	// maxName is the longest name in runes.
	maxName = 120
)

// Lifetimes are the allowed link lifetimes by form key.
var Lifetimes = map[string]time.Duration{
	"1d":  24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
	"30d": 30 * 24 * time.Hour,
}

var (
	// ErrTTL is returned for a lifetime that is not one of Lifetimes.
	ErrTTL = errors.New("previewsite: lifetime must be 1, 7 or 30 days")
	// ErrTooMany is returned when MaxActive sites are already live.
	ErrTooMany = errors.New("previewsite: too many active preview sites")
	// ErrName is returned for an empty or over-long name.
	ErrName = errors.New("previewsite: name must be 1 to 120 characters")
)

// State tells whether a looked-up site can be used.
type State int

const (
	// Unknown means no such site.
	Unknown State = iota
	// Active means the site is neither revoked nor expired.
	Active
	// Ended means the site was revoked or has expired.
	Ended
)

// Site is one stored preview site. The token and the password hash are not
// exposed.
type Site struct {
	ID                         uuid.UUID
	Name, TokenTail            string
	CreatedByName              string
	CreatedBy                  *uuid.UUID
	CreatedAt, ExpiresAt       time.Time
	RevokedAt, FirstOpenedAt   *time.Time
	HasPassword, IncludeDrafts bool
	AllowComments              bool
	Opens                      int
	// BranchID is the branch the site shows; nil for a preview of the live site.
	BranchID     *uuid.UUID
	passwordHash string
}

// CreateInput describes a new site.
type CreateInput struct {
	Name, Password string
	TTL            time.Duration
	IncludeDrafts  bool
	CreatedBy      *uuid.UUID
	CreatedByName  string
	// BranchID makes a link to a branch; nil for the live site.
	BranchID *uuid.UUID
}

// Store persists sites in hatamoto_preview_sites.
type Store struct {
	db  *database.DB
	now func() time.Time
}

// New builds the store.
func New(db *database.DB) *Store { return &Store{db: db, now: time.Now} }

func hash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

const columns = `id, name, token_tail, created_by, created_by_name, created_at, expires_at,
	revoked_at, first_opened_at, COALESCE(password_hash, ''), include_drafts, opens, branch_id, allow_comments`

type scanner interface{ Scan(dest ...any) error }

func scan(row scanner) (*Site, error) {
	var x Site
	if err := row.Scan(&x.ID, &x.Name, &x.TokenTail, &x.CreatedBy, &x.CreatedByName, &x.CreatedAt,
		&x.ExpiresAt, &x.RevokedAt, &x.FirstOpenedAt, &x.passwordHash, &x.IncludeDrafts, &x.Opens, &x.BranchID, &x.AllowComments); err != nil {
		return nil, err
	}
	x.HasPassword = x.passwordHash != ""
	return &x, nil
}

func (s *Store) state(x *Site) State {
	if x.RevokedAt != nil || !x.ExpiresAt.After(s.now().UTC()) {
		return Ended
	}
	return Active
}

// Create issues a site and returns the token, which is not recoverable
// afterwards.
func (s *Store) Create(ctx context.Context, in CreateInput) (string, *Site, error) {
	name := strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > maxName {
		return "", nil, ErrName
	}
	ok := false
	for _, d := range Lifetimes {
		ok = ok || d == in.TTL
	}
	if !ok {
		return "", nil, ErrTTL
	}
	var pw *string
	if in.Password != "" {
		h, err := auth.HashPasswordContext(ctx, in.Password)
		if err != nil {
			return "", nil, fmt.Errorf("previewsite: hash password: %w", err)
		}
		pw = &h
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("previewsite: random token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now().UTC()
	x := &Site{
		ID: uuid.New(), Name: name, TokenTail: token[len(token)-tailLen:],
		CreatedBy: in.CreatedBy, CreatedByName: in.CreatedByName,
		CreatedAt: now, ExpiresAt: now.Add(in.TTL),
		HasPassword: pw != nil, IncludeDrafts: in.IncludeDrafts, BranchID: in.BranchID,
		AllowComments: true, // the column default
	}
	if pw != nil {
		x.passwordHash = *pw
	}
	// Every creator locks the same row before counting. A separate statement
	// after the lock sees the previous creator's committed insert at READ COMMITTED.
	tx, err := s.db.Pool().BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return "", nil, fmt.Errorf("previewsite: begin create: %w", err)
	}
	defer tx.Rollback(ctx)
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT singleton FROM hatamoto_preview_site_limits WHERE singleton FOR UPDATE`).Scan(&locked); err != nil {
		return "", nil, fmt.Errorf("previewsite: lock create: %w", err)
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM hatamoto_preview_sites WHERE revoked_at IS NULL AND expires_at > $1`, now).Scan(&n); err != nil {
		return "", nil, fmt.Errorf("previewsite: count create: %w", err)
	}
	if n >= MaxActive {
		return "", nil, ErrTooMany
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO hatamoto_preview_sites
		       (id, name, token_hash, token_tail, created_by, created_by_name, created_at,
		        expires_at, password_hash, include_drafts, branch_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		x.ID, x.Name, hash(token), x.TokenTail, x.CreatedBy, x.CreatedByName, x.CreatedAt,
		x.ExpiresAt, pw, x.IncludeDrafts, x.BranchID)
	if err != nil {
		return "", nil, fmt.Errorf("previewsite: create: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return "", nil, fmt.Errorf("previewsite: commit create: %w", err)
	}
	return token, x, nil
}

func (s *Store) lookup(ctx context.Context, where string, arg any) (*Site, State, error) {
	x, err := scan(s.db.Pool().QueryRow(ctx,
		`SELECT `+columns+` FROM hatamoto_preview_sites WHERE `+where, arg))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, Unknown, nil
	}
	if err != nil {
		return nil, Unknown, fmt.Errorf("previewsite: lookup: %w", err)
	}
	return x, s.state(x), nil
}

// Resolve finds a site by its token. A revoked or expired site is returned
// with state Ended; a missing one with Unknown.
func (s *Store) Resolve(ctx context.Context, token string) (*Site, State, error) {
	return s.lookup(ctx, `token_hash = $1`, hash(token))
}

// Get finds a site by id, with the same states as Resolve.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (*Site, State, error) {
	return s.lookup(ctx, `id = $1`, id)
}

// List returns the live sites, newest first.
func (s *Store) List(ctx context.Context) ([]Site, error) {
	rows, err := s.db.Pool().Query(ctx, `
		SELECT `+columns+` FROM hatamoto_preview_sites
		 WHERE revoked_at IS NULL AND expires_at > $1
		 ORDER BY created_at DESC`, s.now().UTC())
	if err != nil {
		return nil, fmt.Errorf("previewsite: list: %w", err)
	}
	defer rows.Close()
	var out []Site
	for rows.Next() {
		x, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("previewsite: scan: %w", err)
		}
		out = append(out, *x)
	}
	return out, rows.Err()
}

// CountActive counts the live sites.
func (s *Store) CountActive(ctx context.Context) (int, error) {
	var n int
	err := s.db.Pool().QueryRow(ctx, `
		SELECT count(*) FROM hatamoto_preview_sites
		 WHERE revoked_at IS NULL AND expires_at > $1`, s.now().UTC()).Scan(&n)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("previewsite: count: %w", err)
	}
	return n, nil
}

// Revoke ends a site at once. It reports whether a live site was revoked.
func (s *Store) Revoke(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := s.db.Pool().Exec(ctx, `
		UPDATE hatamoto_preview_sites SET revoked_at = $2
		 WHERE id = $1 AND revoked_at IS NULL`, id, s.now().UTC())
	if err != nil {
		return false, fmt.Errorf("previewsite: revoke: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// RecordOpen counts one open of a live site and reports whether it was the
// first. One statement decides, so concurrent first opens yield one true.
func (s *Store) RecordOpen(ctx context.Context, id uuid.UUID) (bool, error) {
	var first bool
	err := s.db.Pool().QueryRow(ctx, `
		UPDATE hatamoto_preview_sites
		   SET opens = opens + 1, first_opened_at = COALESCE(first_opened_at, $2)
		 WHERE id = $1 AND revoked_at IS NULL AND expires_at > $2
		RETURNING first_opened_at = $2`, id, s.now().UTC()).Scan(&first)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("previewsite: record open: %w", err)
	}
	return first, nil
}

// Sweep deletes sites that ended more than Grace ago and returns how many.
func (s *Store) Sweep(ctx context.Context) (int64, error) {
	cutoff := s.now().UTC().Add(-Grace)
	tag, err := s.db.Pool().Exec(ctx, `
		DELETE FROM hatamoto_preview_sites
		 WHERE expires_at < $1 OR revoked_at < $1`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("previewsite: sweep: %w", err)
	}
	return tag.RowsAffected(), nil
}

// CheckPassword reports whether pw opens the site; a site without a password
// accepts any input.
func (x *Site) CheckPassword(ctx context.Context, pw string) bool {
	if x.passwordHash == "" {
		return true
	}
	ok, err := auth.VerifyPasswordContext(ctx, pw, x.passwordHash)
	return err == nil && ok
}

// AllowPasswordAttempt atomically counts at most ten attempts per link in a
// fifteen-minute window. Counters live on the link row and disappear with it.
func (s *Store) AllowPasswordAttempt(ctx context.Context, token string) (bool, error) {
	now := s.now().UTC()
	tag, err := s.db.Pool().Exec(ctx, `
		UPDATE hatamoto_preview_sites
		   SET password_attempts = CASE WHEN password_window_start IS NULL OR password_window_start <= $2 THEN 1 ELSE password_attempts + 1 END,
		       password_window_start = CASE WHEN password_window_start IS NULL OR password_window_start <= $2 THEN $3 ELSE password_window_start END
		 WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > $3
		   AND (password_window_start IS NULL OR password_window_start <= $2 OR password_attempts < 10)`,
		hash(token), now.Add(-15*time.Minute), now)
	if err != nil {
		return false, fmt.Errorf("previewsite: password attempt: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}
