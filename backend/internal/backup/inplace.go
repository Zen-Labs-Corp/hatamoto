package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// maxIdentLen is the longest name PostgreSQL keeps for a database.
const maxIdentLen = 63

// inplaceConn is the part of a pgx connection InPlace uses; tests replace it.
type inplaceConn interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Close(ctx context.Context) error
}

// InPlace replaces a running site's database and media with a backup: the live database and media dirs
// are renamed aside, a fresh database is created under the old name, and Restore fills it. PutBack and
// Finish are idempotent so a restarted supervisor can repeat them.
type InPlace struct {
	// AdminURL is the superuser DSN (HATAMOTO_RESTORE_ADMIN_URL); any database of the cluster.
	AdminURL string
	// DatabaseURL is the direct app URL; its database name is the one replaced.
	DatabaseURL string
	// MediaDir, PrivateDir and SecretsDir are the site's directories; the first two are moved aside.
	MediaDir, PrivateDir, SecretsDir string
	// Data is the data dir (backup ids resolve there) and Version the running hatamoto version.
	Data, Version string
	// ObjectMedia is true when media lives in object storage; an in-place restore refuses that.
	ObjectMedia bool
	// Exec runs the external tools (nil runs them for real); Trust gives the key IDs of this binary; Log
	// receives progress.
	Exec  ExecFunc
	Trust func() (TrustIDs, error)
	Log   *slog.Logger

	// connect replaces the pgx connection in tests; nil connects with pgx.
	connect func(ctx context.Context, url string) (inplaceConn, error)
}

// dbName is the database the app URL points at.
func (p InPlace) dbName() (string, error) {
	u, err := url.Parse(p.DatabaseURL)
	if err != nil {
		return "", errors.New("the database URL is not a valid URL")
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" {
		return "", errors.New("the database URL names no database")
	}
	return name, nil
}

// ErrLeftover means a previous restore's set-aside copy is still there. Prepare refuses before it moves
// anything, so the caller must not put back: that would replace the live site with the older copy.
var ErrLeftover = errors.New("a previous restore left a set-aside copy")

// asideDB is the name the live database is kept under during a restore.
func (p InPlace) asideDB() string {
	name, _ := p.dbName()
	return name + "_pre_restore"
}

// asideDir is the name the live directory d is kept under during a restore.
func (p InPlace) asideDir(d string) string { return d + ".pre-restore" }

// dirs lists the directories that are moved aside.
func (p InPlace) dirs() []string {
	var out []string
	for _, d := range []string{p.MediaDir, p.PrivateDir} {
		if d != "" {
			out = append(out, d)
		}
	}
	return out
}

// adminURLFor is AdminURL pointed at database name. Errors never carry the URL.
func (p InPlace) adminURLFor(name string) (string, error) {
	u, err := url.Parse(p.AdminURL)
	if err != nil || u.Host == "" && u.Scheme == "" {
		return "", errors.New("the admin URL is not a valid URL")
	}
	u.Path = "/" + name
	u.RawPath = ""
	return u.String(), nil
}

// open connects as the admin role to database name.
func (p InPlace) open(ctx context.Context, name string) (inplaceConn, error) {
	dsn, err := p.adminURLFor(name)
	if err != nil {
		return nil, err
	}
	if p.connect != nil {
		return p.connect(ctx, dsn)
	}
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		// The pgx error text can echo connection parameters; name the host only.
		return nil, fmt.Errorf("cannot connect to database %q on %s", name, p.adminHost())
	}
	return c, nil
}

// adminHost is the host of AdminURL, the only part of it that is logged.
func (p InPlace) adminHost() string {
	u, err := url.Parse(p.AdminURL)
	if err != nil {
		return "the cluster"
	}
	return u.Hostname()
}

func (p InPlace) log() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.Default()
}

// dbExists says whether the cluster has a database called name.
func dbExists(ctx context.Context, c inplaceConn, name string) (bool, error) {
	var ok bool
	err := c.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&ok)
	return ok, err
}

// terminate ends every other session on the named databases.
func terminate(ctx context.Context, c inplaceConn, names ...string) error {
	_, err := c.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = ANY($1) AND pid <> pg_backend_pid()`, names)
	return err
}

// siteRoles lists the cluster roles database name owns through its role admin:
// the plugin roles in hatamoto_admin.plugin_roles and, when withAdmin is set, the admin role.
func (p InPlace) siteRoles(ctx context.Context, name string, withAdmin bool) ([]string, error) {
	c, err := p.open(ctx, name)
	if err != nil {
		return nil, err
	}
	defer c.Close(ctx)
	var has bool
	if err := c.QueryRow(ctx, `SELECT to_regclass('hatamoto_admin.instance') IS NOT NULL AND to_regclass('hatamoto_admin.plugin_roles') IS NOT NULL`).Scan(&has); err != nil {
		return nil, fmt.Errorf("read roles of %s: %w", name, err)
	}
	if !has {
		return nil, nil
	}
	var roles []string
	err = c.QueryRow(ctx, `SELECT coalesce(array_agg(role ORDER BY role), '{}') FROM (
		SELECT 'hatamoto_role_admin_' || left(id, 8) AS role FROM hatamoto_admin.instance WHERE $1
		UNION SELECT role FROM hatamoto_admin.plugin_roles) s`, withAdmin).Scan(&roles)
	if err != nil {
		return nil, fmt.Errorf("read roles of %s: %w", name, err)
	}
	return roles, nil
}

// Prepare moves the live site aside and leaves an empty database under its name, and returns the cluster roles
// the site owns, which the restore adopts. It drops nothing.
func (p InPlace) Prepare(ctx context.Context) (adopt []string, err error) {
	if p.ObjectMedia {
		return nil, errors.New("an in-place restore is not available when media is in object storage")
	}
	name, err := p.dbName()
	if err != nil {
		return nil, err
	}
	aside := p.asideDB()
	if len(aside) > maxIdentLen {
		return nil, fmt.Errorf("database name %q is too long to keep a %s copy (limit %d characters)", name, "_pre_restore", maxIdentLen)
	}
	for _, d := range p.dirs() {
		if _, err := os.Lstat(p.asideDir(d)); err == nil {
			return nil, fmt.Errorf("%w: %s; remove it once the live site is confirmed good", ErrLeftover, p.asideDir(d))
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	c, err := p.open(ctx, "postgres")
	if err != nil {
		return nil, err
	}
	defer c.Close(ctx)
	if left, err := dbExists(ctx, c, aside); err != nil {
		return nil, fmt.Errorf("check for a previous restore: %w", err)
	} else if left {
		return nil, fmt.Errorf("%w: database %s; remove it once the live site is confirmed good", ErrLeftover, aside)
	}
	var owner, encoding, collate, ctype string
	err = c.QueryRow(ctx, `SELECT pg_get_userbyid(datdba), pg_encoding_to_char(encoding), datcollate, datctype FROM pg_database WHERE datname = $1`, name).
		Scan(&owner, &encoding, &collate, &ctype)
	if err != nil {
		return nil, fmt.Errorf("read database %s: %w", name, err)
	}
	if adopt, err = p.siteRoles(ctx, name, true); err != nil {
		return nil, err
	}
	p.log().Info("in-place restore: moving the site aside", "database", name, "aside", aside, "host", p.adminHost())
	if err := terminate(ctx, c, name); err != nil {
		return nil, fmt.Errorf("end sessions on %s: %w", name, err)
	}
	if _, err := c.Exec(ctx, "ALTER DATABASE "+pgx.Identifier{name}.Sanitize()+" RENAME TO "+pgx.Identifier{aside}.Sanitize()); err != nil {
		return nil, fmt.Errorf("rename database %s: %w", name, err)
	}
	create := "CREATE DATABASE " + pgx.Identifier{name}.Sanitize() + " OWNER " + pgx.Identifier{owner}.Sanitize() +
		" TEMPLATE template0 ENCODING " + sqlLiteral(encoding) + " LC_COLLATE " + sqlLiteral(collate) + " LC_CTYPE " + sqlLiteral(ctype)
	if _, err := c.Exec(ctx, create); err != nil {
		return nil, p.undo(ctx, fmt.Errorf("create database %s: %w", name, err))
	}
	for _, d := range p.dirs() {
		if err := os.Rename(d, p.asideDir(d)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, p.undo(ctx, fmt.Errorf("move %s aside: %w", d, err))
		}
	}
	return adopt, nil
}

// undo puts the site back after a Prepare that stopped half way and returns cause with any put-back error.
func (p InPlace) undo(ctx context.Context, cause error) error {
	if err := p.PutBack(ctx); err != nil {
		return errors.Join(cause, fmt.Errorf("put back: %w", err))
	}
	return cause
}

// Run prepares the site and restores archive into the fresh database and the emptied directories. When it
// fails the live site is still aside: the caller decides between PutBack and a retry.
func (p InPlace) Run(ctx context.Context, archive string) (*RestorePlan, error) {
	name, err := p.dbName()
	if err != nil {
		return nil, err
	}
	adminURL, err := p.adminURLFor(name)
	if err != nil {
		return nil, err
	}
	adopt, err := p.Prepare(ctx)
	if err != nil {
		return nil, err
	}
	return Restore(ctx, RestoreOptions{
		Data: p.Data, MediaDir: p.MediaDir, PrivateDir: p.PrivateDir, SecretsDir: p.SecretsDir,
		DatabaseURL: p.DatabaseURL, Version: p.Version, Run: p.Exec, Trust: p.Trust, Log: p.Log,
		AdoptRoles: adopt,
	}, RestoreRequest{Source: archive, AdminURL: adminURL})
}

// PutBack drops the restored database and brings the aside one and the aside directories back. With
// nothing aside it does nothing.
func (p InPlace) PutBack(ctx context.Context) error {
	name, err := p.dbName()
	if err != nil {
		return err
	}
	aside := p.asideDB()
	c, err := p.open(ctx, "postgres")
	if err != nil {
		return err
	}
	defer c.Close(ctx)
	has, err := dbExists(ctx, c, aside)
	if err != nil {
		return fmt.Errorf("check for %s: %w", aside, err)
	}
	if has {
		if err := terminate(ctx, c, name, aside); err != nil {
			return fmt.Errorf("end sessions: %w", err)
		}
		if _, err := c.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)"); err != nil {
			return fmt.Errorf("drop database %s: %w", name, err)
		}
		if _, err := c.Exec(ctx, "ALTER DATABASE "+pgx.Identifier{aside}.Sanitize()+" RENAME TO "+pgx.Identifier{name}.Sanitize()); err != nil {
			return fmt.Errorf("rename database %s back: %w", aside, err)
		}
		p.log().Info("in-place restore: database put back", "database", name, "host", p.adminHost())
	}
	for _, d := range p.dirs() {
		if _, err := os.Lstat(p.asideDir(d)); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := os.RemoveAll(d); err != nil {
			return fmt.Errorf("remove %s: %w", d, err)
		}
		if err := os.Rename(p.asideDir(d), d); err != nil {
			return fmt.Errorf("put %s back: %w", d, err)
		}
	}
	return nil
}

// Finish deletes what Prepare set aside: the old database, its directories and the plugin roles only it used.
func (p InPlace) Finish(ctx context.Context) error {
	name, err := p.dbName()
	if err != nil {
		return err
	}
	aside := p.asideDB()
	c, err := p.open(ctx, "postgres")
	if err != nil {
		return err
	}
	defer c.Close(ctx)
	has, err := dbExists(ctx, c, aside)
	if err != nil {
		return fmt.Errorf("check for %s: %w", aside, err)
	}
	var stale []string
	if has {
		old, err := p.siteRoles(ctx, aside, false)
		if err != nil {
			return err
		}
		kept, err := p.siteRoles(ctx, name, false)
		if err != nil {
			return err
		}
		for _, r := range old {
			if !slices.Contains(kept, r) && rolePattern.MatchString(r) && strings.HasPrefix(r, "hm_p_") {
				stale = append(stale, r)
			}
		}
		if err := terminate(ctx, c, aside); err != nil {
			return fmt.Errorf("end sessions on %s: %w", aside, err)
		}
		if _, err := c.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{aside}.Sanitize()+" WITH (FORCE)"); err != nil {
			return fmt.Errorf("drop database %s: %w", aside, err)
		}
	}
	for _, d := range p.dirs() {
		if err := os.RemoveAll(p.asideDir(d)); err != nil {
			return fmt.Errorf("remove %s: %w", p.asideDir(d), err)
		}
	}
	for _, r := range stale {
		if _, err := c.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize()); err != nil {
			return fmt.Errorf("drop role %s: %w", r, err)
		}
	}
	return nil
}
