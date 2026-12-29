package packages

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/internal/auditlog"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/logutil"
)

// Actor is who made a change: a signed-in admin user, the CLI, or an API key
// over the REST API.
type Actor struct {
	ID    uuid.UUID // uuid.Nil for the CLI; the key's creator for an API key
	Email string    // "cli" for the CLI; "api-key:<name>" for an API key
	Name  string    // display name; empty for the CLI and keys
	// Kind is the audit actor kind (audit.KindAPIKey, ...); "" derives it from ID and Email.
	Kind                     string
	KeyID                    string // API key uuid; "" when none
	Via                      string // "api" for REST; recorded as detail["via"] when set
	IP, UserAgent, RequestID string
}

// event builds the audit row of a package change made by a (pure, no I/O).
func (a Actor) event(action, target string, detail map[string]any) audit.Event {
	if detail == nil {
		detail = map[string]any{}
	}
	if a.Name != "" {
		detail["by"] = a.Name
	}
	if a.Via != "" {
		detail["via"] = a.Via
	}
	var actorID string
	if a.ID != uuid.Nil {
		actorID = a.ID.String()
	}
	kind := a.Kind
	if kind == "" {
		kind = auditlog.KindFor(actorID, a.Email)
	}
	return audit.Event{
		ActorID: actorID, Actor: a.Email, ActorKind: kind, KeyID: a.KeyID,
		Action: action, Target: target, Detail: detail,
		IP: a.IP, UserAgent: a.UserAgent, RequestID: a.RequestID,
	}
}

type actorKey struct{}

// WithActor returns ctx carrying who is making package changes; the audit log
// records it. Without one the actor is "unknown".
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

func actorFrom(ctx context.Context) Actor {
	if a, ok := ctx.Value(actorKey{}).(Actor); ok {
		return a
	}
	return Actor{Email: "unknown"}
}

// Audit writes one row of hatamoto_admin_audit (and a log line) for a change
// to packages: install, update, uninstall, activate, grants, the unsigned
// opt-in. The detail never holds a secret.
func (m *Manager) Audit(ctx context.Context, action, target string, detail map[string]any) {
	ev := actorFrom(ctx).event(action, target, detail)
	raw, _ := jsonx.Marshal(ev.Detail)
	// The recorder's write outlives a cancelled request: the change already happened.
	if err := (auditlog.Recorder{Pool: m.Pool}).Record(ctx, nil, ev); err != nil {
		m.Logger.Error("packages: audit write failed", "action", action, "error", err)
	}
	logAudit(m.Logger, action, ev.Actor, target, string(raw))
}

// logAudit writes the audit log line. Every value can carry request input, so
// each goes through logutil.Line to keep a newline from forging a log entry.
func logAudit(l *slog.Logger, action, actor, target, detail string) {
	l.Info("admin audit", "action", logutil.Line(action), "actor", logutil.Line(actor),
		"target", logutil.Line(target), "detail", logutil.Line(detail))
}
