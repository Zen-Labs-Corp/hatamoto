package packages

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/pluginhost"
	"hatamoto.dev/sdk"
)

// ErrNoSnapshot is returned when no data snapshot is kept for the version to
// roll back to and the owner did not accept going back without one.
var ErrNoSnapshot = errors.New("no data snapshot is kept for that version")

// KeptPluginVersions is how many of a plugin's newest versions are kept, besides the live one.
const KeptPluginVersions = 3

// PluginVersion is one kept version of an installed plugin.
type PluginVersion struct {
	// Version, SHA256 and SignerKeyID identify the kept archive.
	Version, SHA256, SignerKeyID string
	// KeptAt is when the version was first kept.
	KeptAt time.Time
	// Current is set for the live row's archive.
	Current bool
	// Refused is "" or why it cannot be rolled back to (cheap checks only).
	Refused string
	// SnapshotAt is when the data snapshot of this version was taken; zero means none.
	SnapshotAt time.Time
}

// PluginRollbackCheck is what the confirm page shows for one target version.
type PluginRollbackCheck struct {
	PluginVersion
	// HasSnapshot says a data snapshot of the version can be restored.
	HasSnapshot bool
	// SchemaNote says why a snapshot holds no database copy ("no database schema", "too large").
	SchemaNote string
	// GrantsNow and GrantsThen are the permissions granted now and the ones the
	// snapshot restores; GrantsThen is nil without a snapshot (grants stay as they are).
	GrantsNow, GrantsThen []string
}

// PluginRollbackOptions chooses what a plugin rollback does without a snapshot.
type PluginRollbackOptions struct {
	// AllowNoSnapshot puts the archive back even when no data snapshot is kept:
	// the plugin's data stays as it is now.
	AllowNoSnapshot bool
}

// pluginRollback is how rollbackPluginLocked runs.
type pluginRollback struct {
	allowNoSnapshot bool
	// auto marks an automatic rollback; reason is the failure behind it.
	auto   bool
	reason string
}

// usableSnapshot returns the newest snapshot of plugin that holds the data of
// version sha. A snapshot whose schema copy is gone counts as none, and so
// does one that has no schema copy for a reason other than the plugin having
// no database schema (too large, a failed copy, no database access): its
// tables would stay at the newer version.
func (m *Manager) usableSnapshot(ctx context.Context, plugin, sha string) (SnapshotRow, bool, error) {
	snap, err := m.store.NewestSnapshot(ctx, plugin, sha)
	if errors.Is(err, ErrNotFound) {
		return snap, false, nil
	}
	if err != nil {
		return snap, false, err
	}
	if snap.SchemaName == "" && snap.SchemaNote != pluginhost.NoSchemaNote {
		return snap, false, nil
	}
	if snap.SchemaName != "" {
		if m.Snapshots == nil {
			return snap, false, nil
		}
		ok, err := m.Snapshots.SnapshotExists(ctx, snap.SchemaName)
		if err != nil || !ok {
			return snap, false, err
		}
	}
	return snap, true, nil
}

// pluginVersion converts a kept row. No archive is read.
func (m *Manager) pluginVersion(ctx context.Context, vr VersionRow, live Row, idx *Index) (PluginVersion, error) {
	tv := m.themeVersion(ctx, vr, live, idx)
	pv := PluginVersion{Version: tv.Version, SHA256: tv.SHA256, SignerKeyID: tv.SignerKeyID,
		KeptAt: tv.KeptAt, Current: tv.Current, Refused: tv.Refused}
	snap, ok, err := m.usableSnapshot(ctx, vr.Name, vr.SHA256)
	if err != nil {
		return pv, err
	}
	if ok {
		pv.SnapshotAt = snap.CreatedAt
	}
	return pv, nil
}

// PluginVersions lists the kept versions of an installed plugin, newest
// first. It returns ErrNotFound when the plugin is not installed.
func (m *Manager) PluginVersions(ctx context.Context, name string) ([]PluginVersion, error) {
	live, err := m.store.Get(ctx, KindPlugin, name)
	if err != nil {
		return nil, err
	}
	rows, err := m.store.Versions(ctx, KindPlugin, name)
	if err != nil {
		return nil, err
	}
	idx := m.developerIndexIfNeeded(ctx, live, rows)
	out := make([]PluginVersion, 0, len(rows))
	for _, vr := range rows {
		pv, err := m.pluginVersion(ctx, vr, live, idx)
		if err != nil {
			return nil, err
		}
		if pv.Current && live.DisabledReason != "" {
			pv.Refused = refusalText(FallbackRevoked, errors.New(live.DisabledReason))
		}
		out = append(out, pv)
	}
	return out, nil
}

// CheckPluginRollback describes what rolling the installed plugin back to the
// kept version sha would do. A refused version is described with Refused set,
// not as an error; ErrNotFound means the plugin or the version does not exist.
func (m *Manager) CheckPluginRollback(ctx context.Context, name, sha string) (*PluginRollbackCheck, error) {
	live, err := m.store.Get(ctx, KindPlugin, name)
	if err != nil {
		return nil, err
	}
	rows, err := m.store.Versions(ctx, KindPlugin, name)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(rows, func(r VersionRow) bool { return r.SHA256 == sha })
	if i < 0 {
		return nil, ErrNotFound
	}
	pv, err := m.pluginVersion(ctx, rows[i], live, m.developerIndexIfNeeded(ctx, live, rows[i:i+1]))
	if err != nil {
		return nil, err
	}
	c := &PluginRollbackCheck{PluginVersion: pv}
	if c.Current {
		return c, nil
	}
	p, _, err := m.rollbackTarget(ctx, live, sha)
	var refused *RollbackRefusedError
	switch {
	case errors.As(err, &refused):
		c.Refused = refusalText(refused.Fallback, refused.Err)
		return c, nil
	case err != nil:
		return nil, err
	}
	if err := m.pluginRefusals(ctx, p, true, live.Enabled); err != nil {
		c.Refused = "not allowed: " + err.Error()
		return c, nil
	}
	snap, ok, err := m.usableSnapshot(ctx, name, sha)
	if err != nil {
		return nil, err
	}
	c.HasSnapshot = ok
	c.SchemaNote = snap.SchemaNote
	if ok {
		if snap.HasGrants {
			c.GrantsThen = snap.Grants
		}
	}
	if m.Grants != nil {
		for _, g := range m.Grants.Granted(name) {
			c.GrantsNow = append(c.GrantsNow, string(g))
		}
	}
	return c, nil
}

// RollbackPlugin puts the kept version sha of an installed plugin back, with
// the data snapshot taken when that version was left. The package row, kv
// rows, settings, grants and schema change in one transaction; before it a
// copy of the current data is kept, so the rollback can be undone.
func (m *Manager) RollbackPlugin(ctx context.Context, name, sha string, o PluginRollbackOptions) error {
	live, err := m.store.Get(ctx, KindPlugin, name)
	if err != nil {
		return err
	}
	if live.State == StateUninstalling {
		return ErrUninstalling
	}
	if sha == live.SHA256 {
		return ErrVersionCurrent
	}
	p, vr, err := m.rollbackTarget(ctx, live, sha)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.disarm(name)
	// The index gate ran before the lock and must not run again here (see Rollback).
	return m.rollbackPluginLocked(ctx, live, p, vr, pluginRollback{allowNoSnapshot: o.AllowNoSnapshot})
}

// rollbackPluginLocked puts vr (parsed as p) back as the live version of the
// plugin whose row was read as live. The caller holds m.mu and has run the
// trust gates. It never calls Install, Reconcile or fetches the index.
func (m *Manager) rollbackPluginLocked(ctx context.Context, live Row, p *Package, vr VersionRow, o pluginRollback) error {
	name := live.Name
	cur, err := m.store.Get(ctx, KindPlugin, name)
	if err != nil {
		return err
	}
	if cur.SHA256 == vr.SHA256 {
		return ErrVersionCurrent
	}
	if cur.SHA256 != live.SHA256 || cur.DisabledReason != live.DisabledReason {
		if cur.DisabledReason != "" && live.DisabledReason == "" {
			return &RollbackRefusedError{Fallback: FallbackRevoked, Err: errors.New(cur.DisabledReason)}
		}
		return &RollbackRefusedError{Fallback: FallbackUntrusted, Err: errors.New("the installed version changed, try again")}
	}
	if cur.State == StateUninstalling {
		return ErrUninstalling
	}
	if err := m.pluginRefusals(ctx, p, true, cur.Enabled); err != nil {
		return err
	}
	snap, haveSnap, err := m.usableSnapshot(ctx, name, vr.SHA256)
	if err != nil {
		return err
	}
	if !haveSnap && !o.allowNoSnapshot {
		return ErrNoSnapshot
	}
	var migs []pluginhost.Migration
	restoreSchema := haveSnap && snap.SchemaName != "" && m.Snapshots != nil
	if restoreSchema {
		assets, err := pluginhost.AssetsFromFS(p.FS())
		if err != nil {
			return fmt.Errorf("packages: read migrations of %q: %w", name, err)
		}
		migs = assets.Migrations
	}
	reason := SnapshotRollback
	if o.auto {
		reason = SnapshotAutoRollback
	}
	undoID, undoNote := m.snapshotPlugin(ctx, name, cur.SHA256, vr.SHA256, reason, o.reason)
	if m.Plugins != nil {
		m.Plugins.Unload(ctx, name)
	}
	delete(m.loaded, name)
	var grants []string
	var hadGrants bool
	err = database.InTx(ctx, m.Pool, func(tx pgx.Tx) error {
		if err := m.store.put(ctx, tx, p, vr.Source, cur.Enabled, vr.DeveloperKey); err != nil {
			return err
		}
		if !haveSnap {
			return nil
		}
		var err error
		if grants, hadGrants, err = restoreDataTx(ctx, tx, snap.ID); err != nil {
			return err
		}
		if restoreSchema {
			return m.Snapshots.RestoreSchemaTx(ctx, tx, name, snap.SchemaName, migs)
		}
		return nil
	})
	if err != nil {
		// Nothing changed: reconcile loads the live row again, and the undo copy
		// of an unchanged state is dropped.
		m.reconcile(ctx)
		m.dropSnapshotIDs(ctx, name, undoID)
		return err
	}
	if m.Snapshots != nil {
		m.Snapshots.ResetPool(name)
	}
	m.applyRestoredGrants(ctx, name, grants, hadGrants, haveSnap)
	m.reconcile(ctx)
	m.prunePluginVersions(ctx, name)
	detail := map[string]any{
		"version": p.Version, "sha256": vr.SHA256, "signer": signerOf(p),
		"from_version": cur.Version, "from_sha256": cur.SHA256, "from_signer": cur.SignerKeyID,
		"snapshot": "none", "auto": o.auto,
	}
	if haveSnap {
		detail["snapshot"], detail["snapshot_at"] = "restored", snap.CreatedAt
	}
	if undoID == 0 {
		detail["undo_snapshot"] = "none: " + undoNote
	} else {
		detail["undo_snapshot"] = undoID
	}
	if o.reason != "" {
		detail["reason"] = o.reason
	}
	m.Audit(ctx, "package.rollback", "plugin:"+name, detail)
	return nil
}

// applyRestoredGrants refreshes the in-memory grants after a restore. Without
// a snapshot the stored row did not change, so nothing is needed.
func (m *Manager) applyRestoredGrants(ctx context.Context, name string, grants []string, hadGrants, restored bool) {
	if m.Grants == nil || !restored {
		return
	}
	if hadGrants {
		perms := make([]sdk.Permission, 0, len(grants))
		for _, g := range grants {
			perms = append(perms, sdk.Permission(g))
		}
		if err := m.Grants.Set(ctx, name, perms); err != nil {
			m.Logger.Error("packages: grants restored but not applied; they apply at the next restart", "plugin", name, "error", err)
		}
		return
	}
	if g, ok := m.Grants.(interface{ Load(context.Context) error }); ok {
		if err := g.Load(ctx); err != nil {
			m.Logger.Error("packages: grants not reloaded", "plugin", name, "error", err)
		}
	}
}

// dropSnapshotIDs deletes the snapshot rows with the given ids (0 is skipped)
// and drops their schemas. Problems are logged: leftovers are removed by the
// next prune.
func (m *Manager) dropSnapshotIDs(ctx context.Context, plugin string, ids ...int64) {
	var want []int64
	for _, id := range ids {
		if id != 0 {
			want = append(want, id)
		}
	}
	if len(want) == 0 {
		return
	}
	snaps, err := m.store.Snapshots(ctx, plugin)
	if err != nil {
		m.Logger.Error("packages: list snapshots", "plugin", plugin, "error", err)
		return
	}
	m.dropSnapshots(ctx, plugin, slices.DeleteFunc(snaps, func(s SnapshotRow) bool { return !slices.Contains(want, s.ID) }))
}

// dropSnapshots deletes snaps' rows and then drops their schemas.
func (m *Manager) dropSnapshots(ctx context.Context, plugin string, snaps []SnapshotRow) {
	if len(snaps) == 0 {
		return
	}
	ids := make([]int64, 0, len(snaps))
	for _, s := range snaps {
		ids = append(ids, s.ID)
	}
	if err := pgx.BeginFunc(ctx, m.Pool, func(tx pgx.Tx) error { return deleteSnapshotsTx(ctx, tx, ids) }); err != nil {
		m.Logger.Error("packages: delete snapshots", "plugin", plugin, "error", err)
		return
	}
	if m.Snapshots == nil {
		return
	}
	for _, s := range snaps {
		if s.SchemaName == "" {
			continue
		}
		if err := m.Snapshots.DropSnapshotSchema(ctx, plugin, s.SchemaName); err != nil {
			m.Logger.Error("packages: drop snapshot schema", "plugin", plugin, "schema", s.SchemaName, "error", err)
		}
	}
}

// prunePluginVersions keeps the KeptPluginVersions newest versions of plugin
// besides the live one, the newest snapshot of each kept version, and drops
// the rest, including snapshot schemas no row names. The caller holds m.mu.
func (m *Manager) prunePluginVersions(ctx context.Context, name string) {
	live, err := m.store.Get(ctx, KindPlugin, name)
	if err != nil {
		return
	}
	versions, err := m.store.Versions(ctx, KindPlugin, name)
	if err != nil {
		m.Logger.Error("packages: prune versions", "plugin", name, "error", err)
		return
	}
	keep := map[string]bool{live.SHA256: true}
	var drop []string
	for i, v := range versions {
		if i < KeptPluginVersions {
			keep[v.SHA256] = true
		} else if !keep[v.SHA256] {
			drop = append(drop, v.SHA256)
		}
	}
	drop = slices.DeleteFunc(drop, func(sha string) bool { return keep[sha] })
	if len(drop) > 0 {
		if _, err := m.Pool.Exec(ctx, `DELETE FROM hatamoto_package_versions WHERE kind = 'plugin' AND name = $1 AND sha256 = ANY($2)`, name, drop); err != nil {
			m.Logger.Error("packages: prune versions", "plugin", name, "error", err)
			return
		}
	}
	snaps, err := m.store.Snapshots(ctx, name)
	if err != nil {
		m.Logger.Error("packages: prune snapshots", "plugin", name, "error", err)
		return
	}
	newest := map[string]bool{}
	var surplus []SnapshotRow
	var named []string
	for _, s := range snaps { // newest first
		if keep[s.SHA256] && !newest[s.SHA256] {
			newest[s.SHA256] = true
			if s.SchemaName != "" {
				named = append(named, s.SchemaName)
			}
			continue
		}
		surplus = append(surplus, s)
	}
	m.dropSnapshots(ctx, name, surplus)
	if m.Snapshots == nil {
		return
	}
	schemas, err := m.Snapshots.SnapshotSchemas(ctx, name)
	if err != nil {
		m.Logger.Error("packages: list snapshot schemas", "plugin", name, "error", err)
		return
	}
	for _, s := range schemas {
		if slices.Contains(named, s) {
			continue
		}
		if err := m.Snapshots.DropSnapshotSchema(ctx, name, s); err != nil {
			m.Logger.Error("packages: drop snapshot schema", "plugin", name, "schema", s, "error", err)
		}
	}
}
