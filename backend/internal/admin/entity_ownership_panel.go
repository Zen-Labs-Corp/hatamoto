package admin

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/i18n"
)

// ownershipPanel is the "who owns this page" card of the entity editors.
type ownershipPanel struct {
	CardID      string // the card's id; the second card's is CardID + "-never"
	Title       string
	BadgeLabel  string
	BadgeKind   string // "warning" while a plugin tracks the page, "info" once it is yours
	Sentence    string
	SourceKey   string // what the plugin calls the page ("" when unknown)
	LastLabel   string // the last import, "Changeset #42, 2 Nov 2026" ("" when none)
	LastHref    string // the changeset page ("" unless the reader may open it)
	ActionURL   string // where the hand-back posts
	FormID      string // the one-button form that posts it; the button sits in the card foot
	ButtonLabel string // empty while a plugin tracks the page: there is nothing to hand back
}

// ownershipFormID is the id of the hand-back form the editors render after
// their own form, so the card's button can submit it without nesting forms.
const ownershipFormID = "hm-ownform"

// ownershipPanel builds the card for e, or nil when there is nothing to show:
// no ownership reader is wired, the entity is new, or no plugin ever imported
// it. A failed lookup hides the card rather than the editor.
func (a *Admin) ownershipPanel(r *http.Request, e *entity.Entity) *ownershipPanel {
	own := a.deps.Content.Ownership
	if own == nil || e == nil {
		return nil
	}
	o, err := own.Get(r.Context(), e.ID)
	if err != nil {
		a.logger().Error("ownership lookup failed", "entity", e.ID, "err", err)
		return nil
	}
	if o == nil || o.State == changeset.OwnershipNone {
		return nil
	}
	l := a.requestLocalizer(r)
	label := a.pluginLabel(o.Plugin)
	p := &ownershipPanel{
		CardID:    "own",
		Title:     l.T(msgEntitiesOwnTitle),
		SourceKey: o.SourceKey,
		ActionURL: a.adminPath + "/entities/" + e.ID.String() + "/origin",
		FormID:    ownershipFormID,
	}
	zone := a.siteLocation(r.Context())
	switch o.State {
	case changeset.OwnershipTracked:
		p.BadgeLabel, p.BadgeKind = l.T(msgEntitiesOwnTrackedBadge, i18n.A("plugin", label)), "warning"
		p.Sentence = l.T(msgEntitiesOwnTrackedSentence, i18n.A("plugin", label))
	default:
		p.BadgeLabel, p.BadgeKind = l.T(msgEntitiesOwnYours), "info"
		p.Sentence = l.T(msgEntitiesOwnYoursSentence, i18n.A("date", fmtDate(e.UpdatedAt.In(zone))))
		if a.can(r.Context(), authz.ActionEntityHandback) {
			p.ButtonLabel = l.T(msgEntitiesOwnHandBackButton, i18n.A("plugin", label))
		}
	}
	if o.ChangesetID > 0 {
		n := i18n.A("n", strconv.FormatInt(o.ChangesetID, 10))
		p.LastLabel = l.T(msgEntitiesOwnChangeset, n)
		if o.PublishedAt != nil {
			p.LastLabel = l.T(msgEntitiesOwnChangesetDated, n, i18n.A("date", fmtDate(o.PublishedAt.In(zone))))
		}
		// The changeset pages are the owner's.
		if a.can(r.Context(), authz.ActionPluginChangesetReview) {
			p.LastHref = a.changesetURL(o.Plugin, o.ChangesetID, "")
		}
	}
	return p
}

// Admin text of the ownership card. {n} of the changeset is an id, not a count.
var (
	msgEntitiesOwnTitle           = i18n.AM("admin.entities.own_title", "Who owns this page")
	msgEntitiesOwnTrackedBadge    = i18n.AM("admin.entities.own_tracked_badge", "Imported, tracked by {plugin}")
	msgEntitiesOwnTrackedSentence = i18n.AM("admin.entities.own_tracked_sentence", "A later run of {plugin} can update this page. Editing its text, link, parent, template or SEO makes it yours.")
	msgEntitiesOwnYours           = i18n.AM("admin.entities.own_yours", "Yours")
	msgEntitiesOwnYoursSentence   = i18n.AM("admin.entities.own_yours_sentence", "You edited this page on {date}, so imports no longer change it.")
	msgEntitiesOwnHandBackButton  = i18n.AM("admin.entities.own_hand_back_button", "Let {plugin} track this again")
	msgEntitiesOwnChangeset       = i18n.AM("admin.entities.own_changeset", "Changeset #{n}")
	msgEntitiesOwnChangesetDated  = i18n.AM("admin.entities.own_changeset_dated", "Changeset #{n}, {date}")
)

// Admin text of the sentence a save adds when it took a plugin's page over.
var (
	msgEntitiesTookOver        = i18n.AM("admin.entities.took_over", "This page is yours now, so {plugin} no longer updates it.")
	msgEntitiesTookOverUnknown = i18n.AM("admin.entities.took_over_unknown", "This page is yours now, so its plugin no longer updates it.")
)

// tookOverNote is the sentence a save adds to its flash when it took a plugin's
// page over, so the person is told that the page left the plugin's care.
func (a *Admin) tookOverNote(r *http.Request, id uuid.UUID) string {
	l := a.requestLocalizer(r)
	if own := a.deps.Content.Ownership; own != nil {
		if o, err := own.Get(r.Context(), id); err == nil && o != nil && o.Plugin != "" {
			return l.T(msgEntitiesTookOver, i18n.A("plugin", a.pluginLabel(o.Plugin)))
		}
	}
	return l.T(msgEntitiesTookOverUnknown)
}

// pluginLabel is the name people know a plugin by: the title of its first
// declared run when the plugin runtime knows it, else its machine name.
func (a *Admin) pluginLabel(name string) string {
	if pa := a.deps.Growth.Plugins; pa != nil {
		for _, pl := range pa.Plugins() {
			if pl.Name == name && len(pl.Runs) > 0 && pl.Runs[0].Title != "" {
				return pl.Runs[0].Title
			}
		}
	}
	return name
}
