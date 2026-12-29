package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/i18n"
)

// Repository defines the interface for user data operations.
//
// Path B PR 2b/3: List and Count no longer take a tenantID — there is only
// one tenant. The signature change forces callers off the legacy code path
// rather than silently ignoring the argument.
type Repository interface {
	Create(ctx context.Context, input *CreateUserInput, passwordHash string) (*User, error)
	GetByID(ctx context.Context, id uuid.UUID) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	ListByEmail(ctx context.Context, email string) ([]*User, error)
	Update(ctx context.Context, id uuid.UUID, input *UpdateUserInput) (*User, error)
	UpdateLastLogin(ctx context.Context, id uuid.UUID) error
	// RecordFailedLogin increments the consecutive-failure counter and, once it
	// reaches maxAttempts, sets locked_until to now()+lockFor.
	RecordFailedLogin(ctx context.Context, id uuid.UUID, maxAttempts int, lockFor time.Duration) error
	// ResetFailedLogins clears the failure counter and any lock (called on a
	// successful login).
	ResetFailedLogins(ctx context.Context, id uuid.UUID) error
	Delete(ctx context.Context, id uuid.UUID) error
	List(ctx context.Context, limit, offset int) ([]*User, error)
	Count(ctx context.Context) (int, error)
}

// PostgresRepository implements Repository using PostgreSQL.
type PostgresRepository struct {
	db *database.DB
}

// NewPostgresRepository creates a new PostgreSQL user repository.
func NewPostgresRepository(db *database.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

// Create inserts a new user into the database. Multi-tenancy was removed
// in Path B; hatamoto_users has no tenant_id column and the User model has
// no TenantID field.
func (r *PostgresRepository) Create(ctx context.Context, input *CreateUserInput, passwordHash string) (*User, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	id := uuid.New()
	now := time.Now()

	query := `
		INSERT INTO hatamoto_users (
			id, email, password_hash, role, name, access_ends_at, created_at, updated_at
		) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7, $8)
		RETURNING id, email, role, name, access_ends_at, created_at, updated_at
	`
	insert := func(q Queryer) (*User, error) {
		var u User
		err := q.QueryRow(ctx, query,
			id, input.Email, passwordHash, input.Role, input.Name, input.AccessEndsAt, now, now,
		).Scan(&u.ID, &u.Email, &u.Role, &u.Name, &u.AccessEndsAt, &u.CreatedAt, &u.UpdatedAt)
		if err != nil {
			if isPgUniqueViolation(err) {
				return nil, ErrEmailAlreadyExists
			}
			return nil, fmt.Errorf("failed to create user: %w", err)
		}
		return &u, nil
	}

	// An owner who starts with an end date needs another owner without one.
	// The check and the insert share one transaction under the owner lock.
	if input.Role != RoleOwner || input.AccessEndsAt == nil {
		return insert(conn)
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := EnsureOpenOwner(ctx, tx, uuid.Nil); err != nil {
		return nil, err
	}
	u, err := insert(tx)
	if err != nil {
		return nil, err
	}
	return u, tx.Commit(ctx)
}

// GetByID retrieves a user by ID.
func (r *PostgresRepository) GetByID(ctx context.Context, id uuid.UUID) (*User, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		SELECT id, email, COALESCE(password_hash, '') AS password_hash, role, name, avatar_url,
		       last_login_at, failed_login_attempts, locked_until,
		       access_ends_at, language, created_at, updated_at
		FROM hatamoto_users
		WHERE id = $1
	`

	var u User
	err = conn.QueryRow(ctx, query, id).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.Name,
		&u.AvatarURL, &u.LastLoginAt, &u.FailedLoginAttempts, &u.LockedUntil,
		&u.AccessEndsAt, &u.Language, &u.CreatedAt, &u.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	return &u, nil
}

// GetByEmail retrieves a user by email address.
func (r *PostgresRepository) GetByEmail(ctx context.Context, email string) (*User, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		SELECT id, email, COALESCE(password_hash, '') AS password_hash, role, name, avatar_url,
		       last_login_at, failed_login_attempts, locked_until,
		       access_ends_at, created_at, updated_at
		FROM hatamoto_users
		WHERE email = $1
	`

	var u User
	err = conn.QueryRow(ctx, query, email).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.Name,
		&u.AvatarURL, &u.LastLoginAt, &u.FailedLoginAttempts, &u.LockedUntil,
		&u.AccessEndsAt, &u.CreatedAt, &u.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user by email: %w", err)
	}

	return &u, nil
}

// ErrEmailAmbiguous means more than one user has the email once case and
// surrounding space are ignored.
var ErrEmailAmbiguous = errors.New("more than one user has this email in another case")

// GetByEmailFold finds a user by email ignoring case and surrounding space;
// two matches give ErrEmailAmbiguous.
func (r *PostgresRepository) GetByEmailFold(ctx context.Context, email string) (*User, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	rows, err := conn.Query(ctx, `
		SELECT id, email, COALESCE(password_hash, '') AS password_hash, role, name, avatar_url,
		       last_login_at, failed_login_attempts, locked_until,
		       access_ends_at, created_at, updated_at
		FROM hatamoto_users
		WHERE lower(btrim(email)) = lower(btrim($1))
		LIMIT 2
	`, email)
	if err != nil {
		return nil, fmt.Errorf("failed to get user by email: %w", err)
	}
	defer rows.Close()

	var found []*User
	for rows.Next() {
		var u User
		if err := rows.Scan(
			&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.Name,
			&u.AvatarURL, &u.LastLoginAt, &u.FailedLoginAttempts, &u.LockedUntil,
			&u.AccessEndsAt, &u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan user: %w", err)
		}
		found = append(found, &u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to get user by email: %w", err)
	}
	switch len(found) {
	case 0:
		return nil, ErrUserNotFound
	case 1:
		return found[0], nil
	}
	return nil, ErrEmailAmbiguous
}

// ListByEmail retrieves all users with the given email. Pre-Path-B this
// scanned across tenants for the multi-tenant cross-account login feature;
// post-strip the result set is at most 1 row but the API contract stays
// the same so callers (auth.Service) don't need adjusting.
func (r *PostgresRepository) ListByEmail(ctx context.Context, email string) ([]*User, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		SELECT id, email, COALESCE(password_hash, '') AS password_hash, role, name, avatar_url,
		       last_login_at, access_ends_at, created_at, updated_at
		FROM hatamoto_users
		WHERE email = $1
		ORDER BY created_at
	`

	rows, err := conn.Query(ctx, query, email)
	if err != nil {
		return nil, fmt.Errorf("failed to list users by email: %w", err)
	}
	defer rows.Close()

	var users []*User
	for rows.Next() {
		var u User
		if err := rows.Scan(
			&u.ID, &u.Email, &u.PasswordHash, &u.Role, &u.Name,
			&u.AvatarURL, &u.LastLoginAt, &u.AccessEndsAt, &u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan user: %w", err)
		}
		users = append(users, &u)
	}

	return users, rows.Err()
}

// Update modifies a user's information.
func (r *PostgresRepository) Update(ctx context.Context, id uuid.UUID, input *UpdateUserInput) (*User, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	demote := input.Role != nil && *input.Role != RoleOwner
	setsDate := input.AccessEndsAt.Set && input.AccessEndsAt.At != nil
	if !demote && !input.AccessEndsAt.Set {
		return updateUser(ctx, conn, id, input)
	}

	// Demoting an owner, or giving one an end date, must leave another owner
	// without an end date; check and update under one advisory lock so two
	// owners cannot both succeed.
	tx, err := conn.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if input.AccessEndsAt.Set {
		if err := revokeIfEnded(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	if demote {
		if err := guardLastOwner(ctx, tx, id); err != nil {
			return nil, err
		}
	} else if setsDate {
		stays := input.Role != nil
		if !stays {
			// A missing user passes; updateUser reports it.
			err := tx.QueryRow(ctx, `SELECT role = 'owner' FROM hatamoto_users WHERE id = $1`, id).Scan(&stays)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}
		if stays {
			if err := EnsureOpenOwner(ctx, tx, id); err != nil {
				return nil, err
			}
		}
	}
	u, err := updateUser(ctx, tx, id, input)
	if err != nil {
		return nil, err
	}
	return u, tx.Commit(ctx)
}

// revokeIfEnded deletes the sessions and revokes the API keys of a user whose
// access has already ended. Ended means cut off for good: the per-request
// checks refuse them, and a later date must not bring back what they held
// before, whether or not the hourly job had run yet.
func revokeIfEnded(ctx context.Context, q Queryer, id uuid.UUID) error {
	const ended = `EXISTS (SELECT 1 FROM hatamoto_users WHERE id = $1 AND access_ends_at <= NOW())`
	if _, err := q.Exec(ctx, `DELETE FROM hatamoto_sessions WHERE user_id = $1 AND kind IN ('admin','api') AND `+ended, id); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	if _, err := q.Exec(ctx, `UPDATE hatamoto_api_keys SET is_active = false, revoked_at = NOW(), updated_at = NOW()
		WHERE created_by = $1 AND revoked_at IS NULL AND `+ended, id); err != nil {
		return fmt.Errorf("revoke keys: %w", err)
	}
	return nil
}

// ownerGuardKey is the advisory-lock key serialising owner removal/demotion.
const ownerGuardKey int64 = 0x68746d5f6f776e67 // "htm_owng"

// Queryer is the subset of a connection or transaction the owner guards need.
type Queryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// guardLastOwner takes the owner lock and returns ErrLastOwner when id is the
// only owner. A missing user passes (the caller's statement reports it).
func guardLastOwner(ctx context.Context, q Queryer, id uuid.UUID) error {
	if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, ownerGuardKey); err != nil {
		return err
	}
	var isOwner bool
	var others int
	err := q.QueryRow(ctx, `SELECT
		COALESCE((SELECT role = 'owner' FROM hatamoto_users WHERE id = $1), false),
		(SELECT count(*) FROM hatamoto_users WHERE role = 'owner' AND id <> $1 AND access_ends_at IS NULL)`, id).Scan(&isOwner, &others)
	if err != nil {
		return err
	}
	if isOwner && others == 0 {
		return ErrLastOwner
	}
	return nil
}

func updateUser(ctx context.Context, conn Queryer, id uuid.UUID, input *UpdateUserInput) (*User, error) {
	query := `
		UPDATE hatamoto_users
		SET name = COALESCE($2, name),
		    avatar_url = COALESCE($3, avatar_url),
		    role = COALESCE($4, role),
		    access_ends_at = CASE WHEN $5 THEN $6 ELSE access_ends_at END,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, email, role, name, avatar_url, last_login_at, access_ends_at, created_at, updated_at
	`

	var roleStr *string
	if input.Role != nil {
		s := string(*input.Role)
		roleStr = &s
	}

	var u User
	err := conn.QueryRow(ctx, query, id, input.Name, input.AvatarURL, roleStr, input.AccessEndsAt.Set, input.AccessEndsAt.At).Scan(
		&u.ID, &u.Email, &u.Role, &u.Name,
		&u.AvatarURL, &u.LastLoginAt, &u.AccessEndsAt, &u.CreatedAt, &u.UpdatedAt,
	)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to update user: %w", err)
	}

	return &u, nil
}

// UpdateLastLogin updates the user's last login timestamp.
func (r *PostgresRepository) UpdateLastLogin(ctx context.Context, id uuid.UUID) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	query := `UPDATE hatamoto_users SET last_login_at = NOW() WHERE id = $1`
	_, err = conn.Exec(ctx, query, id)
	return err
}

// SetLanguage stores id's admin language: tag is normalized, "" clears it (NULL).
// It is a method of the Postgres repository only, not of Repository.
func (r *PostgresRepository) SetLanguage(ctx context.Context, id uuid.UUID, tag string) error {
	var val any // nil writes NULL
	if tag != "" {
		norm, ok := i18n.NormalizeLocale(tag)
		if !ok {
			return ErrInvalidLanguage
		}
		val = norm
	}
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	res, err := conn.Exec(ctx, `UPDATE hatamoto_users SET language = $2, updated_at = NOW() WHERE id = $1`, id, val)
	if err != nil {
		return fmt.Errorf("set user language: %w", err)
	}
	if res.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

// RecordFailedLogin increments the failure counter and locks the account once
// the threshold is reached, in a single statement.
func (r *PostgresRepository) RecordFailedLogin(ctx context.Context, id uuid.UUID, maxAttempts int, lockFor time.Duration) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	// lockUntil is precomputed in Go (pgx encodes time.Time, not time.Duration).
	lockUntil := time.Now().Add(lockFor)
	// If a PRIOR lock has already expired, this failure starts a fresh count of
	// 1 (and clears the stale lock) rather than immediately re-locking. Without
	// this, one failed attempt every lock-window would keep an account locked
	// forever after its first lockout.
	query := `
		UPDATE hatamoto_users
		SET failed_login_attempts = CASE
		        WHEN locked_until IS NOT NULL AND locked_until < NOW() THEN 1
		        ELSE failed_login_attempts + 1
		    END,
		    locked_until = CASE
		        WHEN locked_until IS NOT NULL AND locked_until < NOW() THEN NULL
		        WHEN failed_login_attempts + 1 >= $2 THEN $3
		        ELSE locked_until
		    END,
		    updated_at = NOW()
		WHERE id = $1`
	_, err = conn.Exec(ctx, query, id, maxAttempts, lockUntil)
	return err
}

// ResetFailedLogins clears the failure counter and unlocks the account.
func (r *PostgresRepository) ResetFailedLogins(ctx context.Context, id uuid.UUID) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	query := `UPDATE hatamoto_users SET failed_login_attempts = 0, locked_until = NULL, updated_at = NOW() WHERE id = $1`
	_, err = conn.Exec(ctx, query, id)
	return err
}

// SetPassword replaces a user's password hash and clears any login lockout.
func (r *PostgresRepository) SetPassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	tag, err := conn.Exec(ctx, `
		UPDATE hatamoto_users
		SET password_hash = $2, failed_login_attempts = 0, locked_until = NULL, updated_at = NOW()
		WHERE id = $1`, id, passwordHash)
	if err != nil {
		return fmt.Errorf("failed to set password: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

// UpdatePasswordHash swaps a stored hash for an upgraded hash of the same
// password. It does not touch lockout state or sessions. It reports false when
// the stored hash is no longer oldHash (changed meanwhile), leaving it alone.
func (r *PostgresRepository) UpdatePasswordHash(ctx context.Context, id uuid.UUID, oldHash, newHash string) (bool, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()

	tag, err := conn.Exec(ctx, `
		UPDATE hatamoto_users
		SET password_hash = $3, updated_at = NOW()
		WHERE id = $1 AND password_hash = $2`, id, oldHash, newHash)
	if err != nil {
		return false, fmt.Errorf("failed to update password hash: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// Delete removes a user from the database.
func (r *PostgresRepository) Delete(ctx context.Context, id uuid.UUID) error {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The last owner cannot be deleted (checked under the owner lock).
	if err := guardLastOwner(ctx, tx, id); err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `DELETE FROM hatamoto_users WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("failed to delete user: %w", err)
	}
	if result.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return tx.Commit(ctx)
}

// List retrieves users with pagination.
//
// Path B PR 2b/3: dropped the tenantID parameter — there's a single tenant
// so per-tenant filtering is meaningless. Callers must update their call
// sites accordingly.
func (r *PostgresRepository) List(ctx context.Context, limit, offset int) ([]*User, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	query := `
		SELECT id, email, role, name, avatar_url, last_login_at, access_ends_at, created_at, updated_at
		FROM hatamoto_users
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2
	`

	rows, err := conn.Query(ctx, query, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to list users: %w", err)
	}
	defer rows.Close()

	var users []*User
	for rows.Next() {
		var u User
		if err := rows.Scan(
			&u.ID, &u.Email, &u.Role, &u.Name,
			&u.AvatarURL, &u.LastLoginAt, &u.AccessEndsAt, &u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan user: %w", err)
		}
		users = append(users, &u)
	}

	return users, rows.Err()
}

// Count returns the total number of users.
//
// Path B PR 2b/3: dropped the tenantID parameter (see List).
func (r *PostgresRepository) Count(ctx context.Context) (int, error) {
	conn, err := r.db.GetConn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Release()

	var count int
	err = conn.QueryRow(ctx, `SELECT COUNT(*) FROM hatamoto_users`).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count users: %w", err)
	}

	return count, nil
}

// isPgUniqueViolation checks if an error is a PostgreSQL unique constraint violation.
func isPgUniqueViolation(err error) bool {
	// pgx wraps errors, so we check the error message
	return err != nil && !errors.Is(err, pgx.ErrNoRows) &&
		(fmt.Sprintf("%v", err) == "ERROR: duplicate key value violates unique constraint" ||
			containsString(err.Error(), "duplicate key") ||
			containsString(err.Error(), "23505"))
}

func containsString(s, substr string) bool {
	return strings.Contains(s, substr)
}
