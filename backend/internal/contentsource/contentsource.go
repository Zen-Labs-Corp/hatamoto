// Package contentsource is the content state a public render reads. No source on the
// context means live: today's tables. A source replaces content tables, statement by
// statement, with relations of its own (today: as of a past time).
package contentsource

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Source is one request's content state.
type Source interface {
	// At is the instant the source shows (UTC); ok is false for a source that is not a point in time.
	At() (t time.Time, ok bool)
	// ReadOnly reports that writes are refused while rendering from this source.
	ReadOnly() bool
	// Relation is the SQL standing in for a content table, "" to leave the table live.
	Relation(table string) string
	// Tables lists the tables Relation answers for (Shadow scans for these).
	Tables() []string
	// Memo returns the value built for key under this source; a failed build is not kept.
	Memo(key string, build func() (any, error)) (any, error)
}

type ctxKey struct{}

// With returns ctx carrying s.
func With(ctx context.Context, s Source) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// From returns the source on ctx, nil when live.
func From(ctx context.Context) Source {
	s, _ := ctx.Value(ctxKey{}).(Source)
	return s
}

// Without returns ctx reading live again.
func Without(ctx context.Context) context.Context {
	if From(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, nil)
}

// ReadOnly reports that ctx carries a source that refuses writes.
func ReadOnly(ctx context.Context) bool {
	s := From(ctx)
	return s != nil && s.ReadOnly()
}

// Shadow rewrites a read statement so the content tables it names read the source's
// relations: WITH <t> AS (<rel>), ... merged into a leading WITH / WITH RECURSIVE.
// Without a source it returns sql unchanged.
func Shadow(ctx context.Context, sql string) string {
	s := From(ctx)
	if s == nil {
		return sql
	}
	return shadow(s, sql)
}

var warnWrite sync.Once

func shadow(s Source, sql string) string {
	var named []string
	for _, t := range s.Tables() {
		if mentions(sql, t) {
			named = append(named, t)
		}
	}
	if len(named) == 0 {
		return sql
	}
	body := skipBlankAndComments(sql)
	if isWrite(body) {
		warnWrite.Do(func() { slog.Warn("contentsource: write statement is not shadowed") })
		return sql
	}
	var ctes []string
	for _, t := range named {
		if rel := s.Relation(t); rel != "" {
			ctes = append(ctes, t+" AS ("+rel+")")
		}
	}
	if len(ctes) == 0 {
		return sql
	}
	ours := strings.Join(ctes, ", ")
	if rest, ok := cutKeyword(body, "WITH"); ok {
		if after, ok := cutKeyword(rest, "RECURSIVE"); ok {
			return "WITH RECURSIVE " + ours + ", " + after
		}
		return "WITH " + ours + ", " + rest
	}
	return "WITH " + ours + " " + body
}

// cutKeyword returns s without a leading keyword and the whitespace or comments after it.
// The keyword must be followed by whitespace or a comment.
func cutKeyword(s, kw string) (string, bool) {
	if !hasPrefixFold(s, kw) {
		return "", false
	}
	rest := s[len(kw):]
	after := skipBlankAndComments(rest)
	if len(after) == len(rest) {
		return "", false
	}
	return after, true
}

// skipBlankAndComments drops leading whitespace, "-- line" and "/* block */" comments.
func skipBlankAndComments(s string) string {
	for {
		t := strings.TrimLeft(s, " \t\r\n\f\v")
		switch {
		case strings.HasPrefix(t, "--"):
			i := strings.IndexByte(t, '\n')
			if i < 0 {
				return ""
			}
			t = t[i+1:]
		case strings.HasPrefix(t, "/*"):
			i := strings.Index(t[2:], "*/")
			if i < 0 {
				return t
			}
			t = t[i+4:]
		}
		if len(t) == len(s) {
			return t
		}
		s = t
	}
}

func isWrite(body string) bool {
	for _, kw := range [...]string{"INSERT", "UPDATE", "DELETE", "MERGE"} {
		if hasPrefixFold(body, kw) {
			return true
		}
	}
	return false
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// mentions reports whether name appears in sql as a whole, unqualified identifier.
func mentions(sql, name string) bool {
	for from := 0; ; {
		i := strings.Index(sql[from:], name)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(name)
		if (i == 0 || !identByte(sql[i-1])) && (end == len(sql) || !identByte(sql[end])) {
			return true
		}
		from = i + 1
	}
}

func identByte(b byte) bool {
	return b == '_' || b == '.' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
