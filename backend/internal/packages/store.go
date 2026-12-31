package packages

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/refindex"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Source says where an installed package came from.
type Source string

// The sources of a package row.
const (
	SourceRegistry Source = "registry"
	SourceUpload   Source = "upload"
	SourceURL      Source = "url"
	SourceDev      Source = "dev"
)

// Row is one installed package as stored, without its archive bytes.
type Row struct {
	Kind        Kind
	Name        string
	Version     string
	Manifest    jsontext.Value
	SHA256      string
	SignerKeyID string // "" for an unsigned package
	// Developer marks a package installed from the developer index.
	Developer bool
	// DeveloperKey is the base64 public key that signed a developer package;
	// it lets the row be verified at boot without the index.
	DeveloperKey string
	// DisabledReason is why a revocation switched the package off; "" if none.
	DisabledReason string
	Source         Source
	Enabled        bool
	// State is StateInstalled, or StateUninstalling for a removal that has
	// started and can be retried (the package is not loaded).
	State       string
	Size        int
	InstalledAt time.Time
	UpdatedAt   time.Time
}

// Signed reports whether the package carried a signature when it was installed.
func (r Row) Signed() bool { return r.SignerKeyID != "" }

// Package row states.
const (
	StateInstalled    = "installed"
	StateUninstalling = "uninstalling"
)

// Config is the owner's package policy and the active theme.
type Config struct {
	// AllowUnsigned lets unsigned packages be installed (the owner's explicit,
	// warned opt-in). It is already the effective value: false once
	// AllowUnsignedUntil has passed.
	AllowUnsigned bool
	// AllowUnsignedUntil is when a timed opt-in ends; nil is "until turned off".
	AllowUnsignedUntil *time.Time
	// AllowDeveloper lets packages from the developer index be installed and
	// updated. It never affects a package that is already installed.
	AllowDeveloper bool
	// ActiveTheme is the installed theme in use; "" is the built-in default.
	ActiveTheme string
	// ServerEnvironment is the ENVIRONMENT of the server that last booted on
	// this database ("" before the first boot). The CLI reads it so that
	// "production" is the server's decision, not whatever the shell exports.
	ServerEnvironment string
}

// ErrNotFound is returned for a package that is not installed.
var ErrNotFound = errors.New("package not installed")

// Store keeps packages in hatamoto_packages.
type Store struct{ pool *pgxpool.Pool }

// NewStore returns a store over pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// execer is a pool or a transaction.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Put installs or replaces (update) the package of the same kind and name. An
// update keeps the stored enabled flag; a new package is stored with enabled.
func (s *Store) Put(ctx context.Context, p *Package, src Source, enabled bool) error {
	return s.put(ctx, s.pool, p, src, enabled, "")
}

// put stores the package; developerKey is the base64 public key of a developer
// package ("" for any other). An install or update clears a stored
// disabled reason: the new release is checked afresh.
func (s *Store) put(ctx context.Context, db execer, p *Package, src Source, enabled bool, developerKey string) error {
	sum := p.SHA256()
	var sig []byte
	var signer *string
	if p.Signature != nil {
		sig, _ = base64.StdEncoding.DecodeString(p.Signature.Signature)
		signer = &p.Signature.Signer
	}
	_, err := db.Exec(ctx, `
		INSERT INTO hatamoto_packages (kind, name, version, manifest, data, sha256, signature, signer_key_id, source, enabled, developer, developer_key)
		VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (kind, name) DO UPDATE SET
		    version = EXCLUDED.version, manifest = EXCLUDED.manifest, data = EXCLUDED.data,
		    sha256 = EXCLUDED.sha256, signature = EXCLUDED.signature, signer_key_id = EXCLUDED.signer_key_id,
		    source = EXCLUDED.source, developer = EXCLUDED.developer, developer_key = EXCLUDED.developer_key,
		    disabled_reason = NULL, updated_at = now()`,
		string(p.Kind), p.Name, p.Version, []byte(p.Manifest), p.Data(), hex.EncodeToString(sum[:]), sig, signer, string(src), enabled,
		developerKey != "", nilIfEmpty(developerKey))
	if err != nil {
		return fmt.Errorf("packages: store %s %q: %w", p.Kind, p.Name, err)
	}
	return nil
}

const rowColumns = `kind, name, version, manifest, sha256, COALESCE(signer_key_id, ''), source, enabled, state, developer, COALESCE(developer_key, ''), COALESCE(disabled_reason, ''), octet_length(data), installed_at, updated_at`

func scanRow(rows pgx.Row) (Row, error) {
	var r Row
	var kind, src string
	var manifest []byte
	err := rows.Scan(&kind, &r.Name, &r.Version, &manifest, &r.SHA256, &r.SignerKeyID, &src, &r.Enabled, &r.State, &r.Developer, &r.DeveloperKey, &r.DisabledReason, &r.Size, &r.InstalledAt, &r.UpdatedAt)
	r.Kind, r.Source, r.Manifest = Kind(kind), Source(src), manifest
	return r, err
}

// HasDeveloper reports whether any package was installed from the developer index.
func (s *Store) HasDeveloper(ctx context.Context) (bool, error) {
	var has bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hatamoto_packages WHERE developer)`).Scan(&has)
	return has, err
}

// List returns every installed package, plugins first, by name.
func (s *Store) List(ctx context.Context) ([]Row, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+rowColumns+` FROM hatamoto_packages ORDER BY kind DESC, name`)
	if err != nil {
		return nil, fmt.Errorf("packages: list: %w", err)
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Get returns one package row.
func (s *Store) Get(ctx context.Context, kind Kind, name string) (Row, error) {
	r, err := scanRow(s.pool.QueryRow(ctx, `SELECT `+rowColumns+` FROM hatamoto_packages WHERE kind = $1 AND name = $2`, string(kind), name))
	if errors.Is(err, pgx.ErrNoRows) {
		return Row{}, ErrNotFound
	}
	if err != nil {
		err = &readError{err}
	}
	return r, err
}

// readError marks a failed database read, as opposed to an archive that was
// read and refused: the first may pass on a retry, the second never does.
type readError struct{ err error }

func (e *readError) Error() string { return e.err.Error() }
func (e *readError) Unwrap() error { return e.err }

// Load reads the archive of an installed package and parses it again (the
// bytes are trusted: they were verified on the way in, but parsing keeps one
// code path).
func (s *Store) Load(ctx context.Context, kind Kind, name string) (*Package, Row, error) {
	var data []byte
	row, err := s.Get(ctx, kind, name)
	if err != nil {
		return nil, row, err
	}
	if err := s.pool.QueryRow(ctx, `SELECT data FROM hatamoto_packages WHERE kind = $1 AND name = $2`, string(kind), name).Scan(&data); err != nil {
		return nil, row, &readError{err}
	}
	p, err := Parse(data, DefaultLimits)
	return p, row, err
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// SetEnabled flips a plugin's enabled flag. Enabling clears a stored disabled
// reason (the caller has checked the package is no longer revoked).
func (s *Store) SetEnabled(ctx context.Context, kind Kind, name string, on bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE hatamoto_packages SET enabled = $3, disabled_reason = CASE WHEN $3 THEN NULL ELSE disabled_reason END, updated_at = now() WHERE kind = $1 AND name = $2`, string(kind), name, on)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// DisableWithReason switches a package off and stores why. The archive and
// the package's data are kept.
func (s *Store) DisableWithReason(ctx context.Context, kind Kind, name, reason string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE hatamoto_packages SET enabled = false, disabled_reason = $3, updated_at = now() WHERE kind = $1 AND name = $2`, string(kind), name, reason)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes the package row (and a theme's settings). It touches nothing else.
func (s *Store) Delete(ctx context.Context, kind Kind, name string) error {
	return database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM hatamoto_packages WHERE kind = $1 AND name = $2`, string(kind), name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if kind == KindTheme {
			if _, err := tx.Exec(ctx, `UPDATE hatamoto_package_config SET active_theme = NULL, updated_at = now() WHERE active_theme = $1`, name); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `DELETE FROM hatamoto_theme_settings WHERE theme = $1`, name); err != nil {
				return err
			}
			return refindex.DeleteUserTx(ctx, tx, refindex.KindThemeSetting, name)
		}
		return nil
	})
}

// Config reads the package policy.
func (s *Store) Config(ctx context.Context) (Config, error) {
	var c Config
	var active *string
	var env *string
	err := s.pool.QueryRow(ctx, `SELECT (allow_unsigned AND (allow_unsigned_until IS NULL OR allow_unsigned_until > now())), allow_unsigned_until, allow_developer, active_theme, server_environment FROM hatamoto_package_config WHERE singleton`).Scan(&c.AllowUnsigned, &c.AllowUnsignedUntil, &c.AllowDeveloper, &active, &env)
	if active != nil {
		c.ActiveTheme = *active
	}
	if env != nil {
		c.ServerEnvironment = *env
	}
	return c, err
}

// SetServerEnvironment records the booting server's ENVIRONMENT.
func (s *Store) SetServerEnvironment(ctx context.Context, env string) error {
	_, err := s.pool.Exec(ctx, `UPDATE hatamoto_package_config SET server_environment = $1 WHERE singleton`, env)
	return err
}

// AdvanceIssued records issued as the newest index time accepted from url
// unless a newer one is stored, and returns the newest now stored.
func (s *Store) AdvanceIssued(ctx context.Context, url string, issued time.Time) (time.Time, error) {
	var newest time.Time
	err := s.pool.QueryRow(ctx, `INSERT INTO hatamoto_registry_seen (url, issued_at) VALUES ($1, $2)
		ON CONFLICT (url) DO UPDATE SET issued_at = GREATEST(hatamoto_registry_seen.issued_at, EXCLUDED.issued_at)
		RETURNING issued_at`, url, issued.UTC()).Scan(&newest)
	return newest, err
}

// SetState marks a package row installed or uninstalling.
func (s *Store) SetState(ctx context.Context, kind Kind, name, state string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE hatamoto_packages SET state = $3, updated_at = now() WHERE kind = $1 AND name = $2`, string(kind), name, state)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ThemeSettingsStamp is when a theme's settings last changed (zero: never). It
// is part of the reconcile key, so every replica picks a change up.
func (s *Store) ThemeSettingsStamp(ctx context.Context, theme string) (time.Time, error) {
	var t time.Time
	err := s.pool.QueryRow(ctx, `SELECT updated_at FROM hatamoto_theme_settings WHERE theme = $1`, theme).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return t, err
}

// SetAllowUnsigned stores the unsigned-package opt-in with no end time.
func (s *Store) SetAllowUnsigned(ctx context.Context, on bool) error {
	return s.SetAllowUnsignedUntil(ctx, on, nil)
}

// SetAllowUnsignedUntil stores the unsigned-package opt-in. until ends the
// opt-in at that time (nil: until turned off) and is ignored when on is false.
func (s *Store) SetAllowUnsignedUntil(ctx context.Context, on bool, until *time.Time) error {
	if !on {
		until = nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE hatamoto_package_config SET allow_unsigned = $1, allow_unsigned_until = $2, updated_at = now() WHERE singleton`, on, until)
	return err
}

// SetAllowDeveloper stores the owner's switch for developer packages.
func (s *Store) SetAllowDeveloper(ctx context.Context, on bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE hatamoto_package_config SET allow_developer = $1, updated_at = now() WHERE singleton`, on)
	return err
}

// SetActiveTheme stores the active theme ("" selects the built-in default).
func (s *Store) SetActiveTheme(ctx context.Context, name string) error {
	var v *string
	if name != "" {
		v = &name
	}
	_, err := database.ExecAs(ctx, s.pool, `UPDATE hatamoto_package_config SET active_theme = $1, updated_at = now() WHERE singleton`, v)
	return err
}

// setActiveThemeTx stores the active theme inside tx ("" selects the built-in default).
func setActiveThemeTx(ctx context.Context, tx pgx.Tx, name string) error {
	var v *string
	if name != "" {
		v = &name
	}
	_, err := tx.Exec(ctx, `UPDATE hatamoto_package_config SET active_theme = $1, updated_at = now() WHERE singleton`, v)
	return err
}

// ThemeSettings returns a theme's stored settings object ({} when none).
func (s *Store) ThemeSettings(ctx context.Context, theme string) (jsontext.Value, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT settings FROM hatamoto_theme_settings WHERE theme = $1`, theme).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return jsontext.Value(`{}`), nil
	}
	return raw, err
}

// PutThemeSettings stores a theme's settings object.
func (s *Store) PutThemeSettings(ctx context.Context, theme string, v jsontext.Value) error {
	return database.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		return PutThemeSettingsTx(ctx, tx, theme, v)
	})
}

// PutThemeSettingsTx stores a theme's settings object inside tx and syncs the
// reference index.
func PutThemeSettingsTx(ctx context.Context, tx pgx.Tx, theme string, v jsontext.Value) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO hatamoto_theme_settings (theme, settings) VALUES ($1, $2::jsonb)
		ON CONFLICT (theme) DO UPDATE SET settings = EXCLUDED.settings, updated_at = now()`, theme, []byte(v)); err != nil {
		return err
	}
	return refindex.SyncThemeTx(ctx, tx, theme)
}
