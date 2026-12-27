package database

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Execer is a connection, pool or transaction.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Beginner opens a transaction: *pgxpool.Pool, *pgxpool.Conn, *pgx.Conn.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// SetActor records id as the acting user for the rest of tx; the history
// triggers read it. Transaction-local: nothing survives on the connection.
// uuid.Nil records nothing.
func SetActor(ctx context.Context, tx Execer, id uuid.UUID) error {
	if id == uuid.Nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `SELECT pg_catalog.set_config('hatamoto.actor', $1, true)`, id.String()); err != nil {
		return fmt.Errorf("set history actor: %w", err)
	}
	return nil
}

// StampActor records the user ctx carries (WithUser) on tx; none: no-op.
func StampActor(ctx context.Context, tx Execer) error {
	id, ok := GetUserID(ctx)
	if !ok {
		return nil
	}
	return SetActor(ctx, tx, id)
}

// Begin opens a transaction on b stamped with ctx's user.
func Begin(ctx context.Context, b Beginner) (pgx.Tx, error) {
	tx, err := b.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if err := StampActor(ctx, tx); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

// InTx is pgx.BeginFunc with ctx's user stamped first.
func InTx(ctx context.Context, b Beginner, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, b, func(tx pgx.Tx) error {
		if err := StampActor(ctx, tx); err != nil {
			return err
		}
		return fn(tx)
	})
}

// ExecAs runs one write. With a user on ctx it runs in its own stamped
// transaction; without one it is a plain Exec, so background writers are unchanged.
func ExecAs(ctx context.Context, b interface {
	Beginner
	Execer
}, sql string, args ...any) (pgconn.CommandTag, error) {
	if id, ok := GetUserID(ctx); !ok || id == uuid.Nil {
		return b.Exec(ctx, sql, args...)
	}
	var tag pgconn.CommandTag
	err := InTx(ctx, b, func(tx pgx.Tx) error {
		var err error
		tag, err = tx.Exec(ctx, sql, args...)
		return err
	})
	return tag, err
}

// RowQuerier runs a query returning one row: a connection, pool or transaction.
type RowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// QueryRowAs runs one write that returns a row (INSERT/UPDATE ... RETURNING)
// and hands it to scan. With a user on ctx it runs in its own stamped
// transaction and scans inside it; without one it is a plain QueryRow.
func QueryRowAs(ctx context.Context, b interface {
	Beginner
	RowQuerier
}, scan func(pgx.Row) error, sql string, args ...any) error {
	if id, ok := GetUserID(ctx); !ok || id == uuid.Nil {
		return scan(b.QueryRow(ctx, sql, args...))
	}
	return InTx(ctx, b, func(tx pgx.Tx) error {
		return scan(tx.QueryRow(ctx, sql, args...))
	})
}
