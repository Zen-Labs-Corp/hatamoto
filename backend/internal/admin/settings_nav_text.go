package admin

import "hatamoto.dev/core/internal/i18n"

// The Settings and Theme areas: their sidebar, section heads, tab rows and crumbs.
// The registries (settings_nav.go) keep the English; these ids rewrite it per request.
var (
	// Settings sidebar groups.
	msgSetGroupSite       = i18n.AM("admin.settings.group_site", "Site")
	msgSetGroupPublishing = i18n.AM("admin.settings.group_publishing", "Publishing")
	msgSetGroupSystem     = i18n.AM("admin.settings.group_system", "System")
	// Settings sections (registry order) and their tabs.
	msgSetNavGeneral             = i18n.AM("admin.settings.nav_general", "General")
	msgSetNavGeneralDesc         = i18n.AM("admin.settings.nav_general_desc", "Site identity and homepage.")
	msgSetNavBranding            = i18n.AM("admin.settings.nav_branding", "Branding")
	msgSetNavBrandingDesc        = i18n.AM("admin.settings.nav_branding_desc", "Admin name, logo, accent colour and sign-in page.")
	msgSetNavLocales             = i18n.AM("admin.settings.nav_locales", "Locales")
	msgSetNavLocalesDesc         = i18n.AM("admin.settings.nav_locales_desc", "Languages, addresses, search engines and business details.")
	msgSetTabLocaleAddresses     = i18n.AM("admin.settings.tab_locale_addresses", "Addresses and search engines")
	msgSetTabLocaleBusiness      = i18n.AM("admin.settings.tab_locale_business", "Business details")
	msgSetTabLocaleTexts         = i18n.AM("admin.settings.tab_locale_texts", "Language texts")
	msgSetNavUsers               = i18n.AM("admin.settings.nav_users", "Users")
	msgSetNavUsersDesc           = i18n.AM("admin.settings.nav_users_desc", "Who can sign in and what they can do.")
	msgSetTabUserSignIn          = i18n.AM("admin.settings.tab_user_sign_in", "Sign-in")
	msgSetNavAccessSecurity      = i18n.AM("admin.settings.nav_access_security", "Access & security")
	msgSetNavAccessSecurityDesc  = i18n.AM("admin.settings.nav_access_security_desc", "Coming soon, maintenance and password modes, and where you sign in.")
	msgSetTabSiteAccess          = i18n.AM("admin.settings.tab_site_access", "Site access")
	msgSetTabAdminAddress        = i18n.AM("admin.settings.tab_admin_address", "Admin address")
	msgSetNavEmail               = i18n.AM("admin.settings.nav_email", "Email")
	msgSetNavEmailDesc           = i18n.AM("admin.settings.nav_email_desc", "Password resets, invitations and form notices.")
	msgSetTabEmailLog            = i18n.AM("admin.settings.tab_email_log", "Email log")
	msgSetNavPrivacyTracking     = i18n.AM("admin.settings.nav_privacy_tracking", "Privacy & tracking")
	msgSetNavPrivacyTrackingDesc = i18n.AM("admin.settings.nav_privacy_tracking_desc", "Analytics, ad and chat tags, and cookie consent for your visitors.")
	msgSetTabTracking            = i18n.AM("admin.settings.tab_tracking", "Tracking")
	msgSetTabPrivacy             = i18n.AM("admin.settings.tab_privacy", "Cookie consent")
	msgSetTabAgeConfirm          = i18n.AM("admin.settings.tab_age_confirm", "Age confirmation")
	msgSetNavEntityModels        = i18n.AM("admin.settings.nav_entity_models", "Entity models")
	msgSetNavEntityModelsDesc    = i18n.AM("admin.settings.nav_entity_models_desc", "The kinds of content your site holds and how it is grouped.")
	msgSetTabTypes               = i18n.AM("admin.settings.tab_types", "Entity types")
	msgSetTabTaxonomies          = i18n.AM("admin.settings.tab_taxonomies", "Taxonomies")
	msgSetTabReview              = i18n.AM("admin.settings.tab_review", "Review")
	msgSetNavSeo                 = i18n.AM("admin.settings.nav_seo", "SEO")
	msgSetNavSeoDesc             = i18n.AM("admin.settings.nav_seo_desc", "Titles, descriptions and the variables they use.")
	msgSetTabSeoGeneral          = i18n.AM("admin.settings.tab_seo_general", "General")
	msgSetTabSeoTitles           = i18n.AM("admin.settings.tab_seo_titles", "Titles & meta")
	msgSetTabSeoSocial           = i18n.AM("admin.settings.tab_seo_social", "Social")
	msgSetTabSeoSchema           = i18n.AM("admin.settings.tab_seo_schema", "Schema")
	msgSetTabSeoKg               = i18n.AM("admin.settings.tab_seo_kg", "Knowledge graph")
	msgSetTabSeoAiFiles          = i18n.AM("admin.settings.tab_seo_ai_files", "AI files")
	msgSetTabSeoRobots           = i18n.AM("admin.settings.tab_seo_robots", "Robots")
	msgSetTabSeoAdsTxt           = i18n.AM("admin.settings.tab_seo_ads_txt", "ads.txt")
	msgSetTabSeoVerification     = i18n.AM("admin.settings.tab_seo_verification", "Verification")
	msgSetTabSeoSitemap          = i18n.AM("admin.settings.tab_seo_sitemap", "Sitemap")
	msgSetTabSeoBreadcrumbs      = i18n.AM("admin.settings.tab_seo_breadcrumbs", "Breadcrumbs")
	msgSetTabSeoIndexnow         = i18n.AM("admin.settings.tab_seo_indexnow", "IndexNow")
	msgSetTabSeo404              = i18n.AM("admin.settings.tab_seo_404", "404 monitor")
	msgSetNavRedirects           = i18n.AM("admin.settings.nav_redirects", "Redirects")
	msgSetNavRedirectsDesc       = i18n.AM("admin.settings.nav_redirects_desc", "Send old and changed addresses to the right page.")
	msgSetNavLinking             = i18n.AM("admin.settings.nav_linking", "Internal linking")
	msgSetNavLinkingDesc         = i18n.AM("admin.settings.nav_linking_desc", "Links between your pages.")
	msgSetNavEmbeds              = i18n.AM("admin.settings.nav_embeds", "Embeds")
	msgSetNavEmbedsDesc          = i18n.AM("admin.settings.nav_embeds_desc", "Providers whose players can be embedded in posts and pages.")
	msgSetNavComments            = i18n.AM("admin.settings.nav_comments", "Comments")
	msgSetNavCommentsDesc        = i18n.AM("admin.settings.nav_comments_desc", "Turn comments on, set trust levels and limits, and manage blocklists and commenters.")
	msgSetTabCommentBlocklists   = i18n.AM("admin.settings.tab_comment_blocklists", "Blocklists")
	msgSetTabCommenters          = i18n.AM("admin.settings.tab_commenters", "Commenters")
	msgSetNavMedia               = i18n.AM("admin.settings.nav_media", "Media")
	msgSetNavMediaDesc           = i18n.AM("admin.settings.nav_media_desc", "Upload size limits for the media library and imports.")
	msgSetTabMediaLimits         = i18n.AM("admin.settings.tab_media_limits", "Upload limits")
	msgSetNavKits                = i18n.AM("admin.settings.nav_kits", "Kits")
	msgSetNavKitsDesc            = i18n.AM("admin.settings.nav_kits_desc", "Apply a ready-made site from the registry: plugins, a theme, content types, pages and a menu.")
	msgSetNavIntegrations        = i18n.AM("admin.settings.nav_integrations", "Integrations")
	msgSetNavIntegrationsDesc    = i18n.AM("admin.settings.nav_integrations_desc", "API keys, webhooks that send signed POSTs when content changes, and the read-only content API.")
	msgSetTabApi                 = i18n.AM("admin.settings.tab_api", "API keys")
	msgSetTabSubscriptions       = i18n.AM("admin.settings.tab_subscriptions", "Webhooks")
	msgSetTabDeliveries          = i18n.AM("admin.settings.tab_deliveries", "Delivery log")
	msgSetTabPublicApi           = i18n.AM("admin.settings.tab_public_api", "Public content API")
	msgSetTabConnectedApps       = i18n.AM("admin.settings.tab_connected_apps", "Connected apps")
	msgSetNavPerformance         = i18n.AM("admin.settings.nav_performance", "Performance")
	msgSetNavPerformanceDesc     = i18n.AM("admin.settings.nav_performance_desc", "Page cache, size limit and preload.")
	msgSetTabMemory              = i18n.AM("admin.settings.tab_memory", "Memory")
	msgSetNavUpdates             = i18n.AM("admin.settings.nav_updates", "Updates")
	msgSetNavUpdatesDesc         = i18n.AM("admin.settings.nav_updates_desc", "Version, channel and automatic updates.")
	msgSetNavJobs                = i18n.AM("admin.settings.nav_jobs", "Jobs")
	msgSetNavJobsDesc            = i18n.AM("admin.settings.nav_jobs_desc", "Scheduled jobs, when they last ran and when they run next.")
	msgSetNavHosting             = i18n.AM("admin.settings.nav_hosting", "Hosting")
	msgSetNavHostingDesc         = i18n.AM("admin.settings.nav_hosting_desc", "Serve pages from this server or publish them as static files.")
	msgSetNavBackupsRecovery     = i18n.AM("admin.settings.nav_backups_recovery", "Backups & recovery")
	msgSetNavBackupsRecoveryDesc = i18n.AM("admin.settings.nav_backups_recovery_desc", "Download a full copy of your site, how many earlier versions are kept, and undo imports.")
	msgSetTabBackups             = i18n.AM("admin.settings.tab_backups", "Backups")
	msgSetTabVersions            = i18n.AM("admin.settings.tab_versions", "Versions")
	msgSetTabChanges             = i18n.AM("admin.settings.tab_changes", "Changes")
	msgSetNavTools               = i18n.AM("admin.settings.nav_tools", "Tools")
	msgSetNavToolsDesc           = i18n.AM("admin.settings.nav_tools_desc", "Bring a site in from WordPress, take yours out, and find and replace text across your content.")
	msgSetTabImport              = i18n.AM("admin.settings.tab_import", "WordPress import")
	msgSetTabExport              = i18n.AM("admin.settings.tab_export", "Export")
	msgSetTabSearchReplace       = i18n.AM("admin.settings.tab_search_replace", "Search and replace")
	// Theme sections (registry order) and their tabs.
	msgThemeNavThemes            = i18n.AM("admin.theme.nav_themes", "Themes")
	msgThemeNavThemesDesc        = i18n.AM("admin.theme.nav_themes_desc", "Install, preview and activate the theme of your site.")
	msgThemeNavColours           = i18n.AM("admin.theme.nav_colours", "Colours and fonts")
	msgThemeNavColoursDesc       = i18n.AM("admin.theme.nav_colours_desc", "Brand colours, fonts and corners, applied by the live theme to every page.")
	msgThemeTabFonts             = i18n.AM("admin.theme.tab_fonts", "Fonts")
	msgThemeNavAdditionalCss     = i18n.AM("admin.theme.nav_additional_css", "Additional CSS")
	msgThemeNavAdditionalCssDesc = i18n.AM("admin.theme.nav_additional_css_desc", "Your own CSS, loaded after the theme's.")
	msgThemeNavDesignSystem      = i18n.AM("admin.theme.nav_design_system", "Design system")
	msgThemeNavDesignSystemDesc  = i18n.AM("admin.theme.nav_design_system_desc", "Named colours, sizes and spacing that blocks use through their style settings.")
	msgThemeNavPresets           = i18n.AM("admin.theme.nav_presets", "Style presets")
	msgThemeNavPresetsDesc       = i18n.AM("admin.theme.nav_presets_desc", "Ready-made looks for the elements of the builder.")
	msgThemeNavParts             = i18n.AM("admin.theme.nav_parts", "Layout parts")
	msgThemeNavPartsDesc         = i18n.AM("admin.theme.nav_parts_desc", "Choose the header, footer and page layouts of your site.")
	msgThemeNavBlocks            = i18n.AM("admin.theme.nav_blocks", "Components")
	msgThemeNavBlocksDesc        = i18n.AM("admin.theme.nav_blocks_desc", "Reusable components you can place on many pages.")
	msgThemeNavTemplates         = i18n.AM("admin.theme.nav_templates", "Templates")
	msgThemeNavTemplatesDesc     = i18n.AM("admin.theme.nav_templates_desc", "Saved layouts and sections to start a page from.")
	msgThemeNavMenus             = i18n.AM("admin.theme.nav_menus", "Menus")
	msgThemeNavMenusDesc         = i18n.AM("admin.theme.nav_menus_desc", "The navigation menus of your site.")
	msgThemeNavThemeStrings      = i18n.AM("admin.theme.nav_theme_strings", "Strings")
	msgThemeNavThemeStringsDesc  = i18n.AM("admin.theme.nav_theme_strings_desc", "Translate the theme's own words for each locale.")
	msgThemeNavContactButton     = i18n.AM("admin.theme.nav_contact_button", "Contact button")
	msgThemeNavContactButtonDesc = i18n.AM("admin.theme.nav_contact_button_desc", "A floating button that opens WhatsApp, a call, a text or an email.")
)

// areaText names a registry section by catalog id.
type areaText struct{ label, desc string }

// areaSectionText, areaTabText and areaGroupText name the core rows of the
// Settings and Theme registries by catalog id. A row with no entry (a module
// section) keeps its own text; a tab with no entry whose label equals its
// section's reads the section's id.
var areaSectionText = map[string]areaText{
	"general":          {msgSetNavGeneral, msgSetNavGeneralDesc},
	"branding":         {msgSetNavBranding, msgSetNavBrandingDesc},
	"locales":          {msgSetNavLocales, msgSetNavLocalesDesc},
	"users":            {msgSetNavUsers, msgSetNavUsersDesc},
	"access-security":  {msgSetNavAccessSecurity, msgSetNavAccessSecurityDesc},
	"email":            {msgSetNavEmail, msgSetNavEmailDesc},
	"privacy-tracking": {msgSetNavPrivacyTracking, msgSetNavPrivacyTrackingDesc},
	"entity-models":    {msgSetNavEntityModels, msgSetNavEntityModelsDesc},
	"seo":              {msgSetNavSeo, msgSetNavSeoDesc},
	"redirects":        {msgSetNavRedirects, msgSetNavRedirectsDesc},
	"linking":          {msgSetNavLinking, msgSetNavLinkingDesc},
	"embeds":           {msgSetNavEmbeds, msgSetNavEmbedsDesc},
	"comments":         {msgSetNavComments, msgSetNavCommentsDesc},
	"media":            {msgSetNavMedia, msgSetNavMediaDesc},
	"kits":             {msgSetNavKits, msgSetNavKitsDesc},
	"integrations":     {msgSetNavIntegrations, msgSetNavIntegrationsDesc},
	"performance":      {msgSetNavPerformance, msgSetNavPerformanceDesc},
	"updates":          {msgSetNavUpdates, msgSetNavUpdatesDesc},
	"jobs":             {msgSetNavJobs, msgSetNavJobsDesc},
	"hosting":          {msgSetNavHosting, msgSetNavHostingDesc},
	"backups-recovery": {msgSetNavBackupsRecovery, msgSetNavBackupsRecoveryDesc},
	"tools":            {msgSetNavTools, msgSetNavToolsDesc},
	"themes":           {msgThemeNavThemes, msgThemeNavThemesDesc},
	"colours":          {msgThemeNavColours, msgThemeNavColoursDesc},
	"additional-css":   {msgThemeNavAdditionalCss, msgThemeNavAdditionalCssDesc},
	"design-system":    {msgThemeNavDesignSystem, msgThemeNavDesignSystemDesc},
	"presets":          {msgThemeNavPresets, msgThemeNavPresetsDesc},
	"parts":            {msgThemeNavParts, msgThemeNavPartsDesc},
	"blocks":           {msgThemeNavBlocks, msgThemeNavBlocksDesc},
	"templates":        {msgThemeNavTemplates, msgThemeNavTemplatesDesc},
	"menus":            {msgThemeNavMenus, msgThemeNavMenusDesc},
	"theme-strings":    {msgThemeNavThemeStrings, msgThemeNavThemeStringsDesc},
	"contact-button":   {msgThemeNavContactButton, msgThemeNavContactButtonDesc},
}

var areaTabText = map[string]string{
	"locale-addresses":   msgSetTabLocaleAddresses,
	"locale-business":    msgSetTabLocaleBusiness,
	"locale-texts":       msgSetTabLocaleTexts,
	"user-sign-in":       msgSetTabUserSignIn,
	"site-access":        msgSetTabSiteAccess,
	"admin-address":      msgSetTabAdminAddress,
	"email-log":          msgSetTabEmailLog,
	"tracking":           msgSetTabTracking,
	"privacy":            msgSetTabPrivacy,
	"age-confirm":        msgSetTabAgeConfirm,
	"types":              msgSetTabTypes,
	"taxonomies":         msgSetTabTaxonomies,
	"review":             msgSetTabReview,
	"seo-general":        msgSetTabSeoGeneral,
	"seo-titles":         msgSetTabSeoTitles,
	"seo-social":         msgSetTabSeoSocial,
	"seo-schema":         msgSetTabSeoSchema,
	"seo-kg":             msgSetTabSeoKg,
	"seo-ai-files":       msgSetTabSeoAiFiles,
	"seo-robots":         msgSetTabSeoRobots,
	"seo-ads-txt":        msgSetTabSeoAdsTxt,
	"seo-verification":   msgSetTabSeoVerification,
	"seo-sitemap":        msgSetTabSeoSitemap,
	"seo-breadcrumbs":    msgSetTabSeoBreadcrumbs,
	"seo-indexnow":       msgSetTabSeoIndexnow,
	"seo-404":            msgSetTabSeo404,
	"comment-blocklists": msgSetTabCommentBlocklists,
	"commenters":         msgSetTabCommenters,
	"media-limits":       msgSetTabMediaLimits,
	"api":                msgSetTabApi,
	"subscriptions":      msgSetTabSubscriptions,
	"deliveries":         msgSetTabDeliveries,
	"public-api":         msgSetTabPublicApi,
	"connected-apps":     msgSetTabConnectedApps,
	"memory":             msgSetTabMemory,
	"backups":            msgSetTabBackups,
	"versions":           msgSetTabVersions,
	"changes":            msgSetTabChanges,
	"import":             msgSetTabImport,
	"export":             msgSetTabExport,
	"search-replace":     msgSetTabSearchReplace,
	"fonts":              msgThemeTabFonts,
}

var areaGroupText = map[string]string{"Site": msgSetGroupSite, "Publishing": msgSetGroupPublishing, "System": msgSetGroupSystem}

// localizeAreaNav rewrites the core labels, descriptions and group headings of
// secs (fresh slices from forPrefix) in l's language.
func localizeAreaNav(secs []SettingsSection, l i18n.Localizer) {
	for i := range secs {
		s := &secs[i]
		en := s.Label
		t, core := areaSectionText[s.ID]
		if core {
			s.Label, s.Desc = l.T(t.label), l.T(t.desc)
		}
		if id := areaGroupText[s.Group]; id != "" {
			s.Group = l.T(id)
		}
		for j := range s.Tabs {
			if id := areaTabText[s.Tabs[j].ID]; id != "" {
				s.Tabs[j].Label = l.T(id)
			} else if core && s.Tabs[j].Label == en {
				s.Tabs[j].Label = s.Label
			}
		}
	}
}

// localizeAreaCrumbs returns cs with the crumbs areaCrumbsIn makes (the area,
// a section, a tab: label and href both as in the registry) in l's language.
// Every other crumb, and a registry label under another href, is kept.
func localizeAreaCrumbs(areas []*adminArea, prefix string, cs []Crumb, l i18n.Localizer) []Crumb {
	if len(cs) == 0 {
		return cs
	}
	out := make([]Crumb, len(cs))
	copy(out, cs)
	for i, c := range out {
		if c.Href == "" {
			continue
		}
		if id := areaCrumbID(areas, prefix, c); id != "" {
			out[i].Label = l.T(id)
		}
	}
	return out
}

// areaCrumbID is the catalog id of a crumb areaCrumbsIn made, or "".
func areaCrumbID(areas []*adminArea, prefix string, c Crumb) string {
	for _, ar := range areas {
		if c.Href == prefix+ar.Entry && c.Label == ar.Label {
			return ar.labelID
		}
		for _, sd := range ar.Registry {
			t, core := areaSectionText[sd.ID]
			for _, td := range sd.Tabs {
				if c.Href != prefix+td.Final {
					continue
				}
				if id := areaTabText[td.ID]; id != "" && c.Label == td.Label {
					return id
				}
				if core && c.Label == sd.Label {
					return t.label
				}
			}
		}
	}
	return ""
}
