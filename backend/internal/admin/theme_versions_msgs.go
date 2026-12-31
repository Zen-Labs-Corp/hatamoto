//lint:file-ignore U1000 some messages are only used by templates through tr; the vars let `i18n extract` find their ids

package admin

import "hatamoto.dev/core/internal/i18n"

// Messages of the theme Versions panel and the rollback confirm page.
var (
	msgThemeVersions         = i18n.AM("admin.theme.versions.versions", "Versions")
	msgThemeVersionsColVer   = i18n.AM("admin.theme.versions.col_version", "Version")
	msgThemeVersionsColKept  = i18n.AM("admin.theme.versions.col_kept", "Kept")
	msgThemeVersionsColSign  = i18n.AM("admin.theme.versions.col_signer", "Signer")
	msgThemeVersionsColState = i18n.AM("admin.theme.versions.col_status", "Status")
	msgThemeVersionsCurrent  = i18n.AM("admin.theme.versions.current", "Current")
	msgThemeVersionsSignedBy = i18n.AM("admin.theme.versions.signed_by", "signed by {signer}")
	msgThemeVersionsUnsigned = i18n.AM("admin.theme.versions.unsigned", "unsigned")
	msgThemeVersionsActivate = i18n.AM("admin.theme.versions.activate", "Activate…")
	msgThemeVersionsAria     = i18n.AM("admin.theme.versions.activate_aria", "Activate version {version} of {theme}")
	msgThemeVersionsRefused  = i18n.AM("admin.theme.versions.refused", "Refused: {reason}")

	msgThemeVersionsConfirmTitle = i18n.AM("admin.theme.versions.confirm_title", "Activate {theme} {version}?")
	msgThemeVersionsConfirmIntro = i18n.AM("admin.theme.versions.confirm_intro", "{theme} goes back to version {version}, kept since {date}. Version {current} stays kept: you can switch back from Versions.")

	msgThemeVersionsSettingsLegend      = i18n.AM("admin.theme.versions.settings_legend", "Theme settings")
	msgThemeVersionsSettingsKeep        = i18n.AM("admin.theme.versions.settings_keep", "Keep current theme settings")
	msgThemeVersionsSettingsKeepDesc    = i18n.AM("admin.theme.versions.settings_keep_desc", "The settings you use now stay as they are.")
	msgThemeVersionsSettingsRestore     = i18n.AM("admin.theme.versions.settings_restore", "Restore the settings {version} had")
	msgThemeVersionsSettingsRestoreDesc = i18n.AM("admin.theme.versions.settings_restore_desc", "As they were on {date}, when this version was last live.")
	msgThemeVersionsSettingsNone        = i18n.AM("admin.theme.versions.settings_none", "No settings were recorded for {version}, so your current settings are kept.")

	msgThemeVersionsMissingTitle = i18n.AM("admin.theme.versions.missing_title", "This theme cannot show some of your content as designed.")
	msgThemeVersionsMissingBody  = i18n.AM("admin.theme.versions.missing_body", "Your content uses these section types, which this version does not have. They will not appear on the pages that use them until you switch back or change the content.")

	msgThemeVersionsActivateButton = i18n.AM("admin.theme.versions.activate_button", "Activate {version}")
	msgThemeVersionsActivateAnyway = i18n.AM("admin.theme.versions.activate_anyway", "Activate anyway")
	msgThemeVersionsRefusedTitle   = i18n.AM("admin.theme.versions.refused_title", "Not activated")
	msgThemeVersionsNotFound       = i18n.AM("admin.theme.versions.not_found", "That version of the theme is not kept.")
	msgThemeVersionsDone           = i18n.AM("admin.theme.versions.done", "{theme} {version} is now live.")
	msgThemeVersionsBack           = i18n.AM("admin.theme.versions.back", "Back to themes")
	msgThemeVersionsErrorList      = i18n.AM("admin.theme.versions.error_list", "The versions could not be listed.")
	msgThemeVersionsErrorActivate  = i18n.AM("admin.theme.versions.error_activate", "The version could not be activated. Check the Themes page to see which version is live.")
)
