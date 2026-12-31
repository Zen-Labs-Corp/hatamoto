package admin

import "hatamoto.dev/core/internal/i18n"

// History text used only by the history page and the top bar's "View site on a
// date" popover templates: no Go carrier here, the templates read these ids
// through tr. The blank declarations keep the catalog extractor seeing them.
var (
	_ = i18n.AM("admin.history.intro", "Every published change to the site, newest first. Open the site as it was at any of them.")
	_ = i18n.AM("admin.history.newest", "Newest")
	_ = i18n.AM("admin.history.older", "Older")
	_ = i18n.AM("admin.history.starts_on", "History starts on {date}. Earlier changes were not recorded.")
	_ = i18n.AM("admin.history.view_on_date", "View site on a date")
	_ = i18n.AM("admin.history.view_on_date_title", "View the public site as it was on")
	_ = i18n.AM("admin.history.date", "Date")
	_ = i18n.AM("admin.history.time", "Time")
	_ = i18n.AM("admin.history.times_in", "Times are in {zone}. Leave empty for the end of the day.")
	_ = i18n.AM("admin.history.open_new_tab", "Open in new tab")
)

// The restore confirm page (history/restore).
var (
	msgRestoreTitle          = i18n.AM("admin.history.restore_title", "Restore this state")
	msgRestoreBadTarget      = i18n.AM("admin.history.restore_bad_target", "That state cannot be restored. Open it again from History.")
	msgRestoreFailed         = i18n.AM("admin.history.restore_failed", "The restore could not be prepared or written.")
	msgRestoreDone           = i18n.AM("admin.history.restore_done", "Earlier state restored. The change is in History and can be undone there.")
	msgRestoreStale          = i18n.AM("admin.history.restore_stale", "Something changed while you were looking at this page. Nothing was restored. Check the changes below and confirm again.")
	msgRestoreUnconfirmed    = i18n.AM("admin.history.restore_unconfirmed", "Someone else edited a part since. Tick the box under each one you want to overwrite. Nothing was restored.")
	msgRestoreRefused        = i18n.AM("admin.history.restore_refused", "This state can no longer be restored. Nothing was changed.")
	msgRestoreInvalidValue   = i18n.AM("admin.history.restore_invalid_value", "A restored setting does not pass the theme's current rules. Nothing was restored.")
	msgRestoreEditedSince    = i18n.AM("admin.history.restore_edited_since", "Edited since by {name} on {when}")
	msgRestoreBlockedGone    = i18n.AM("admin.history.restore_blocked_gone", "This no longer exists, so there is nothing to restore it onto.")
	msgRestoreBlockedTooOld  = i18n.AM("admin.history.restore_blocked_too_old", "This state is older than the history that is kept.")
	msgRestoreBlockedTheme   = i18n.AM("admin.history.restore_blocked_theme", "These settings belong to a theme that is not the active one.")
	msgRestoreBlockedBuiltin = i18n.AM("admin.history.restore_blocked_builtin", "This content type is built in and cannot be restored.")
	msgRestoreBlockedInvalid = i18n.AM("admin.history.restore_blocked_invalid", "This state no longer passes the current rules.")
)

var (
	_ = i18n.AM("admin.history.restore_intro", "{noun} as it was on {when}. Check what would change, then restore.")
	_ = i18n.AM("admin.history.restore_nothing", "It already matches that state. There is nothing to restore.")
	_ = i18n.AM("admin.history.restore_col_field", "Field")
	_ = i18n.AM("admin.history.restore_col_now", "Now")
	_ = i18n.AM("admin.history.restore_col_restored", "Restored")
	_ = i18n.AM("admin.history.restore_col_change", "Change")
	_ = i18n.AM("admin.history.restore_diff_caption", "Changes to {label}")
	_ = i18n.AM("admin.history.restore_removed_head", "Fields that would disappear from the form")
	_ = i18n.AM("admin.history.restore_changed_head", "Other changes to the fields")
	_ = i18n.AM("admin.history.restore_left_out_head", "Left out")
	_ = i18n.AM("admin.history.restore_not_restored_head", "Not restored")
	_ = i18n.AM("admin.history.restore_invalid_head", "Why it does not pass")
	_ = i18n.AM("admin.history.restore_confirm_overwrite", "Overwrite their edit")
	_ = i18n.AM("admin.history.restore_submit", "Restore this state")
	_ = i18n.AM("admin.history.restore_back", "Back to History")
	_ = i18n.AM("admin.history.restore_same", "Already the same")
	_ = i18n.AM("admin.history.restore_note", "The restore is recorded as a new change. Nothing is deleted from History.")
)
