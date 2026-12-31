package backup

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/core/internal/portability"
)

// dbSteps restores the database side of a backup, in the order that works:
// core dump (app role), superuser bootstrap, then each plugin (provision its
// role and schema as the app role, restore its dump as that role), then the
// grants of both. A failure names the step; Restore then rolls back what the
// run wrote.
func (r *restorer) dbSteps(ctx context.Context) error {
	return (&dbRestorer{restorer: r}).steps(ctx)
}

// dbRestorer is the database side of a restore: the restorer plus the target
// read from DatabaseURL.
type dbRestorer struct {
	*restorer
	appRole, dbName string // set by parseTarget

	// provision and ownerOf replace the pluginhost calls in tests.
	provision func(ctx context.Context, plugin string) error
	ownerOf   func(ctx context.Context, schema string) (string, error)
	// grants replaces the connection that runs the grant scripts in tests.
	grants func(ctx context.Context, scripts []grantScript) error

	pluginRoles map[string]string // plugin schema -> owner role, set by restorePlugins
}

func (x *dbRestorer) steps(ctx context.Context) error {
	if err := x.parseTarget(); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "hatamoto-restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if err := x.extractDumps(work); err != nil {
		return fmt.Errorf("extract dumps: %w", err)
	}
	ana, err := x.analyze(ctx, work)
	if err != nil {
		return fmt.Errorf("restore stopped at role check: %w", err)
	}
	x.ana = ana
	if err := x.recordSchemas(ctx); err != nil {
		return fmt.Errorf("restore stopped at target inspection: %w", err)
	}
	if err := x.restoreCore(ctx, work); err != nil {
		return fmt.Errorf("restore stopped at core database: %w", err)
	}
	if err := x.runBootstrap(ctx, work); err != nil {
		return fmt.Errorf("restore stopped at role bootstrap: %w", err)
	}
	if err := x.adoptPluginRoles(ctx); err != nil {
		return fmt.Errorf("restore stopped at role adoption: %w", err)
	}
	if err := x.pauseOffsiteSync(ctx); err != nil {
		return fmt.Errorf("restore stopped at off-site backup pause: %w", err)
	}
	if err := x.restorePlugins(ctx, work); err != nil {
		return err
	}
	if err := x.applyACLs(ctx, ana); err != nil {
		return fmt.Errorf("restore stopped at grants: %w", err)
	}
	return nil
}

// analyze reads the dumps' grants against the target cluster.
func (x *dbRestorer) analyze(ctx context.Context, work string) (*roleAnalysis, error) {
	q, closeQ, err := x.querier(ctx)
	if err != nil {
		return nil, err
	}
	defer closeQ()
	return analyzeRoles(ctx, x.restorer, q, work, x.appRole)
}

// recordSchemas notes the schemas the target database has before anything is
// written, so a rollback drops only the ones the restore created.
func (x *dbRestorer) recordSchemas(ctx context.Context) error {
	q, closeQ, err := x.querier(ctx)
	if err != nil {
		return err
	}
	defer closeQ()
	rows, err := q.Query(ctx, `SELECT nspname FROM pg_namespace WHERE nspname <> 'public' ORDER BY 1`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return err
		}
		names = append(names, s)
	}
	x.led.schemasBefore = names
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return x.recordPublic(ctx, q)
}

// recordPublic notes what schema public holds before anything is written.
func (x *dbRestorer) recordPublic(ctx context.Context, q Querier) error {
	rows, err := q.Query(ctx, publicSnapshotSQL)
	if err != nil {
		return err
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return err
		}
		got = append(got, s)
	}
	x.led.public = parsePublicState(got)
	return rows.Err()
}

// skipWarnings is the plan warning for each role whose grants are skipped.
func skipWarnings(a *roleAnalysis) []string {
	if a == nil {
		return nil
	}
	var out []string
	for _, r := range a.Skipped {
		out = append(out, fmt.Sprintf("grants to role %s are skipped (no such role here)", r))
	}
	return out
}

// grantScript is the grants of one dump, run as role (the app role when "").
type grantScript struct {
	label, role string
	stmts       []string
}

// applyACLs runs the grants the restore lists left out, after everything they
// can name exists: the core ones as the app role, each plugin's as its owner
// role. The statements come from the archive, so they run as plain SQL over a
// pgx connection (never through psql, whose backslash commands run programs),
// all in one transaction, and each is checked again first.
func (x *dbRestorer) applyACLs(ctx context.Context, a *roleAnalysis) error {
	var todo []grantScript
	add := func(sc grantScript) {
		if len(sc.stmts) > 0 {
			todo = append(todo, sc)
		}
	}
	add(grantScript{"core", "", a.Core})
	for _, name := range x.mf.Plugins {
		schema := schemaName(name)
		if role := x.pluginRoles[schema]; role != "" {
			add(grantScript{"plugin " + name, role, a.Plugin[schema]})
		}
	}
	for _, sc := range todo {
		for _, st := range sc.stmts {
			if err := checkGrantStmt(st); err != nil {
				return fmt.Errorf("%s: %w", sc.label, err)
			}
		}
	}
	if len(todo) == 0 {
		return nil
	}
	if x.grants != nil {
		return x.grants(ctx, todo)
	}
	return x.execGrants(ctx, todo)
}

func (x *dbRestorer) execGrants(ctx context.Context, scripts []grantScript) error {
	open := x.o.OpenPool
	if open == nil {
		open = func(ctx context.Context, url string) (*pgxpool.Pool, error) { return pgxpool.New(ctx, url) }
	}
	pool, err := open(ctx, x.o.DatabaseURL)
	if err != nil {
		return fmt.Errorf("cannot reach the restored database: %w", err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, sc := range scripts {
		if sc.role != "" {
			if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+quoteRole(sc.role)); err != nil {
				return fmt.Errorf("%s: %w", sc.label, err)
			}
		}
		for _, st := range sc.stmts {
			// ExecParams always uses the extended protocol, so the server
			// refuses a string holding more than one command.
			if res := tx.Conn().PgConn().ExecParams(ctx, st, nil, nil, nil, nil).Read(); res.Err != nil {
				return fmt.Errorf("%s: %w", sc.label, res.Err)
			}
		}
		if sc.role != "" {
			if _, err := tx.Exec(ctx, "RESET ROLE"); err != nil {
				return fmt.Errorf("%s: %w", sc.label, err)
			}
		}
	}
	return tx.Commit(ctx)
}

// parseTarget reads the app role and the database name from DatabaseURL. The
// restore tools get them as arguments; the password only ever goes by env.
func (x *dbRestorer) parseTarget() error {
	// pgx gives the query keys user and dbname precedence over the userinfo
	// and the path; the checks connect through pgx, so read it the same way.
	cfg, err := pgconn.ParseConfig(x.o.DatabaseURL)
	u, uerr := url.Parse(x.o.DatabaseURL)
	if uerr != nil {
		return errors.New("DATABASE_URL needs the app role as its user")
	}
	q := u.Query()
	if err != nil || (u.User.Username() == "" && !q.Has("user")) || cfg.User == "" {
		return errors.New("DATABASE_URL needs the app role as its user")
	}
	x.appRole = cfg.User
	x.dbName = cfg.Database
	// pgx falls back to $PGDATABASE; the URL itself must name the database.
	if x.dbName == "" || (strings.TrimPrefix(u.Path, "/") == "" && q.Get("dbname") == "") {
		return errors.New("DATABASE_URL names no database")
	}
	if !rolePattern.MatchString(x.appRole) {
		return fmt.Errorf("app role %q has an unusual name; restore supports lowercase letters, digits and underscores", x.appRole)
	}
	return nil
}

// extractDumps writes the core dump and the plugin dumps to dir (0600).
func (x *dbRestorer) extractDumps(dir string) error {
	want := map[string]bool{coreName: true}
	for _, name := range x.mf.Plugins {
		want[schemaName(name)+".dump"] = true
	}
	f, err := os.Open(x.src) // #nosec G304 -- operator supplied path
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || !want[h.Name] {
			continue
		}
		out, err := os.OpenFile(filepath.Join(dir, h.Name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, tr); err != nil {
			out.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
	}
}

// restoreCore loads the core dump into the empty database as the app role, in
// one transaction: a failure writes nothing. The dump's ACL and DEFAULT ACL
// entries name roles (the source's app role, others) that may not exist here,
// so they are left out of the restore list; applyACLs runs them mapped.
// pauseOffsiteSQL sets the global default privileges for the app role.
func (x *dbRestorer) restoreCore(ctx context.Context, work string) error {
	env, err := pgEnv("DATABASE_URL", x.o.DatabaseURL, true)
	if err != nil {
		return err
	}
	dump := filepath.Join(work, coreName)
	listing, err := x.run(ctx, env, "pg_restore", "-l", dump)
	if err != nil {
		return fmt.Errorf("list: %s", restoreError(listing, err))
	}
	list, err := writeTemp0600(work, "core-*.list", []byte(excludeACL(string(listing))+"\n"))
	if err != nil {
		return err
	}
	defer os.Remove(list)
	out, err := x.run(ctx, env, "pg_restore", "--no-owner", "--role="+x.appRole, "--exit-on-error", "--single-transaction",
		"-L", list, "--dbname="+x.dbName, dump)
	if err != nil {
		return errors.New(restoreError(out, err))
	}
	x.led.coreDone = true
	return nil
}

// filterDefaultACL drops the DEFAULT ACL entries (ALTER DEFAULT PRIVILEGES) from
// a pg_restore -l listing.
func filterDefaultACL(listing string) string {
	var keep []string
	for _, l := range strings.Split(listing, "\n") {
		if strings.Contains(l, " DEFAULT ACL - ") {
			continue
		}
		keep = append(keep, l)
	}
	return strings.Join(keep, "\n")
}

// pauseOffsiteSQL also sets the app role's default privileges, as the core
// migrations leave them (migrations/202610161000_plugin_isolation.sql): the
// restore skips the dump's DEFAULT ACL entries, which name the source's app
// role. The result is what a fresh install has.
//
// It switches scheduled off-site backups off on the restored
// database. A restored copy shares the original's bucket prefix, and its first
// upload would prune the original's copies; the owner turns the card on again
// after checking the prefix. It also switches static hosting to served: a
// restored copy shares the original's static target, and its first export
// would overwrite the original's published site. The owner switches static on
// again (Settings > Hosting, password confirm) after checking the target.
// Backups made before either feature have no table.
// It runs as the app role, which owns the table: an admin role that is not a
// superuser has no privilege on it.
const pauseOffsiteSQL = `DO $$ BEGIN
IF to_regclass('public.hatamoto_offsite_settings') IS NOT NULL THEN
UPDATE public.hatamoto_offsite_settings SET enabled = false;
END IF;
IF to_regclass('public.hatamoto_static_hosting_settings') IS NOT NULL THEN
UPDATE public.hatamoto_static_hosting_settings SET mode = 'served';
END IF;
END $$;
ALTER DEFAULT PRIVILEGES REVOKE ALL ON TABLES FROM PUBLIC;
ALTER DEFAULT PRIVILEGES REVOKE ALL ON SEQUENCES FROM PUBLIC;
ALTER DEFAULT PRIVILEGES REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC`

// pauseOffsiteSync runs pauseOffsiteSQL on the restored database as the app
// role. On a forced restore over a different server secret it also blanks the
// commenter emails, in the same call.
func (x *dbRestorer) pauseOffsiteSync(ctx context.Context) error {
	sql := pauseOffsiteSQL
	if x.dropEmails {
		// The backup was made under another server secret and --force was given:
		// blank the sealed emails no key here can open (see
		// portability.DropCommenterEmailsSQL). Guarded for databases without
		// comment tables.
		sql += ";\nDO $$ BEGIN IF to_regclass('public.hatamoto_commenters') IS NOT NULL THEN " + portability.DropCommenterEmailsSQL + "; END IF; END $$"
	}
	if x.o.PauseOffsite != nil {
		return x.o.PauseOffsite(ctx, sql)
	}
	open := x.o.OpenPool
	if open == nil {
		open = func(ctx context.Context, url string) (*pgxpool.Pool, error) { return pgxpool.New(ctx, url) }
	}
	pool, err := open(ctx, x.o.DatabaseURL)
	if err != nil {
		return fmt.Errorf("cannot reach the restored database: %w", err)
	}
	defer pool.Close()
	_, err = pool.Exec(ctx, sql)
	return err
}

// runBootstrap runs the embedded role-admin bootstrap as the admin role of
// AdminURL against the target database, after a guard that refuses objects the
// dump planted. It needs psql: the script uses psql
// meta-commands.
func (x *dbRestorer) runBootstrap(ctx context.Context, work string) error {
	if x.req.AdminURL == "" {
		return errors.New("no admin URL")
	}
	env, err := pgEnv("--admin-url", x.req.AdminURL, true)
	if err != nil {
		return err
	}
	env = append(withoutVar(env, "PGDATABASE"), "PGDATABASE="+x.dbName)
	x.led.bootstrapStarted = true
	file, err := writeTemp0600(work, "role-admin-bootstrap-*.sql", []byte(bootstrapSQL))
	if err != nil {
		return err
	}
	defer os.Remove(file)
	guard, err := writeTemp0600(work, "role-admin-guard-*.sql", []byte(bootstrapGuardSQL))
	if err != nil {
		return err
	}
	defer os.Remove(guard)
	// One session: the guard runs first and ON_ERROR_STOP ends psql on its error.
	out, err := x.run(ctx, env, "psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "-v", "app_role="+x.appRole,
		"-f", guard, "-f", file)
	if err != nil {
		return errors.New(restoreError(out, err))
	}
	return nil
}

// adoptPluginRoles registers, in the restored database, the plugin roles the
// site being replaced already owns, so that provisioning reuses them instead of
// refusing a role it did not create. It runs as the admin URL role, the same
// one that ran the bootstrap, and does nothing without AdoptRoles.
func (x *dbRestorer) adoptPluginRoles(ctx context.Context) error {
	var stmts []string
	for _, name := range x.mf.Plugins {
		role := x.pluginRole(name)
		if role == "" || !slices.Contains(x.o.AdoptRoles, role) {
			continue
		}
		if !rolePattern.MatchString(role) || !strings.HasPrefix(role, "hm_p_") || !strings.HasSuffix(role, "_"+name) {
			return fmt.Errorf("role %q is not a plugin role of %q", role, name)
		}
		stmts = append(stmts, "INSERT INTO hatamoto_admin.plugin_roles (role, db_id, plugin) VALUES ("+
			sqlLiteral(role)+", hatamoto_admin.db_id(), "+sqlLiteral(name)+") ON CONFLICT DO NOTHING")
	}
	if len(stmts) == 0 {
		return nil
	}
	env, err := pgEnv("--admin-url", x.req.AdminURL, true)
	if err != nil {
		return err
	}
	env = append(withoutVar(env, "PGDATABASE"), "PGDATABASE="+x.dbName)
	for _, stmt := range stmts {
		out, err := x.run(ctx, env, "psql", "-X", "-q", "-v", "ON_ERROR_STOP=1", "-c", stmt)
		if err != nil {
			return errors.New(restoreError(out, err))
		}
	}
	return nil
}

func withoutVar(env []string, name string) []string {
	var out []string
	for _, e := range env {
		if !strings.HasPrefix(e, name+"=") {
			out = append(out, e)
		}
	}
	return out
}

// restorePlugins provisions each plugin's role and schema, then loads its dump
// as that role. Provisioning creates the schema, so the dump's own CREATE
// SCHEMA (which the plugin role may not run) is left out of the restore list.
func (x *dbRestorer) restorePlugins(ctx context.Context, work string) error {
	if len(x.mf.Plugins) == 0 {
		return nil
	}
	provision, ownerOf, closeFn, err := x.pluginAPI(ctx)
	if err != nil {
		return fmt.Errorf("restore stopped at plugins: %w", err)
	}
	defer closeFn()
	env, err := pgEnv("DATABASE_URL", x.o.DatabaseURL, true)
	if err != nil {
		return err
	}
	x.pluginRoles = map[string]string{}
	for _, name := range x.mf.Plugins {
		step := "plugin " + name
		schema := schemaName(name)
		x.led.plugins = append(x.led.plugins, name)
		if err := provision(ctx, name); err != nil {
			return fmt.Errorf("restore stopped at %s: provision: %w", step, err)
		}
		role, err := ownerOf(ctx, schema)
		if err != nil {
			return fmt.Errorf("restore stopped at %s: %w", step, err)
		}
		if !rolePattern.MatchString(role) {
			return fmt.Errorf("restore stopped at %s: schema %s has no usable owner role (%q)", step, schema, role)
		}
		x.pluginRoles[schema] = role
		dump := filepath.Join(work, schema+".dump")
		listing, err := x.run(ctx, env, "pg_restore", "-l", dump)
		if err != nil {
			return fmt.Errorf("restore stopped at %s: list: %s", step, restoreError(listing, err))
		}
		list, err := writeTemp0600(work, schema+"-*.list", []byte(excludeACL(filterSchemaLine(string(listing)))+"\n"))
		if err != nil {
			return err
		}
		out, err := x.run(ctx, env, "pg_restore", "--clean", "--if-exists", "--no-owner", "--role="+role, "--single-transaction",
			"-L", list, "--dbname="+x.dbName, dump)
		os.Remove(list)
		if err != nil {
			return fmt.Errorf("restore stopped at %s: %s", step, restoreError(out, err))
		}
	}
	return nil
}

// pluginAPI returns the provisioning and owner lookup, from the test hooks or
// from a pool opened on the restored database as the app role.
func (x *dbRestorer) pluginAPI(ctx context.Context) (provision func(context.Context, string) error, ownerOf func(context.Context, string) (string, error), closeFn func(), err error) {
	if x.provision != nil && x.ownerOf != nil {
		return x.provision, x.ownerOf, func() {}, nil
	}
	open := x.o.OpenPool
	if open == nil {
		open = func(ctx context.Context, url string) (*pgxpool.Pool, error) { return pgxpool.New(ctx, url) }
	}
	pool, err := open(ctx, x.o.DatabaseURL)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("cannot reach the restored database: %w", err)
	}
	pdb := pluginhost.NewPluginDB(pool, x.log)
	ownerOf = func(ctx context.Context, schema string) (string, error) {
		var role string
		err := pool.QueryRow(ctx, `SELECT pg_get_userbyid(nspowner) FROM pg_namespace WHERE nspname = $1`, schema).Scan(&role)
		if err != nil {
			return "", fmt.Errorf("owner of schema %s: %w", schema, err)
		}
		return role, nil
	}
	provision = func(ctx context.Context, plugin string) error {
		return provisionChecked(ctx, plugin, pdb.Provision, pdb.RoleError)
	}
	return provision, ownerOf, func() { pdb.Close(); pool.Close() }, nil
}

// provisionChecked provisions a plugin and then returns why its role could not
// be created, if so: Provision itself reports success for that case, and the
// restore would otherwise go on to fail with a vague "no usable owner".
func provisionChecked(ctx context.Context, plugin string, provision func(context.Context, string) error, roleError func(string) error) error {
	if err := provision(ctx, plugin); err != nil {
		return err
	}
	return roleError(plugin)
}

// filterSchemaLine drops the plugin schema's own CREATE SCHEMA entry from a
// pg_restore -l listing.
func filterSchemaLine(listing string) string {
	var keep []string
	for _, l := range strings.Split(listing, "\n") {
		if strings.Contains(l, " SCHEMA - plugin_") {
			continue
		}
		keep = append(keep, l)
	}
	return strings.Join(keep, "\n")
}

// restoreError is the first "<tool>: error:" line of a tool's output (the
// later lines repeat the failing command), else the last line.
func restoreError(out []byte, err error) string {
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		if strings.Contains(l, ": error:") || strings.HasPrefix(l, "ERROR:") || strings.Contains(l, ": ERROR:") {
			return capLine(l)
		}
	}
	return errorText(out, err)
}
