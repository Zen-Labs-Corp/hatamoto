package admin

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/ui"
	"hatamoto.dev/core/internal/i18n"
)

// centityFormID is the id of the form the editors render after their own
// form, so the card's select and button can post it with form= (no nesting).
const centityFormID = "hm-commentsform"

// Admin text of the entity and type editor Comments cards and their saves.
var (
	msgCommentsModeOpen        = i18n.AM("admin.comments.mode_open", "Open")
	msgCommentsModeClosed      = i18n.AM("admin.comments.mode_closed", "Closed (no new comments)")
	msgCommentsModeHidden      = i18n.AM("admin.comments.mode_hidden", "Hidden")
	msgCommentsInheritSite     = i18n.AM("admin.comments.inherit_site", "Inherit the site setting")
	msgCommentsInheritMode     = i18n.AM("admin.comments.inherit_mode", "Inherit ({mode})")
	msgCommentsModeWordOff     = i18n.AM("admin.comments.mode_word_off", "off")
	msgCommentsModeWordOpen    = i18n.AM("admin.comments.mode_word_open", "open")
	msgCommentsModeWordClosed  = i18n.AM("admin.comments.mode_word_closed", "closed")
	msgCommentsModeWordHidden  = i18n.AM("admin.comments.mode_word_hidden", "hidden")
	msgCommentsCardSummary     = i18n.AP("admin.comments.card_summary", "{n} comments ({pending} pending)", "one", "{n} comment ({pending} pending)")
	msgCommentsUnknownSetting  = i18n.AM("admin.comments.unknown_setting", "Unknown setting")
	msgCommentsChooseMode      = i18n.AM("admin.comments.choose_mode", "Choose inherit, open, closed or hidden.")
	msgCommentsSettingReadFail = i18n.AM("admin.comments.setting_read_fail", "The comment setting could not be read.")
	msgCommentsSettingSaveFail = i18n.AM("admin.comments.setting_save_fail", "The comment setting could not be saved.")
	msgCommentsSettingSaved    = i18n.AM("admin.comments.setting_saved", "Comment setting saved.")
	msgCommentsBuiltinUnavail  = i18n.AM("admin.comments.builtin_unavailable", "Comment defaults for built-in types are not available yet.")
	msgCommentsBackTypes       = i18n.AM("admin.comments.back_types", "Back to types")
)

// commentsPanel is the Comments card of the entity editors.
type commentsPanel struct {
	EntityID  string
	CardID    string // "comments"; the blog editor's is "be-comments"
	FormID    string
	Back      string // where the POST returns to
	Summary   string // "4 comments (1 pending)"; empty when there are none
	QueueHref string
	Options   []ui.Option
}

// centityModeOptions are the choices of a mode select; value "" inherits.
func centityModeOptions(l i18n.Localizer, override, inherit string) []ui.Option {
	opts := []ui.Option{
		{Value: "", Label: inherit},
		{Value: "open", Label: l.T(msgCommentsModeOpen)},
		{Value: "closed", Label: l.T(msgCommentsModeClosed)},
		{Value: "hidden", Label: l.T(msgCommentsModeHidden)},
	}
	for i := range opts {
		opts[i].Selected = opts[i].Value == override
	}
	return opts
}

// commentModeWord is the lower-case word for a resolved comment mode; unknown
// modes print as they are.
func commentModeWord(l i18n.Localizer, mode string) string {
	switch mode {
	case "off":
		return l.T(msgCommentsModeWordOff)
	case "open":
		return l.T(msgCommentsModeWordOpen)
	case "closed":
		return l.T(msgCommentsModeWordClosed)
	case "hidden":
		return l.T(msgCommentsModeWordHidden)
	}
	return mode
}

// commentsPanel builds the card for the entity, or nil when no comment service
// is wired, the site switch is off, the entity is new, or a lookup fails (a
// failed lookup hides the card, not the editor).
func (a *Admin) commentsPanel(r *http.Request, entityID string) *commentsPanel {
	svc := a.deps.Comments
	if svc == nil || entityID == "" {
		return nil
	}
	s, err := svc.Settings(r.Context())
	if err != nil || !s.Enabled {
		return nil
	}
	ec, err := svc.EntityComments(r.Context(), entityID)
	if err != nil {
		a.logger().Error("entity comments lookup failed", "entity", entityID, "err", err)
		return nil
	}
	l := a.requestLocalizer(r)
	p := &commentsPanel{
		EntityID:  entityID,
		CardID:    "comments",
		FormID:    centityFormID,
		Back:      a.adminPath + "/entities/" + entityID,
		QueueHref: a.adminPath + "/comments?entity=" + url.QueryEscape(entityID) + "&status=pending",
		Options:   centityModeOptions(l, ec.Override, l.T(msgCommentsInheritMode, i18n.A("mode", commentModeWord(l, ec.Resolved)))),
	}
	if ec.Total > 0 {
		p.Summary = l.Plural(msgCommentsCardSummary, ec.Total, i18n.A("pending", strconv.Itoa(ec.Pending)))
	}
	return p
}

// handleEntityComments saves the per-entity comment mode. It is its own POST:
// no new version, no interference with the editor's save or autosave.
func (a *Admin) handleEntityComments(w http.ResponseWriter, r *http.Request) {
	svc := a.deps.Comments
	if svc == nil {
		a.unavailableT(w, r, msgCommentsUnavailable)
		return
	}
	uid, ok := uuidParam(r, "id")
	if !ok {
		a.errorBackT(w, r, http.StatusNotFound, msgEntitiesNotFound, msgEntitiesNotFoundBody, a.adminPath+"/entities", msgEntitiesBack)
		return
	}
	id := uid.String()
	mode := r.PostFormValue("comments_mode")
	if !validCommentMode(mode) {
		a.errorT(w, r, http.StatusUnprocessableEntity, msgCommentsUnknownSetting, msgCommentsChooseMode)
		return
	}
	prev, err := svc.EntityComments(r.Context(), id)
	if errors.Is(err, ErrCommentNotFound) {
		a.errorBackT(w, r, http.StatusNotFound, msgEntitiesNotFound, msgEntitiesNotFoundBody, a.adminPath+"/entities", msgEntitiesBack)
		return
	}
	if err != nil {
		a.serverErrorT(w, r, msgCommentsSettingReadFail, err)
		return
	}
	if err := svc.SetEntityMode(r.Context(), id, mode); err != nil {
		a.serverErrorT(w, r, msgCommentsSettingSaveFail, err)
		return
	}
	a.audit(r, "comments.entity-mode", id, map[string]any{"old": prev.Override, "new": mode})
	a.flashT(w, r, "success", msgCommentsSettingSaved)
	Redirect(w, r, backTo(r, a.adminPath+"/entities", a.adminPath+"/entities/"+id))
}

// schemaCommentsPanel is the Comments card of the type editor.
type schemaCommentsPanel struct {
	SchemaID  string
	Mode      string
	Options   []ui.Option
	Builtin   bool
	Supported bool // false: the type's default cannot be saved yet (built-in types)
}

// schemaCommentsPanel builds the card, or nil when no comment service is wired,
// the site switch is off, the type is new, or a lookup fails.
func (a *Admin) schemaCommentsPanel(r *http.Request, schemaID string, builtin bool) *schemaCommentsPanel {
	svc := a.deps.Comments
	if svc == nil || schemaID == "" {
		return nil
	}
	s, err := svc.Settings(r.Context())
	if err != nil || !s.Enabled {
		return nil
	}
	mode, err := svc.SchemaMode(r.Context(), schemaID)
	if err != nil {
		a.logger().Error("schema comment mode lookup failed", "schema", schemaID, "err", err)
		return nil
	}
	l := a.requestLocalizer(r)
	return &schemaCommentsPanel{
		SchemaID:  schemaID,
		Mode:      mode,
		Options:   centityModeOptions(l, mode, l.T(msgCommentsInheritSite)),
		Builtin:   builtin,
		Supported: !builtin || svc.Supports("schema-mode-builtin"),
	}
}

// handleSchemaComments saves the comment default of one entity type. It is its
// own POST: the type form, its built-in lock and its field list are untouched.
func (a *Admin) handleSchemaComments(w http.ResponseWriter, r *http.Request) {
	if !a.requireCan(w, r, authz.ActionCommentSettingsManage) {
		return
	}
	svc := a.deps.Comments
	if svc == nil {
		a.unavailableT(w, r, msgCommentsUnavailable)
		return
	}
	uid, ok := uuidParam(r, "id")
	if !ok {
		a.errorBackT(w, r, http.StatusNotFound, msgSchemasNotFound, msgSchemasNotFoundBody, a.adminPath+"/settings/types", msgCommentsBackTypes)
		return
	}
	id := uid.String()
	back := a.adminPath + "/settings/types/" + id
	mode := r.PostFormValue("mode")
	if !validCommentMode(mode) {
		a.errorT(w, r, http.StatusUnprocessableEntity, msgCommentsUnknownSetting, msgCommentsChooseMode)
		return
	}
	prev, err := svc.SchemaMode(r.Context(), id)
	if errors.Is(err, ErrCommentNotFound) {
		a.errorBackT(w, r, http.StatusNotFound, msgSchemasNotFound, msgSchemasNotFoundBody, a.adminPath+"/settings/types", msgCommentsBackTypes)
		return
	}
	if err != nil {
		a.serverErrorT(w, r, msgCommentsSettingReadFail, err)
		return
	}
	switch err := svc.SetSchemaMode(r.Context(), id, mode); {
	case errors.Is(err, ErrCommentsUnsupported):
		a.flashT(w, r, "error", msgCommentsBuiltinUnavail)
	case errors.Is(err, ErrCommentNotFound):
		a.errorBackT(w, r, http.StatusNotFound, msgSchemasNotFound, msgSchemasNotFoundBody, a.adminPath+"/settings/types", msgCommentsBackTypes)
		return
	case err != nil:
		a.serverErrorT(w, r, msgCommentsSettingSaveFail, err)
		return
	default:
		a.audit(r, "comments.schema-mode", id, map[string]any{"old": prev, "new": mode})
		a.flashT(w, r, "success", msgCommentsSettingSaved)
	}
	Redirect(w, r, back)
}
