package history

import (
	"context"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"

	"hatamoto.dev/core/internal/database"
)

// Defaults holds, per content table, the columns whose default is a plain literal, as
// SQL text (for example 'draft'::character varying, 0, false, '{}'::jsonb). A snapshot
// written before a column existed lacks its key; the as-of relation fills it from here.
type Defaults map[string]map[string]string

// literalDefault accepts only a quoted string (doubled quotes escape) with an optional cast, a
// number, or a boolean, so the text is safe to splice into SQL. Function calls
// (now(), gen_random_uuid(), nextval(...)) and anything parenthesised are refused:
// those columns stay NULL in the past.
var literalDefault = regexp.MustCompile(`^(?:'(?:[^']|'')*'(?:::[a-z][a-z0-9_ ]*(?:\(\d+(?:,\d+)?\))?(?:\[\])?)?|-?\d+(?:\.\d+)?|true|false)$`)

var columnName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

const literalDefaultsSQL = `SELECT c.relname, a.attname, pg_catalog.pg_get_expr(d.adbin, d.adrelid)
	FROM pg_catalog.pg_attrdef d
	JOIN pg_catalog.pg_attribute a ON a.attrelid = d.adrelid AND a.attnum = d.adnum
	JOIN pg_catalog.pg_class c ON c.oid = d.adrelid
	JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
	WHERE n.nspname = 'public' AND c.relname = ANY($1) AND NOT a.attisdropped AND a.attgenerated = ''`

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// LiteralDefaults reads the literal column defaults of the tables Relation answers for.
func (s *Store) LiteralDefaults(ctx context.Context) (Defaults, error) {
	conn, err := s.db.GetConn(database.WithSuperadmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("history defaults: %w", err)
	}
	defer conn.Release()
	return literalDefaults(ctx, conn, Tables())
}

func literalDefaults(ctx context.Context, q queryer, tables []string) (Defaults, error) {
	rows, err := q.Query(ctx, literalDefaultsSQL, tables)
	if err != nil {
		return nil, fmt.Errorf("history defaults: %w", err)
	}
	defer rows.Close()
	out := Defaults{}
	for rows.Next() {
		var rel, col, expr string
		if err := rows.Scan(&rel, &col, &expr); err != nil {
			return nil, fmt.Errorf("history defaults: %w", err)
		}
		if !columnName.MatchString(col) || !literalDefault.MatchString(expr) {
			continue
		}
		if out[rel] == nil {
			out[rel] = map[string]string{}
		}
		out[rel][col] = expr
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("history defaults: %w", err)
	}
	return out, nil
}
