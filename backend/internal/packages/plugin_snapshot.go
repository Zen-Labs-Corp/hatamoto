package packages

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/pluginhost"
)

// DataSnapshotter copies and restores a plugin's own schema. *pluginhost.PluginDB
// satisfies it. With none, the kv rows, settings and grants are still kept and
// the schema is not.
type DataSnapshotter interface {
	// SnapshotSchema copies the plugin schema into the new schema `into`. A note
	// with a nil error means no copy was made, and says why.
	SnapshotSchema(ctx context.Context, plugin, into string) (note string, err error)
	// RestoreSchemaTx replaces the plugin schema with the copy in `from`, inside tx.
	RestoreSchemaTx(ctx context.Context, tx pgx.Tx, plugin, from string, migs []pluginhost.Migration) error
	// DropSnapshotSchema drops one snapshot schema.
	DropSnapshotSchema(ctx context.Context, plugin, schema string) error
	// SnapshotSchemas lists the snapshot schemas the plugin's role owns.
	SnapshotSchemas(ctx context.Context, plugin string) ([]string, error)
	// SnapshotExists reports whether a snapshot schema exists.
	SnapshotExists(ctx context.Context, schema string) (bool, error)
	// ResetPool closes the plugin's pooled connections.
	ResetPool(plugin string)
}

var _ DataSnapshotter = (*pluginhost.PluginDB)(nil)

// noSchemaNote is the note recorded when no schema snapshotter is attached.
const noSchemaNote = "no database access"

// snapshotPlugin records the data of the live version (liveSHA) of plugin
// before version next replaces it: kv rows, settings and grants, then the
// schema copy. reason is a Snapshot* constant, failure the load or hook error
// behind an automatic rollback. It never fails the caller: a problem is
// logged and returned as a note for the audit detail, and id is 0 when no row
// was written. A snapshot without a schema copy carries its reason in the row.
func (m *Manager) snapshotPlugin(ctx context.Context, plugin, liveSHA, next, reason, failure string) (id int64, note string) {
	err := pgx.BeginFunc(ctx, m.Pool, func(tx pgx.Tx) error {
		var err error
		id, err = insertSnapshotTx(ctx, tx, plugin, liveSHA, next, reason, failure)
		return err
	})
	if err != nil {
		m.Logger.Error("packages: plugin data snapshot not taken", "plugin", plugin, "error", err)
		return 0, err.Error()
	}
	schema := ""
	if m.Snapshots == nil {
		note = noSchemaNote
	} else {
		schema = fmt.Sprintf("%s%d", pluginhost.SnapshotSchemaPrefix, id)
		var cerr error
		note, cerr = m.Snapshots.SnapshotSchema(ctx, plugin, schema)
		if cerr != nil {
			m.Logger.Error("packages: plugin schema snapshot not taken", "plugin", plugin, "error", cerr)
			note = cerr.Error()
		}
		if note != "" {
			schema = ""
		}
	}
	if err := setSnapshotSchemaTx(ctx, m.Pool, id, schema, note); err != nil {
		m.Logger.Error("packages: plugin schema snapshot not linked", "plugin", plugin, "error", err)
	}
	return id, note
}
