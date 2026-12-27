package mcpoauth

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"hatamoto.dev/core/internal/database"
)

// Default caps (ADR 0020 Decisions 3 and 4).
const (
	DefaultMaxClients = 500
	DefaultMaxPending = 1000
)

// Lifetimes (ADR 0020 Decisions 4, 6 and 7).
const (
	CodeTTL      = 60 * time.Second
	AccessTTL    = time.Hour
	RefreshTTL   = 30 * 24 * time.Hour
	PendingTTL   = 10 * time.Minute
	RefreshGrace = 30 * time.Second
)

var (
	ErrNotFound     = errors.New("mcpoauth: not found")
	ErrInvalidToken = errors.New("mcpoauth: invalid token")
	ErrUserGone     = errors.New("mcpoauth: person removed or access ended")
	ErrCodeInvalid  = errors.New("mcpoauth: invalid authorization code")
	ErrCodeReused   = errors.New("mcpoauth: authorization code reused")
	ErrRefreshGrace = errors.New("mcpoauth: refresh token spent inside the grace window")
	ErrRefreshReuse = errors.New("mcpoauth: refresh token reused")
	ErrClientCap    = errors.New("mcpoauth: client limit reached")
	ErrInvalidInput = errors.New("mcpoauth: invalid input")
	ErrNotAllowed   = errors.New("mcpoauth: person may not connect MCP clients") // returned by an AllowFunc
)

// RefreshError is a refused refresh replay with the grant and person it belongs to. It unwraps to
// ErrRefreshGrace or ErrRefreshReuse, so errors.Is keeps working.
type RefreshError struct {
	GrantID, UserID uuid.UUID
	Role            string // the person's live role; set only with ErrRefreshGrace
	Err             error
}

func (e *RefreshError) Error() string { return e.Err.Error() }
func (e *RefreshError) Unwrap() error { return e.Err }

// Options tunes the store. A value <= 0 selects the default.
type Options struct{ MaxClients, MaxPending int }

// Store persists clients, pending requests, codes, grants and tokens.
// Every time comparison uses the database clock.
type Store struct {
	db        *database.DB
	opt       Options
	onRevoke  atomic.Pointer[func([]uuid.UUID)]
	onReplace atomic.Pointer[func([]uuid.UUID)]
}

// OnRevoke sets a function called after every commit that revoked grants or their tokens
// (the token endpoint drops its grace-cache entries). It must be quick and never block.
func (s *Store) OnRevoke(fn func(grantIDs []uuid.UUID)) { s.onRevoke.Store(&fn) }

// revoked tells the OnRevoke hook which grants were revoked. Call it only after the commit.
func (s *Store) revoked(ids []uuid.UUID) {
	if f := s.onRevoke.Load(); f != nil && *f != nil && len(ids) > 0 {
		(*f)(ids)
	}
}

// OnReplace sets a function called after a re-consent replaced a live grant's tokens in place
// (same grant id, old tokens revoked). The grant stays live, so the cache drops its pairs
// without blocking the grant's new ones. It must be quick and never block.
func (s *Store) OnReplace(fn func(grantIDs []uuid.UUID)) { s.onReplace.Store(&fn) }

// replaced tells the OnReplace hook which grants were replaced. Call it only after the commit.
func (s *Store) replaced(ids []uuid.UUID) {
	if f := s.onReplace.Load(); f != nil && *f != nil && len(ids) > 0 {
		(*f)(ids)
	}
}

// NewStore returns a Store on db.
func NewStore(db *database.DB, opt Options) *Store {
	if opt.MaxClients <= 0 {
		opt.MaxClients = DefaultMaxClients
	}
	if opt.MaxPending <= 0 {
		opt.MaxPending = DefaultMaxPending
	}
	return &Store{db: db, opt: opt}
}

// Person is the signed-in person behind a grant. Role is the live role, never empty.
type Person struct {
	UserID uuid.UUID
	Name   string
	Role   string
}

// AllowFunc lets the caller refuse a person before anything is issued. nil means allow.
// It runs inside the store's transaction while row locks and a pool connection are held:
// it must not touch the database. Return ErrNotAllowed to refuse.
type AllowFunc func(ctx context.Context, p Person) error

// Client is a registered public client.
type Client struct {
	ID           uuid.UUID
	Name         string
	RedirectURIs []string
	CreatedAt    time.Time
}

// Pair is a freshly issued access and refresh token.
type Pair struct {
	Access, Refresh               string
	AccessExpires, RefreshExpires time.Time
	GrantID                       uuid.UUID
	Scopes                        []string
	Person                        Person
}

// Access is a verified access token.
type Access struct {
	GrantID, ClientID uuid.UUID
	ClientName        string
	Scopes            []string
	Resource          string
	Expires           time.Time
	Person            Person
}

// GrantView is a grant as listed to its owner or an administrator.
type GrantView struct {
	ID, ClientID, UserID   uuid.UUID
	ClientName, PersonName string
	Scopes                 []string
	CreatedAt              time.Time
	LastUsedAt             *time.Time
}

// personCols selects a Person from hatamoto_users aliased u. The role is the live one:
// ” once the person's access has ended (same rule as API key creators).
const personCols = `u.id, COALESCE(NULLIF(u.name, ''), u.email),
	CASE WHEN u.access_ends_at <= now() THEN '' ELSE u.role END`

// scanPerson scans the columns of personCols.
func scanPerson(row pgx.Row, p *Person) error {
	return row.Scan(&p.UserID, &p.Name, &p.Role)
}
