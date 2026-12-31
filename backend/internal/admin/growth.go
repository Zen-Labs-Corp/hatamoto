package admin

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin/schemaform"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/analytics"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	linkingv2 "hatamoto.dev/core/internal/linking/v2"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/permtext"
	"hatamoto.dev/core/internal/pluginevents"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/searchperf"
	"hatamoto.dev/core/internal/sectiontemplate"
)

// The interfaces below are the slice of each service the "site and growth"
// screens (menus, forms, redirects, section templates, dashboards, internal
// linking, plugins) use. They are declared here, not in the services, so
// handler tests run on fakes; server/admin_growth_mount.go supplies the real
// ones. A nil member means the screen answers 503.

// MenuStore is menu.Service as the menu screens use it.
type MenuStore interface {
	ListMenus(ctx context.Context) ([]*menu.Menu, error)
	GetMenuWithItems(ctx context.Context, id uuid.UUID) (*menu.Menu, error)
	CreateMenu(ctx context.Context, in *menu.CreateMenuInput) (*menu.Menu, error)
	ReplaceMenu(ctx context.Context, id uuid.UUID, fields *menu.UpdateMenuInput, items []menu.ReplaceItem) (*menu.Menu, error)
	DeleteMenu(ctx context.Context, id uuid.UUID) error
	GetMenuItem(ctx context.Context, id uuid.UUID) (*menu.MenuItem, error)
	UpdateMenuItem(ctx context.Context, id uuid.UUID, in *menu.UpdateMenuItemInput) (*menu.MenuItem, error)
}

// FormStore is form.Service as the forms screens use it.
type FormStore interface {
	ListForms(ctx context.Context, status string) ([]*form.Form, error)
	GetForm(ctx context.Context, id uuid.UUID) (*form.Form, error)
	CreateForm(ctx context.Context, in *form.CreateFormInput) (*form.Form, error)
	UpdateForm(ctx context.Context, id uuid.UUID, in *form.UpdateFormInput) (*form.Form, error)
	SaveDefinition(ctx context.Context, id uuid.UUID, base time.Time, in *form.SaveDefinitionInput) (*form.Form, error)
	DeleteForm(ctx context.Context, id uuid.UUID) error
	ListSubmissions(ctx context.Context, formID uuid.UUID, p *form.ListSubmissionsParams) ([]*form.FormSubmission, int, error)
	GetSubmission(ctx context.Context, id uuid.UUID) (*form.FormSubmission, error)
	UpdateSubmission(ctx context.Context, id uuid.UUID, in *form.UpdateSubmissionInput) (*form.FormSubmission, error)
	DeleteSubmission(ctx context.Context, id uuid.UUID) error
}

// RedirectStore is redirect.Service as the redirect screens use it.
type RedirectStore interface {
	ListRedirects(ctx context.Context, p redirect.RedirectListParams) ([]*redirect.Redirect, int, error)
	ExistingSourcePaths(ctx context.Context, paths []string) ([]string, error)
	GetRedirect(ctx context.Context, id uuid.UUID) (*redirect.Redirect, error)
	CreateRedirect(ctx context.Context, in *redirect.CreateRedirectInput) (*redirect.Redirect, error)
	UpdateRedirect(ctx context.Context, id uuid.UUID, in *redirect.UpdateRedirectInput) (*redirect.Redirect, error)
	DeleteRedirect(ctx context.Context, id uuid.UUID) error
	List404Entries(ctx context.Context, p redirect.NotFoundListParams) ([]*redirect.NotFoundEntry, int, error)
	ListRecent404Entries(ctx context.Context, since time.Time, limit int) ([]*redirect.NotFoundEntry, error)
	Ignore404Entry(ctx context.Context, id uuid.UUID) error
	Delete404Entry(ctx context.Context, id uuid.UUID) error
	DeleteAll404Entries(ctx context.Context) (int64, error)
}

// URLExplanation answers "what happens to this URL": the redirect providers in
// order (the first match wins) and, when none redirects, the page that serves it.
type URLExplanation struct {
	Redirects *redirect.Answer
	// Page is what serves the path when no redirect fires; Kind is "" when
	// nothing does (a 404).
	Page PageAnswer
}

// PageAnswer names what serves a public path.
type PageAnswer struct {
	Kind     string // entity | home | archive | ""
	Name     string
	Schema   string
	Path     string // canonical path
	EntityID string
}

// URLExplainer resolves a path the way the public site does.
type URLExplainer interface {
	ExplainURL(ctx context.Context, path string) (URLExplanation, error)
}

// PickOption is one result of an entity or term search.
type PickOption struct {
	Value string // entity id, or a term's archive path
	Label string
	Hint  string // schema, slug, kind
	Slug  string // an entity's slug (empty for terms)
}

// Pickers search the things a menu item or a rule can point at. This is the
// minimal search-select backend; the entity and media pickers of v1-11 replace
// it.
type Pickers interface {
	SearchEntities(ctx context.Context, q string, limit int) ([]PickOption, error)
	SearchTerms(ctx context.Context, q string, limit int) ([]PickOption, error)
	// EntityName is the display name of an entity, "" when it does not exist.
	EntityName(ctx context.Context, id uuid.UUID) string
}

// SchemaPickers is the optional extension of Pickers that searches the entries of
// one entity type (by schema slug); an unknown slug answers no entries. The reference
// picker of the entity and post editors needs it; a Pickers without it answers none.
type SchemaPickers interface {
	SearchEntitiesOfSchema(ctx context.Context, schema, q string, limit int) ([]PickOption, error)
}

// SectionStore is sectiontemplate.Service as the section template screens use it.
type SectionStore interface {
	List(ctx context.Context, f *sectiontemplate.ListFilter, limit, offset int) (*sectiontemplate.ListResult, error)
	Get(ctx context.Context, id uuid.UUID) (*sectiontemplate.SectionTemplate, error)
	Update(ctx context.Context, id uuid.UUID, in *sectiontemplate.UpdateInput) (*sectiontemplate.SectionTemplate, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// AgentStats is the read side of AI-crawler analytics (agents.StatsStore plus
// first crawls) and the robots policy.
type AgentStats interface {
	agents.StatsStore
	FirstCrawls(ctx context.Context, rg agents.Range, p agents.Page) ([]agents.FirstCrawlRow, int, error)
	FirstCrawlAggregates(ctx context.Context, rg agents.Range) (agents.FirstCrawlAgg, error)
	PublishedPages(ctx context.Context) (int, error)
	// TopPublishedPages is TopPages for published entities only, one row per entity.
	TopPublishedPages(ctx context.Context, rg agents.Range, p agents.Page) ([]agents.PageRow, int, error)
	// EntityAIFetches counts one entity's served AI fetches over the last 7 and 30 days (the population of TopPublishedPages).
	EntityAIFetches(ctx context.Context, entityID uuid.UUID, today time.Time) (d7, d30 int64, err error)
	FetchesBySchema(ctx context.Context, rg agents.Range) ([]agents.SeriesPoint, error)
	HealthSeries(ctx context.Context, rg agents.Range) ([]agents.HealthDay, error)
	NeverFetchedBySchema(ctx context.Context) ([]agents.SchemaCount, error)
	AgentPaths(ctx context.Context, rg agents.Range, agentID string, p agents.Page) ([]agents.PathCount, int, error)
	agents.RobotsStore
}

// Referrals reads the daily AI-referral and pageview rollup.
type Referrals interface {
	AIReferrals(ctx context.Context, from, to time.Time) ([]analytics.ReferralDay, error)
	Pageviews(ctx context.Context, from, to time.Time) ([]analytics.DayCount, error)
}

// Traffic reads the traffic rollup (channel, source, campaign, landing page, device, country).
type Traffic interface {
	TrafficDaily(ctx context.Context, dim analytics.Dim, from, to time.Time) ([]analytics.TrafficDay, error)
	TrafficTop(ctx context.Context, dim analytics.Dim, from, to time.Time, limit int) ([]analytics.TrafficTop, error)
	// TrafficTopPage is TrafficTop one page at a time, with the total and the largest visit count.
	TrafficTopPage(ctx context.Context, dim analytics.Dim, from, to time.Time, limit, offset int) (analytics.TrafficPage, error)
	TrafficTotals(ctx context.Context, from, to time.Time) (analytics.Counts, error)
}

// Conversions reads the leads of the form submissions: per day, per dimension, per form, and the
// newest ones with the submitter's address.
type Conversions interface {
	LeadsDaily(ctx context.Context, touch analytics.TouchKind, from, to time.Time) ([]analytics.LeadDay, error)
	LeadsTop(ctx context.Context, dim analytics.Dim, touch analytics.TouchKind, from, to time.Time, limit int) ([]analytics.LeadRow, error)
	LeadsTotals(ctx context.Context, touch analytics.TouchKind, from, to time.Time) (total, unknown int64, err error)
	LeadsByForm(ctx context.Context, from, to time.Time, limit int) ([]analytics.LeadForm, error)
	RecentLeads(ctx context.Context, from, to time.Time, limit int) ([]analytics.Lead, error)
}

// EngagementSetting is the engagement counting switch of the traffic beacon.
type EngagementSetting interface {
	Enabled(ctx context.Context) bool
	Set(ctx context.Context, on bool) error
}

// LinkingStore is internal linking v2 as the linking screens use it.
type LinkingStore interface {
	ListRules(ctx context.Context, f *linkingv2.RuleFilter) (*linkingv2.PaginatedRulesResult, error)
	GetRule(ctx context.Context, id uuid.UUID) (*linkingv2.LinkRule, error)
	CreateRule(ctx context.Context, in *linkingv2.CreateRuleInput) (*linkingv2.LinkRule, error)
	UpdateRule(ctx context.Context, id uuid.UUID, in *linkingv2.UpdateRuleInput) (*linkingv2.LinkRule, error)
	DeleteRules(ctx context.Context, ids []uuid.UUID) (int, error)
	DeleteRulesBySource(ctx context.Context, source string) (int, error)
	DeleteAllRules(ctx context.Context) (int, error)
	PreviewRule(ctx context.Context, phrase string, target uuid.UUID) (linkingv2.RulePreviewResult, error)
	Suggest(ctx context.Context, source uuid.UUID) ([]linkingv2.Suggestion, error)
	Equity(ctx context.Context) (*linkingv2.EquityReport, error)
	Inbound(ctx context.Context, target uuid.UUID) ([]linkingv2.EquityDetailRow, error)
	// EntityName is the display name of an entity, "" when it does not exist.
	EntityName(ctx context.Context, id uuid.UUID) string
	// Insert wraps the first usable mention of anchor in source's content with a
	// link to target (the suggestion panel's "Insert").
	Insert(ctx context.Context, source, target uuid.UUID, anchor string) (InsertOutcome, error)
	// SuggestIn is Suggest against the editor's live (unsaved) content html.
	SuggestIn(ctx context.Context, source uuid.UUID, html string) ([]linkingv2.Suggestion, error)
	// WrapIn links the first usable mention of anchor in html to target and
	// returns the new html. Nothing is stored: the editor saves it as usual.
	WrapIn(ctx context.Context, target uuid.UUID, anchor, html string) (string, InsertOutcome, error)
}

// InsertOutcome reports what Insert did.
type InsertOutcome struct {
	Inserted   bool
	SkipReason string
}

// PluginInfo is one plugin as the plugins page shows it.
type PluginInfo struct {
	Name, Version, SDK, Description, Error, DataError string
	Loaded                                            bool
	// TempFileLimitOff: the plugin's database role runs without temp_file_limit.
	TempFileLimitOff                          bool
	Hooks, Permissions, Granted, AllowedHosts []string
	// Refused is the part of Permissions this plugin may never be given (a
	// community plugin and its scripts); the page shows them unticked.
	Refused                      []string
	Routes, Cron, Cookies, Funcs []string // one human line each
	// RequestHeaders are the extra request headers its routes receive.
	RequestHeaders []string
	// RedirectPaths are the exact public paths it may redirect visitors from.
	RedirectPaths []string
	// SharesIdentity: an access provider that shares visitor identity with other
	// plugins (manifest shares_identity).
	SharesIdentity bool
	// EntitySchema is the manifest's entity_schema, "" when none.
	EntitySchema string
	// ContentTypes are the entity types the plugin installs when enabled.
	ContentTypes []string
	// CSP is what it adds to the public pages' security policy.
	CSP            []permtext.CSPLine
	SettingsSchema []byte
	// Package is set for a plugin installed from a package (nil for one loaded
	// from HATAMOTO_PLUGIN_DIR); UI for one that ships an admin page.
	Package *PackageMeta
	UI      *PluginUIInfo
	// Runs are the runs the plugin declares (the Runs tab shows when any).
	Runs []RunDecl
	// Standing says a run declares a standing approval rule (the Automatic
	// updates tab shows for the owner when set).
	Standing bool
	// Emits and Subscribes are the event names the plugin declares and listens
	// to (the Events tab shows when either is set).
	Emits, Subscribes []string
}

// PluginEventStore is the plugin event queue as the Events tab uses it.
type PluginEventStore interface {
	// LinksOff returns the switched-off links with plugin on either side,
	// keyed by {emitter, subscriber}.
	LinksOff(ctx context.Context, plugin string) (map[[2]string]bool, error)
	SetLink(ctx context.Context, emitter, subscriber string, on bool) error
	Counts(ctx context.Context, subscriber string) (pluginevents.Counts, error)
	// RetryDead requeues the subscriber's failed deliveries and returns how many.
	RetryDead(ctx context.Context, subscriber string) (int, error)
}

// PluginAdmin is the plugin runtime as the plugins page uses it.
type PluginAdmin interface {
	Plugins() []PluginInfo
	Grant(ctx context.Context, name string, permissions []string) error
	// Settings is the stored settings with schema defaults merged and write-only
	// values masked.
	Settings(ctx context.Context, name string) (map[string]any, error)
	// StoredSecrets names the writeOnly settings that hold a value (stored; the
	// form says "stored" and never shows the value) and those whose sealed value
	// cannot be read (unreadable, e.g. after a restore under another server
	// secret; the form asks for the value again).
	StoredSecrets(ctx context.Context, name string) (stored, unreadable map[string]bool, err error)
	// SaveSettings validates against the plugin's schema; problems come back as
	// field errors (dotted paths), not as an error.
	SaveSettings(ctx context.Context, name string, values map[string]any) (schemaform.Errors, error)
	// MailQuota is the owner-set recipients per hour for the plugin's mail.send
	// and the recipients it has sent this clock hour.
	MailQuota(name string) (perHour, sentThisHour int)
	// SetMailQuota stores the quota (1..3600) and applies it to the running plugin.
	SetMailQuota(ctx context.Context, name string, perHour int) error
}

// FileLinkCounts is how often a plugin linked to one uploaded file and how
// often the file was downloaded through such a link.
type FileLinkCounts struct{ Links, Downloads int }

// GrowthDeps groups the services of the site and growth screens.
type GrowthDeps struct {
	Menus MenuStore
	Forms FormStore
	// FormUsage returns where each form (by slug) is placed (nil = "Not available").
	// The map is shared and read-only.
	FormUsage func(ctx context.Context) (map[string][]entity.FormPlacement, error)
	Redirects RedirectStore
	Explain   URLExplainer
	Pickers   Pickers
	Sections  SectionStore
	Agents    AgentStats
	Referrals Referrals
	// FormFileLinkCounts counts, per field name, the plugin links minted to a
	// submission's files and the downloads through them (from the audit log;
	// nil = no note).
	FormFileLinkCounts func(ctx context.Context, submission uuid.UUID) (map[string]FileLinkCounts, error)
	// Traffic is the traffic rollup reader (nil = the Traffic tab is unavailable).
	Traffic Traffic
	// Conversions is the leads reader (nil = the Conversions tab is unavailable).
	Conversions Conversions
	// EngagementSetting is the engagement switch (nil hides the setting).
	EngagementSetting EngagementSetting
	// GeoStatus tells whether a country database is configured and opened (nil = neither).
	GeoStatus func() (configured, loaded bool)
	// SearchPerf supplies search performance data (nil = none connected).
	SearchPerf searchperf.Provider
	Linking    LinkingStore
	Plugins    PluginAdmin
	// PluginEvents is the event queue (nil = the Events tab is unavailable).
	PluginEvents PluginEventStore
	// PluginRuns starts plugin runs (nil = the start route answers "not available").
	PluginRuns RunStarter
	// Changesets reads staged changesets (nil = the changeset pages are unavailable).
	Changesets ChangesetReader
	// ChangesetPreview renders one item of a staged changeset (nil = no preview).
	ChangesetPreview ChangesetPreviewer
	// Reviewer reviews, publishes and undoes changesets (nil = unavailable).
	Reviewer ChangesetReviewer
	// AnswerDrafts is the rewrite source behind "Make a draft" on the Answers
	// page detail (nil = no source; reviewers see a hint).
	AnswerDrafts AnswerDrafter
	// RunReader reads plugin runs (nil = the run pages are unavailable).
	RunReader RunReader
	// Standing reads and records standing approvals (nil = no Automatic updates tab).
	Standing StandingApprovals
	// RunCancel cancels a running plugin run (nil = no cancel).
	RunCancel RunCanceller
	// RunLimits reports the step limits of a plugin's runs (nil = not shown).
	RunLimits RunLimiter
	Packages  PackageAdmin
	// LanguagePacks lists, installs and removes language packs (nil = no Language packs card).
	LanguagePacks LanguagePackAdmin
	FormMail      FormMailer
	// AgentRegistry names the crawlers (agents.Default() when nil).
	AgentRegistry *agents.Registry
}

// mountGrowth registers the site and growth screens.
func (a *Admin) mountGrowth(authed *httpx.Group) {
	a.mountThemeFrame(authed)
	a.mountMenus(authed)
	a.mountForms(authed)
	a.mountRedirects(authed)
	a.mountSections(authed)
	a.mountAnalytics(authed)
	a.mountLinking(authed)
	a.mountPlugins(authed)
	a.mountThemes(authed)
}

// unavailable answers a screen whose service the server did not wire.
func (a *Admin) unavailable(w http.ResponseWriter, r *http.Request, what string) {
	a.Error(w, r, http.StatusServiceUnavailable, "Not available", what+" is not available on this server.")
}

// unavailableT is unavailable with the whole sentence as a catalog id
// ("Review is not available on this server.").
func (a *Admin) unavailableT(w http.ResponseWriter, r *http.Request, id string) {
	a.errorT(w, r, http.StatusServiceUnavailable, msgErrNotAvailable, id)
}

// writeJSON answers the JSON endpoints behind the admin pages (pickers, chart
// data). They are behind the session, so they are never cached.
func (a *Admin) writeJSON(w http.ResponseWriter, status int, v any) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	jsonx.WriteJSON(w, status, v)
}

// bulkDelete drives pages/bulkdelete: the confirmation shown before a bulk
// delete (also the no-JS path).
type bulkDelete struct {
	Count      int
	Post, Back string
	IDs        []string
	Text       bulkDeleteText
	Action     string
}

// bulkDeleteText names a noun's plural ids for pages/bulkdelete; each is read
// with the count (Title "Delete {n} redirects?", Body "These redirects are
// deleted for good.", Button "Delete {n} redirects").
type bulkDeleteText struct{ Title, Body, Button string }

// The bulk delete page's shared words (no Go carrier).
var _ = i18n.AM("admin.bulkdelete.cannot_undo", "This cannot be undone")
