//lint:file-ignore U1000 some messages are only used by templates through tr; the vars let `i18n extract` find their ids

package admin

import "hatamoto.dev/core/internal/i18n"

// Messages of the plugin Versions panel, the rollback confirm page and the
// automatic rollback notice.
var (
	msgPluginVersions         = i18n.AM("admin.plugin.versions.versions", "Versions")
	msgPluginVersionsColVer   = i18n.AM("admin.plugin.versions.col_version", "Version")
	msgPluginVersionsColKept  = i18n.AM("admin.plugin.versions.col_kept", "Kept")
	msgPluginVersionsColSign  = i18n.AM("admin.plugin.versions.col_signer", "Signer")
	msgPluginVersionsColSnap  = i18n.AM("admin.plugin.versions.col_snapshot", "Data snapshot")
	msgPluginVersionsColState = i18n.AM("admin.plugin.versions.col_status", "Status")
	msgPluginVersionsCurrent  = i18n.AM("admin.plugin.versions.current", "Current")
	msgPluginVersionsSnapNone = i18n.AM("admin.plugin.versions.snapshot_none", "None")
	msgPluginVersionsSnapAt   = i18n.AM("admin.plugin.versions.snapshot_at", "{date}")
	msgPluginVersionsRollback = i18n.AM("admin.plugin.versions.rollback", "Roll back…")
	msgPluginVersionsAria     = i18n.AM("admin.plugin.versions.rollback_aria", "Roll back {plugin} to v{version}")
	msgPluginVersionsRefused  = i18n.AM("admin.plugin.versions.refused", "Cannot roll back: {reason}")

	msgPluginVersionsTitle    = i18n.AM("admin.plugin.versions.title", "Roll back {plugin} to v{version}")
	msgPluginVersionsRestores = i18n.AM("admin.plugin.versions.restores", "Restores v{version} and the plugin's data as it was before the update (snapshot of {age}).")
	msgPluginVersionsDropped  = i18n.AM("admin.plugin.versions.dropped", "Data written since then is dropped; a copy is kept so this can be undone.")
	msgPluginVersionsGrants   = i18n.AM("admin.plugin.versions.grants", "Permissions go back to: {list}.")

	msgPluginVersionsNoSnapTitle   = i18n.AM("admin.plugin.versions.no_snapshot_title", "No data snapshot for this version")
	msgPluginVersionsNoSnapBody    = i18n.AM("admin.plugin.versions.no_snapshot_body", "The plugin's data stays on the newer version's schema. The older version may not read it.")
	msgPluginVersionsNoSnapNote    = i18n.AM("admin.plugin.versions.no_snapshot_note", "The copy of the plugin's tables was not made: {note}.")
	msgPluginVersionsNoSnapConfirm = i18n.AM("admin.plugin.versions.no_snapshot_confirm", "I understand the data is not restored")
	msgPluginVersionsNoSnapNeeded  = i18n.AM("admin.plugin.versions.no_snapshot_required", "Tick the box to roll back without a data snapshot.")

	msgPluginVersionsSubmit = i18n.AM("admin.plugin.versions.submit", "Roll back to v{version}")
	msgPluginVersionsCancel = i18n.AM("admin.plugin.versions.cancel", "Cancel")
	msgPluginVersionsDone   = i18n.AM("admin.plugin.versions.done", "Rolled back {plugin} to v{version}.")

	msgPluginVersionsAutoNotice  = i18n.AM("admin.plugin.versions.auto_notice", "{plugin} v{from} failed to load. Rolled back to v{to}.")
	msgPluginVersionsAutoCalls   = i18n.AM("admin.plugin.versions.auto_notice_calls", "{plugin} v{from} failed {n} calls after the update. Rolled back to v{to}.")
	msgPluginVersionsAutoRefused = i18n.AM("admin.plugin.versions.auto_refused", "{plugin} v{from} failed to load and could not be rolled back: {reason}.")

	msgPluginVersionsRefusedTitle  = i18n.AM("admin.plugin.versions.refused_title", "Not rolled back")
	msgPluginVersionsNotFound      = i18n.AM("admin.plugin.versions.not_found", "That version of the plugin is not kept.")
	msgPluginVersionsBack          = i18n.AM("admin.plugin.versions.back", "Back to plugins")
	msgPluginVersionsErrorCheck    = i18n.AM("admin.plugin.versions.error_check", "The rollback could not be prepared.")
	msgPluginVersionsErrorRollback = i18n.AM("admin.plugin.versions.error_rollback", "The plugin could not be rolled back. Check the Plugins page to see which version is live.")
)
