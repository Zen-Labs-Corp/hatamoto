package admin

import (
	"context"
	"errors"
	"net/http"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/media"
)

// canEntity reports whether the signed-in user may perform act on e.
func (a *Admin) canEntity(ctx context.Context, act authz.Action, e *entity.Entity) bool {
	return a.canObj(ctx, act, e.AuthzObject())
}

// canMedia reports whether the signed-in user may perform act on m.
func (a *Admin) canMedia(ctx context.Context, act authz.Action, m *media.Media) bool {
	return a.canObj(ctx, act, m.AuthzObject())
}

// refuseNotAllowed answers the standard 403 (the error page, or the fetch JSON with the refusal sentence) when err
// is entity.ErrNotAllowed, and reports whether it did.
func (a *Admin) refuseNotAllowed(w http.ResponseWriter, r *http.Request, err error) bool {
	if !errors.Is(err, entity.ErrNotAllowed) {
		return false
	}
	l := a.requestLocalizer(r)
	msg := notAllowedSentence(l, err)
	if a.fetchError(w, r, http.StatusForbidden, msg) {
		return true
	}
	a.Error(w, r, http.StatusForbidden, l.T(msgErrNotAllowed), msg)
	return true
}

// Refusal clauses of entity.NotAllowedError, one per action. entity's own
// Error() wording stays for logs and the API.
var (
	msgEntitiesNotAllowedPublish   = i18n.AM("admin.entities.not_allowed_publish", "you cannot publish this entry: an editor or reviewer can publish it")
	msgEntitiesNotAllowedUpdate    = i18n.AM("admin.entities.not_allowed_update", "you cannot change this entry: authors edit their own content")
	msgEntitiesNotAllowedCreate    = i18n.AM("admin.entities.not_allowed_create", "you cannot create entries")
	msgEntitiesNotAllowedDelete    = i18n.AM("admin.entities.not_allowed_delete", "you cannot delete this entry")
	msgEntitiesNotAllowedUnpublish = i18n.AM("admin.entities.not_allowed_unpublish", "you cannot unpublish this entry")
	msgEntitiesNotAllowedRestore   = i18n.AM("admin.entities.not_allowed_restore", "you cannot restore versions of this entry")
	msgEntitiesNotAllowedReview    = i18n.AM("admin.entities.not_allowed_review", "you cannot send this entry for review")
	msgEntitiesNotAllowedOther     = i18n.AM("admin.entities.not_allowed_other", "you cannot make this change")
)

// notAllowedText is the refusal clause of na's action in l's language, without
// a full stop.
func notAllowedText(l i18n.Localizer, na *entity.NotAllowedError) string {
	switch na.Action {
	case authz.ActionEntityPublish:
		return l.T(msgEntitiesNotAllowedPublish)
	case authz.ActionEntityUpdate:
		return l.T(msgEntitiesNotAllowedUpdate)
	case authz.ActionEntityCreate:
		return l.T(msgEntitiesNotAllowedCreate)
	case authz.ActionEntityDelete:
		return l.T(msgEntitiesNotAllowedDelete)
	case authz.ActionEntityUnpublish:
		return l.T(msgEntitiesNotAllowedUnpublish)
	case authz.ActionEntityVersionRestore:
		return l.T(msgEntitiesNotAllowedRestore)
	case authz.ActionEntityReviewRequest:
		return l.T(msgEntitiesNotAllowedReview)
	}
	return l.T(msgEntitiesNotAllowedOther)
}

// notAllowedSentence is the refusal of err as a sentence: the pack's wording
// for a *NotAllowedError, else err's own text.
func notAllowedSentence(l i18n.Localizer, err error) string {
	var na *entity.NotAllowedError
	if errors.As(err, &na) {
		return sentence(notAllowedText(l, na))
	}
	return sentence(err.Error())
}
