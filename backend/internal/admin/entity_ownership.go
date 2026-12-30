package admin

import (
	"errors"
	"net/http"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/i18n"
)

// Admin text of the hand-back refusals and flashes.
var (
	msgEntitiesOwnAlreadyTracked    = i18n.AM("admin.entities.own_already_tracked", "A plugin already tracks this page.")
	msgEntitiesOwnNothingToHandBack = i18n.AM("admin.entities.own_nothing_to_hand_back", "No plugin imported this page, so there is nothing to hand back.")
	msgEntitiesOwnTrackAgain        = i18n.AM("admin.entities.own_track_again", "{plugin} will track this page again.")
	msgEntitiesOwnHandBackFail      = i18n.AM("admin.entities.own_hand_back_fail", "The page could not be handed back.")
	_                               = i18n.AM("admin.entities.own_came_from", "Came from")
	_                               = i18n.AM("admin.entities.own_last_import", "Last import")
	_                               = i18n.AM("admin.entities.own_never_title", "Things a plugin can never own")
	_                               = i18n.AM("admin.entities.own_never_body", "Site settings, link structures, the home page, menu positions, the 404 page, robots and templates. Plugins can only suggest.")
	_                               = i18n.AM("admin.entities.own_never_callout", "A prepared page whose link would clash with one of your pages, a core address or a reserved path is refused before it is staged. Your pages always win.")
)

// handleEntityHandBack gives a page a person took over back to the plugin that
// imported it. It changes no content and no site setting, so it needs no sudo.
func (a *Admin) handleEntityHandBack(w http.ResponseWriter, r *http.Request) {
	own := a.deps.Content.Ownership
	if own == nil {
		a.entityNotFound(w, r)
		return
	}
	e, _, ok := a.loadEntity(w, r)
	if !ok {
		return
	}
	back := a.adminPath + "/entities/" + e.ID.String()
	plugin, err := own.HandBack(r.Context(), e.ID)
	switch {
	case errors.Is(err, changeset.ErrNotHandedOver):
		a.flashT(w, r, "error", msgEntitiesOwnAlreadyTracked)
	case errors.Is(err, changeset.ErrNoMapping):
		a.flashT(w, r, "error", msgEntitiesOwnNothingToHandBack)
	case err != nil:
		a.serverErrorT(w, r, msgEntitiesOwnHandBackFail, err)
		return
	default:
		a.auditEntity(r, auditEntityHandBack, e.ID, e, map[string]any{"plugin": plugin})
		a.flashT(w, r, "success", msgEntitiesOwnTrackAgain, i18n.A("plugin", plugin))
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}
