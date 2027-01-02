package admin

import "hatamoto.dev/core/internal/i18n"

// Settings > Locales: the Language packs table, the install, update and
// remove pages and their replies.
var (
	msgPackUnavailable   = i18n.AM("admin.langpacks.unavailable", "Language packs is not available on this server.")
	msgPackListFailRetry = i18n.AM("admin.langpacks.list_fail_retry", "The language packs could not be read. Try again in a moment.")
	msgPackListFail      = i18n.AM("admin.langpacks.list_fail", "The language packs could not be read.")
	msgPackCaption       = i18n.AM("admin.langpacks.caption", "Installed language packs")
	msgPackColLanguage   = i18n.AM("admin.langpacks.col_language", "Language")
	msgPackColVersion    = i18n.AM("admin.langpacks.col_version", "Version")
	msgPackColSigner     = i18n.AM("admin.langpacks.col_signer", "Signed by")
	msgPackColPublic     = i18n.AM("admin.langpacks.col_public", "Public text")
	msgPackColAdmin      = i18n.AM("admin.langpacks.col_admin", "Admin text")
	msgPackEmptyTitle    = i18n.AM("admin.langpacks.empty_title", "No language packs")
	msgPackEmptyBody     = i18n.AM("admin.langpacks.empty_body", "Install a pack to show core text of your public pages in another language.")
	msgPackNotLoaded     = i18n.AM("admin.langpacks.not_loaded", "Not loaded")
	msgPackEnglishUsed   = i18n.AM("admin.langpacks.english_used", "English is used instead.")
	msgPackUnread        = i18n.AM("admin.langpacks.unread", "Could not be read just now.")
	msgPackUnsigned      = i18n.AM("admin.langpacks.unsigned", "Unsigned")
	msgPackOutdated      = i18n.AP("admin.langpacks.outdated", "{n} outdated", "one", "{n} outdated")
	msgPackInUse         = i18n.AM("admin.langpacks.in_use", "In use")
	msgPackAdminPercent  = i18n.AM("admin.langpacks.admin_percent", "{percent}% of the admin text")
	msgPackNotUsed       = i18n.AM("admin.langpacks.not_used", "Not used")
	msgPackAdminNoMatch  = i18n.AM("admin.langpacks.admin_unmatched", "None of its admin text matches this version.")
	msgPackUpdate        = i18n.AM("admin.langpacks.update", "Update")
	msgPackRemovePack    = i18n.AM("admin.langpacks.remove_pack", "Remove pack")
	msgPackRemoveWarning = i18n.AM("admin.langpacks.remove_warning", "Core text in {name} falls back to English or your own edits. Your pages are not changed.")
	msgPackNotInstalled  = i18n.AM("admin.langpacks.not_installed", "No language pack of that name is installed.")
	msgPackRemoveTitle   = i18n.AM("admin.langpacks.remove_title", "Remove the {name} language pack?")
	msgPackRemoveFail    = i18n.AM("admin.langpacks.remove_fail", "The language pack could not be removed.")
	msgPackRemoved       = i18n.AM("admin.langpacks.removed", "Language pack “{name}” removed.")
	msgPackBack          = i18n.AM("admin.langpacks.back", "Back to locales")
)
