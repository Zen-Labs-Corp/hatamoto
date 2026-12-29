package mcpserver

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/logutil"
)

// nullUUID is NULL for uuid.Nil.
func nullUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// maxAuditArgs caps the stored arguments of one call, so a base64 upload or a
// long page body never lands in the audit table whole.
const maxAuditArgs = 4096

// AuditEntry is one tool call.
type AuditEntry struct {
	// KeyID is the API key; uuid.Nil for a grant. GrantID is the person's MCP
	// connection; uuid.Nil for a key. KeyName is the key's name or the person's.
	KeyID, GrantID uuid.UUID
	KeyName        string
	Tool           string
	Args           jsontext.Value
	Err            error
}

// Auditor records tool calls.
type Auditor interface {
	Record(ctx context.Context, e AuditEntry)
}

// PostgresAuditor writes hatamoto_mcp_audit and mirrors each row to the log.
type PostgresAuditor struct {
	db     *database.DB
	logger *slog.Logger
}

// NewPostgresAuditor creates the audit writer.
func NewPostgresAuditor(db *database.DB, logger *slog.Logger) *PostgresAuditor {
	return &PostgresAuditor{db: db, logger: logger}
}

// Record stores the entry; a failed insert is logged, never returned: an
// audit outage must not turn a finished write into an error for the agent.
func (a *PostgresAuditor) Record(ctx context.Context, e AuditEntry) {
	errText := ""
	if e.Err != nil {
		errText = e.Err.Error()
	}
	attrs := []any{"tool", e.Tool, "api_key_id", e.KeyID, "api_key_name", logutil.Line(e.KeyName), "ok", e.Err == nil}
	if e.GrantID != uuid.Nil {
		attrs = append(attrs, "grant_id", e.GrantID)
	}
	a.logger.Info("mcp tool call", attrs...)
	// The caller's context may end with the request; the row must not.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	conn, err := a.db.GetConn(wctx)
	if err != nil {
		a.logger.Error("mcp audit: connection", "error", err)
		return
	}
	defer conn.Release()
	if _, err := conn.Exec(wctx, `INSERT INTO hatamoto_mcp_audit (api_key_id, grant_id, api_key_name, tool, ok, error, args)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, nullUUID(e.KeyID), nullUUID(e.GrantID), e.KeyName, e.Tool, e.Err == nil, errText, []byte(e.Args)); err != nil {
		a.logger.Error("mcp audit: insert", "error", err)
	}
}

// auditArgs is the JSON of the call's input, with long strings shortened and
// the whole capped at maxAuditArgs (then replaced by a note).
func auditArgs(in any) jsontext.Value {
	raw, err := jsonx.Marshal(in)
	if err != nil {
		return jsontext.Value(`{}`)
	}
	var v any
	if jsonx.Unmarshal(raw, &v, jsonx.Stored) != nil {
		return jsontext.Value(`{}`)
	}
	raw, _ = jsonx.Marshal(shorten(v))
	if len(raw) > maxAuditArgs {
		return jsontext.Value(fmt.Sprintf(`{"truncated":true,"bytes":%d}`, len(raw)))
	}
	return raw
}

func shorten(v any) any {
	switch t := v.(type) {
	case string:
		if len(t) > 200 {
			return t[:200] + fmt.Sprintf("… (%d bytes)", len(t))
		}
		return t
	case map[string]any:
		for k, x := range t {
			t[k] = shorten(x)
		}
	case []any:
		for i, x := range t {
			t[i] = shorten(x)
		}
	}
	return v
}
