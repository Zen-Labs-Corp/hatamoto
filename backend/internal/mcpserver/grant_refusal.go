package mcpserver

import (
	"context"
	"errors"

	"hatamoto.dev/core/authz"
	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/user"
)

// liveLimited reports whether a sign-in connection may not make content go live
// or come offline directly: its person may not decide reviews (ADR 0021
// decision 1). Asked as the person with the live role; an error limits.
func liveLimited(ctx context.Context, key *hmauth.APIKey) bool {
	return !personMay(ctx, key, authz.ActionEntityReviewDecide)
}

// personMay asks the role model as the person (a session subject, no scopes).
// A missing person or an authorizer error answers no.
func personMay(ctx context.Context, key *hmauth.APIKey, act authz.Action) bool {
	if key.CreatedBy == nil {
		return false
	}
	ok, err := authz.Can(ctx, authzsubject.ForSession(key.CreatedBy.String(), key.CreatorRole), act, authz.Object{})
	return err == nil && ok
}

func roleLabel(key *hmauth.APIKey) string { return user.Role(key.CreatorRole).Label() }

// grantVerbs words what an action does in a refusal.
var grantVerbs = map[authz.Action]string{
	authz.ActionEntityPublish:        "publish",
	authz.ActionEntityUnpublish:      "unpublish",
	authz.ActionEntityCreate:         "create entries",
	authz.ActionEntityUpdate:         "change this entry",
	authz.ActionEntityDelete:         "delete this entry",
	authz.ActionEntityVersionRestore: "restore versions of this entry",
	authz.ActionEntityReviewRequest:  "send this entry for review",
	authz.ActionEntityDuplicate:      "duplicate entries",
	authz.ActionEntityReorder:        "reorder entries",
	authz.ActionMediaUpload:          "upload media",
	authz.ActionMenuManage:           "change menus",
	authz.ActionRedirectManage:       "change redirects",
	authz.ActionTermManage:           "change terms",
	authz.ActionSettingsSEOWrite:     "change SEO settings",
	authz.ActionSettingsSEORead:      "read SEO settings",
	authz.ActionCommentModerate:      "moderate comments",
	authz.ActionCommentReplyAsStaff:  "reply to comments",
	authz.ActionAnalyticsRead:        "read analytics",
}

// verbOf is the verb of act, or fallback for an action outside the map
// ("use the <tool> tool" at the gate, "make this change" for entity refusals).
func verbOf(act authz.Action, fallback string) string {
	if v, ok := grantVerbs[act]; ok {
		return v
	}
	return fallback
}

// nextStep tells the person who can do what the role cannot.
func nextStep(act authz.Action) string {
	switch act {
	case authz.ActionEntityPublish:
		return "Ask an editor or reviewer to publish it."
	case authz.ActionEntityUnpublish:
		return "Ask an editor or reviewer to unpublish it."
	}
	return "Ask an editor."
}

// upperFirst upper-cases the first letter of an ASCII word.
func upperFirst(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return string(s[0]-'a'+'A') + s[1:]
}

// grantGateRefusal is the tool-gate refusal for a sign-in connection (ADR 0021
// decision 4). aerr is the gate's authorizer error, if any.
func grantGateRefusal(ctx context.Context, key *hmauth.APIKey, spec toolSpec, aerr error) error {
	label, verb := roleLabel(key), verbOf(spec.action, "use the "+spec.name+" tool")
	roleRefusal := userErr("forbidden: your role (%s) cannot %s. %s", label, verb, nextStep(spec.action))
	switch {
	case aerr != nil:
		return roleRefusal
	case !mcpoauth.AllowedScope(string(spec.scope)):
		return userErr("forbidden: connections made by signing in cannot %s. Use an API key created by an owner.", verb)
	case hmauth.OwnerOnlyScope(spec.scope) && !(&hmauth.APIKey{CreatorRole: key.CreatorRole, Scopes: []hmauth.APIKeyScope{spec.scope}}).HasScope(spec.scope):
		return userErr("forbidden: your role (%s) cannot %s. This needs an owner.", label, verb)
	case !personMay(ctx, key, spec.action) && (spec.proposeAction == "" || !personMay(ctx, key, spec.proposeAction)):
		return roleRefusal
	case !key.HasScope(spec.scope):
		return userErr("forbidden: this connection was approved as Read only. Connect again and choose Read and edit.")
	}
	return roleRefusal
}

// grantError words the entity service's refusals for a sign-in connection; any
// other error is returned unchanged for publicError.
func grantError(key *hmauth.APIKey, err error) error {
	label := roleLabel(key)
	var ll *entity.LiveLimitError
	var na *entity.NotAllowedError
	switch {
	case errors.Is(err, entity.ErrNoReviewStep):
		return userErr("forbidden: your role (%s) cannot change live content directly, and no review step holds this change. Ask an editor.", label)
	case errors.As(err, &ll):
		v := grantVerbs[ll.Action]
		return userErr("forbidden: your role (%s) cannot %s through an MCP client. %s it in the admin, or ask an editor.", label, v, upperFirst(v))
	case errors.As(err, &na):
		return userErr("forbidden: your role (%s) cannot %s. %s", label, verbOf(na.Action, "make this change"), nextStep(na.Action))
	}
	return err
}
