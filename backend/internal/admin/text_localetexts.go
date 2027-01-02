package admin

import "hatamoto.dev/core/internal/i18n"

// Settings > Locales > Language texts: the texts page, the catalog import page
// and their replies.
var (
	_ = i18n.AM("admin.localetexts.help_title", "Leave a text blank to show the English text")
	_ = i18n.AM("admin.localetexts.help_body", "A blank text, or one equal to the English text, resets the string to English. Keep placeholders in braces, such as {example}, as they are.")
	_ = i18n.AM("admin.localetexts.import_help_title", "Import adds and replaces texts")
	_ = i18n.AM("admin.localetexts.import_help_body", "Texts in the file replace the saved ones. Empty texts and texts equal to the English text are skipped, so to reset a string to English, clear it on the Language texts page.")
	_ = i18n.AM("admin.localetexts.catalog_file", "Catalog file")
	_ = i18n.AM("admin.localetexts.catalog_file_help", "A catalog file from {command} with the texts translated. Up to 4 MiB.")
	_ = i18n.AM("admin.localetexts.import_submit", "Import")

	msgLocaleTextsLocale           = i18n.AM("admin.localetexts.locale", "Locale")
	msgLocaleTextsImportTitle      = i18n.AM("admin.localetexts.import_title", "Import catalog file")
	msgLocaleTextsUnavailable      = i18n.AM("admin.localetexts.unavailable", "Language texts is not available on this server.")
	msgLocaleTextsLoadFail         = i18n.AM("admin.localetexts.load_fail", "The language texts could not be loaded.")
	msgLocaleTextsLocalesFail      = i18n.AM("admin.localetexts.locales_fail", "The site's locales could not be read.")
	msgLocaleTextsFormUnreadable   = i18n.AM("admin.localetexts.form_unreadable", "The form could not be read. Nothing was saved.")
	msgLocaleTextsLocaleUnknown    = i18n.AM("admin.localetexts.locale_unknown", "That locale is not configured on this site.")
	msgLocaleTextsKeyUnknown       = i18n.AM("admin.localetexts.key_unknown", "This is not a core text of this version.")
	msgLocaleTextsConflict         = i18n.AM("admin.localetexts.conflict", "This text was changed by someone else since you opened the page. Nothing was saved; reload and try again.")
	msgLocaleTextsNoChanges        = i18n.AM("admin.localetexts.no_changes", "No changes to save.")
	msgLocaleTextsSaveFail         = i18n.AM("admin.localetexts.save_fail", "The language texts could not be saved.")
	msgLocaleTextsSaved            = i18n.AM("admin.localetexts.saved", "Language texts saved.")
	msgLocaleTextsCaption          = i18n.AM("admin.localetexts.caption", "Core text for {name}")
	msgLocaleTextsColID            = i18n.AM("admin.localetexts.col_id", "ID")
	msgLocaleTextsColEnglish       = i18n.AM("admin.localetexts.col_english", "English")
	msgLocaleTextsImportUnreadable = i18n.AM("admin.localetexts.import_unreadable", "The form could not be read. Nothing was imported.")
	msgLocaleTextsFile             = i18n.AM("admin.localetexts.file", "File")
	msgLocaleTextsOneFile          = i18n.AM("admin.localetexts.one_file", "Choose one catalog file.")
	msgLocaleTextsNoFile           = i18n.AM("admin.localetexts.no_file", "Choose a catalog file.")
	msgLocaleTextsFileUnreadable   = i18n.AM("admin.localetexts.file_unreadable", "The file could not be read. Try again.")
	msgLocaleTextsFileTooLarge     = i18n.AM("admin.localetexts.file_too_large", "The file is larger than 4 MiB.")
	msgLocaleTextsFileOtherLocale  = i18n.AM("admin.localetexts.file_other_locale", "This file is for the locale {tag}. Choose that locale or change \"locale\" in the file.")
	msgLocaleTextsPluralUnused     = i18n.AM("admin.localetexts.plural_unused", "{id}: plural form {form} is not used by {name}")
	msgLocaleTextsMoreProblems     = i18n.AP("admin.localetexts.more_problems", "And {n} more problems.", "one", "And {n} more problems.")
	msgLocaleTextsImportFail       = i18n.AM("admin.localetexts.import_fail", "The language texts could not be imported.")
	msgLocaleTextsImported         = i18n.AP("admin.localetexts.imported", "Imported {n} texts for {name}.", "one", "Imported {n} text for {name}.")
	msgLocaleTextsImportSkipped    = i18n.AP("admin.localetexts.import_skipped", "{n} empty or English texts kept the saved text.", "one", "{n} empty or English text kept the saved text.")
)
