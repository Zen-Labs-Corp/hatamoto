// Package admin is the server-rendered admin UI: html/template pages from
// backend/web, htmx for interactivity, the same session cookie and stores as
// the JSON API. It never imports internal/server; the server builds Deps from
// its services (server/admin_mount.go) and calls Mount.
package admin

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"hatamoto.dev/core/audit"
	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/admin/starter"
	"hatamoto.dev/core/internal/adminpagestate"
	"hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authstate"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/frameticket"
	"hatamoto.dev/core/internal/httpx"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/localeconv"
	"hatamoto.dev/core/internal/seo"
	"hatamoto.dev/core/internal/session"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/twofactor"
	"hatamoto.dev/core/internal/user"
	"hatamoto.dev/core/internal/webhook"
	"hatamoto.dev/core/web"
)

// SessionStore is the slice of session.Store the admin uses.
type SessionStore interface {
	Validate(ctx context.Context, token string) (*session.Session, error)
	Revoke(ctx context.Context, id uuid.UUID) error
	RevokeAllForUser(ctx context.Context, userID uuid.UUID) error
	RevokeOthersForUser(ctx context.Context, userID, keep uuid.UUID) error
}

// GrantRevoker revokes a person's MCP connections (mcpoauth.Store). nil when not wired.
type GrantRevoker interface {
	RevokeGrantsForUser(ctx context.Context, userID uuid.UUID) (int64, error)
}

// UserReader loads the signed-in user.
type UserReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (*user.User, error)
}

// SiteStore reads and writes the singleton site config.
type SiteStore interface {
	Get(ctx context.Context) (*siteconfig.Config, error)
	Update(ctx context.Context, in siteconfig.UpdateInput) (*siteconfig.Config, error)
	// SetLocaleProfile stores one locale's business details; empty raw clears it.
	SetLocaleProfile(ctx context.Context, tag string, raw jsontext.Value) error
	// SetAdminBranding stores the admin name, logo, accent and managed-by line;
	// ResetAdminBranding clears them.
	SetAdminBranding(ctx context.Context, b siteconfig.AdminBrand) error
	ResetAdminBranding(ctx context.Context) error
	// PatchThemeExtra sets one top-level key of theme_extra, leaving the rest.
	PatchThemeExtra(ctx context.Context, key string, raw jsontext.Value) error
}

// OwnerCreator creates the first owner (auth.Bootstrap).
type OwnerCreator interface {
	CreateFirstOwner(ctx context.Context, name, email, password string) (*user.User, error)
}

// StarterInstaller installs the optional starter content, or for a setup
// without it, gives the first-boot home page the site name.
type StarterInstaller interface {
	Install(ctx context.Context, o starter.Options) (starter.Result, error)
	NameSeedHome(ctx context.Context, o starter.Options) (bool, error)
}

// Authenticator signs people in (auth.Service).
type Authenticator interface {
	LoginSession(ctx context.Context, email, password, userAgent, ip string) (*user.User, string, error)
	IssueSession(ctx context.Context, userID uuid.UUID, userAgent, ip string) (string, error)
}

// ProviderSignIn is sign-in through the registered providers (authbridge).
type ProviderSignIn interface {
	// Providers lists the providers available now, with their current labels.
	Providers(ctx context.Context) []authstate.ProviderInfo
	Start(ctx context.Context, id, callbackURL, state string) (redirectURL, data string, err error)
	Finish(ctx context.Context, id string, req authstate.FinishRequest) (uid uuid.UUID, mfa bool, err error)
}

// PasswordStep is the two-step half of auth.Service: CheckPassword verifies
// the password without issuing a session; IssueVerifiedSession is the only way
// to a session for a user who has a second factor, and is called only after
// that factor was verified (or none exists).
type PasswordStep interface {
	CheckPassword(ctx context.Context, email, password string) (*user.User, error)
	IssueVerifiedSession(ctx context.Context, userID uuid.UUID, via authstate.Via, userAgent, ip string) (string, *user.User, error)
	// Admit is IssueVerifiedSession's refusals without the session: a provider
	// sign-in asks it before it shows the second step.
	Admit(ctx context.Context, userID uuid.UUID, via authstate.Via) error
}

// TwoFactorService is the second-factor domain (twofactor.Service) as the
// sign-in screens use it.
type TwoFactorService interface {
	HasAnyFactor(ctx context.Context, uid uuid.UUID) (bool, error)
	// Verify checks a typed code; twofactor.ErrWrongCode is the neutral refusal.
	Verify(ctx context.Context, uid uuid.UUID, code string) error
	Status(ctx context.Context, uid uuid.UUID) (twofactor.Factors, error)
	// Counts is Status for many users at once (the Users table).
	Counts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]twofactor.Factors, error)
	Passkeys(ctx context.Context, uid uuid.UUID) ([]twofactor.Passkey, error)
	BeginTOTP(ctx context.Context, uid uuid.UUID, account string) (secretB32, uri string, err error)
	PendingSecret(ctx context.Context, uid uuid.UUID, account string) (secretB32, uri string, err error)
	ConfirmTOTP(ctx context.Context, uid uuid.UUID, code string) ([]string, error)
	RegenerateCodes(ctx context.Context, uid uuid.UUID) ([]string, error)
	RemoveTOTP(ctx context.Context, uid uuid.UUID) error
	RemovePasskey(ctx context.Context, uid, id uuid.UUID) (bool, error)
}

// PasskeyService is the passkey ceremonies, sign-in and enrolment (twofactor.Passkeys).
type PasskeyService interface {
	BeginRegistration(ctx context.Context, uid uuid.UUID, name, displayName string) (jsontext.Value, string, error)
	FinishRegistration(ctx context.Context, ceremonyID string, uid uuid.UUID, keyName string, r *http.Request) (uuid.UUID, error)
	BeginLogin(ctx context.Context, uid *uuid.UUID) (jsontext.Value, string, error)
	FinishLogin(ctx context.Context, ceremonyID string, uid *uuid.UUID, r *http.Request) (uuid.UUID, error)
}

// TokenService is the reset/invite token flow (auth.UserTokens).
type TokenService interface {
	IssueReset(ctx context.Context, userID uuid.UUID) (string, error)
	ResetValid(ctx context.Context, token string) bool
	ConsumeReset(ctx context.Context, token, newPassword string) (*user.User, error)
	PeekInvite(ctx context.Context, token string) (*auth.Invite, error)
	ConsumeInvite(ctx context.Context, token, name, password string) (*user.User, error)
	IssueInvite(ctx context.Context, email string, role user.Role, invitedBy uuid.UUID, accessEnds *time.Time) (string, *auth.Invite, error)
	ListInvites(ctx context.Context) ([]auth.Invite, error)
	RevokeInvite(ctx context.Context, id uuid.UUID) error
}

// UserManager is the user repository the Users screens use.
type UserManager interface {
	GetByID(ctx context.Context, id uuid.UUID) (*user.User, error)
	List(ctx context.Context, limit, offset int) ([]*user.User, error)
	Create(ctx context.Context, in *user.CreateUserInput, passwordHash string) (*user.User, error)
	Update(ctx context.Context, id uuid.UUID, in *user.UpdateUserInput) (*user.User, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// PasswordChanger changes a user's own password (auth.UserTokens).
type PasswordChanger interface {
	ChangePassword(ctx context.Context, userID uuid.UUID, current, newPassword string, keepSession *uuid.UUID) error
}

// WebhookStore is the webhook service as the Settings > Integrations > Webhooks screens use
// it. A list never carries a signing secret.
type WebhookStore interface {
	List(ctx context.Context) ([]webhook.ListedSubscription, error)
	// Create stores the subscription and returns it with its new signing secret.
	Create(ctx context.Context, in webhook.Subscription) (webhook.Subscription, string, error)
	Get(ctx context.Context, id string) (*webhook.Subscription, error)
	Update(ctx context.Context, id string, p webhook.SubscriptionPatch) error
	SetActive(ctx context.Context, id string, active bool) error
	// RegenerateSecret replaces the signing secret and returns the new one.
	RegenerateSecret(ctx context.Context, id string) (string, error)
	Delete(ctx context.Context, id string) error
	// SendTest sends a test delivery now and returns its recorded outcome.
	SendTest(ctx context.Context, id string) (*webhook.DeliveryRow, error)
	// ListDeliveries is one page of the delivery log (subscriptionID "" = all)
	// and the total row count. Rows never carry the payload.
	ListDeliveries(ctx context.Context, subscriptionID string, limit, offset int) ([]webhook.DeliveryRow, int, error)
	// RetryDelivery re-queues a failed delivery; false means it had not failed.
	RetryDelivery(ctx context.Context, id string) (bool, error)
	// CountFailedSince is how many deliveries queued since the time have failed.
	CountFailedSince(ctx context.Context, since time.Time) (int, error)
}

// APIKeyStore is auth.APIKeyService as the API-keys screen uses it.
type APIKeyStore interface {
	List(ctx context.Context) ([]*auth.APIKey, error)
	Create(ctx context.Context, createdBy *uuid.UUID, in *auth.CreateAPIKeyInput) (*auth.APIKeyWithSecret, error)
	Revoke(ctx context.Context, id uuid.UUID, revokedBy *uuid.UUID) error
	Regenerate(ctx context.Context, id uuid.UUID) (string, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// UserFinder looks users up by address (forgot-password) and counts them.
type UserFinder interface {
	GetByEmail(ctx context.Context, email string) (*user.User, error)
	Count(ctx context.Context) (int, error)
}

// Mailer sends the auth emails (email.Service).
type Mailer interface {
	IsConfigured() bool
	SendPasswordReset(ctx context.Context, to string, data email.ResetMailData) error
	SendInvite(ctx context.Context, to string, data email.InviteMailData) error
	SendTest(ctx context.Context, to, siteName string) error
	SendAdminAddressChanged(ctx context.Context, to string, data email.AdminAddressChangedData) error
	SendAdminAddressSetup(ctx context.Context, to string, data email.AdminAddressSetupData) error
	// SendTrackedWith is the one send path; Resend in the email log uses it
	// so a repeat is logged like every other mail.
	SendTrackedWith(ctx context.Context, opts email.SendOptions, to []string, subject, htmlBody, textBody string) (string, error)
}

// I18nOverrides is the owner override store of public core strings
// (i18nstore.Store). nil answers Settings > Locales > Language texts with 503.
type I18nOverrides interface {
	Catalog() *i18n.Catalog
	List(ctx context.Context, locale string) (map[string]string, error)
	Apply(ctx context.Context, locale string, set map[string]string, clear []string) error
}

// AdminLanguages resolves the admin language over the installed language packs
// (i18nstore.Store). nil serves English.
type AdminLanguages interface {
	// AdminLocalizer returns the admin localizer of pref when a pack has admin
	// text for it, else of def, else English.
	AdminLocalizer(ctx context.Context, pref, def string) i18n.Localizer
	// AdminLocales lists the locales with admin text, sorted; English is implicit.
	AdminLocales(ctx context.Context) []string
}

// AdminLanguageSaver stores admin language choices: a user's own (user store)
// and the site default (site config). Tags are already checked; "" clears.
// nil hides the Admin language cards.
type AdminLanguageSaver interface {
	SetUserLanguage(ctx context.Context, id uuid.UUID, tag string) error
	SetSiteAdminLanguage(ctx context.Context, tag string) error
}

// Deps is everything the admin needs. Interfaces are declared here (not in the
// services) so handler tests run on fakes without a database.
type Deps struct {
	// ModulePages and ModuleBanners are the owner-only Settings pages and
	// banners that compiled-in modules registered; empty in a community build.
	ModulePages   []adminpagestate.Page
	ModuleBanners []adminpagestate.NamedBanner
	Logger        *slog.Logger
	// Sessions, Users and Site may be nil only in route-table builds: the
	// handlers are never invoked there.
	Sessions SessionStore
	// Grants revokes MCP connections on sign-out everywhere; nil: none
	// (route-table builds, tests).
	Grants GrantRevoker
	// FrameTickets keeps unspent frame tickets; nil keeps them in this
	// process (tests, route builds). The server passes the database store so
	// a ticket minted on one server opens on another.
	FrameTickets frameticket.Backend
	Users        UserReader
	Site         SiteStore
	Nav          *Nav
	Auth         Authenticator
	// TwoFactor, with an Auth that is also a PasswordStep and a PendingKey,
	// turns on two-step sign-in. nil means password-only sign-in.
	TwoFactor TwoFactorService
	// Passkeys is the passkey sign-in; nil answers its endpoints with 404.
	Passkeys PasskeyService
	// PendingKey signs the pending sign-in cookie (twofactor.PendingKeyFor).
	PendingKey twofactor.PendingKey
	// ProviderSignIn runs sign-in through registered providers; nil when none is registered.
	ProviderSignIn ProviderSignIn
	// ProviderKey seals the provider sign-in state cookie.
	ProviderKey []byte
	// HashEmail maps a typed sign-in email to the audit actor of a failed
	// sign-in, so the log never holds the address.
	HashEmail func(email string) string
	// SignInSettings is the OIDC sign-in configuration on Settings > Sign-in;
	// nil hides its card.
	SignInSettings SignInSettingsService
	Tokens         TokenService
	Finder         UserFinder
	Mailer         Mailer
	// BaseURL returns the site address the owner or operator configured
	// (PUBLIC_BASE_URL, else the Site address setting); "" when none is set.
	// Emailed links use only this, never the request's headers.
	BaseURL func(*http.Request) string
	// PinnedBaseURL returns PUBLIC_BASE_URL when the server environment pins
	// the site address (it then wins over the saved Site address); "" or nil
	// when not.
	PinnedBaseURL func() string
	// CookieSecure is ADMIN_COOKIE_SECURE: a floor for the Secure cookie
	// attribute (TLS seen on the request also turns it on).
	CookieSecure bool
	Manager      UserManager
	Passwords    PasswordChanger
	APIKeys      APIKeyStore
	// Webhooks is the outgoing-webhook service behind Settings > Integrations > Webhooks; nil
	// answers that section with 404. Set it only when non-nil: a typed nil
	// would defeat the check.
	Webhooks WebhookStore
	// I18n is the store of Settings > Locales > Language texts; it must be the
	// one the renderer reads, so a save reaches public pages at once.
	I18n I18nOverrides
	// AdminLanguages resolves each request's admin language; nil serves
	// English. Set it only when non-nil: a typed nil would defeat the check.
	AdminLanguages AdminLanguages
	// AdminLanguageSaver stores the choices of the Admin language cards; nil
	// hides them. Set it only when non-nil.
	AdminLanguageSaver AdminLanguageSaver
	// WebhookDeliveryOn is true when a job sends queued webhooks; false shows
	// the "delivery is switched off" notice.
	WebhookDeliveryOn bool
	// WebhooksPluginLeft says a plugin named webhooks is still installed (one
	// that was not moved into core); true shows the notice on the webhooks page.
	WebhooksPluginLeft func(context.Context) bool
	// ValidateLocales checks the Locales settings against the running site and
	// returns the normalized list and x-default to store; nil rejects a locale
	// list in the form.
	ValidateLocales func(ctx context.Context, def string, entries []siteconfig.LocaleEntry, prefixAll bool, xDefault string) ([]siteconfig.LocaleEntry, string, error)
	// ValidateVisitorEntry checks the visitor entry settings (entry paths, old
	// cookie name) against the locale list that will be live and returns the
	// value to store; nil rejects any change to them.
	ValidateVisitorEntry func(ctx context.Context, entries []siteconfig.LocaleEntry, def string, prefixAll bool, v siteconfig.VisitorEntry) (siteconfig.VisitorEntry, error)
	// Invalidate clears the rendered-page cache after settings change.
	Invalidate func(context.Context)
	// RobotsPreview is the /robots.txt a request would get with the given
	// robots settings (Settings > SEO > Robots); nil hides the preview card.
	RobotsPreview func(r *http.Request, rs seo.Robots) string
	// LocaleConvert is the region-tree conversion behind Settings > General >
	// Convert existing region pages; nil answers those pages with 503.
	LocaleConvert localeconv.Service
	// LocaleConvertCandidates is the cheap check behind the "region pages
	// found" notice on General: it reports whether the site looks like a
	// region tree. nil or an error shows no notice.
	LocaleConvertCandidates func(context.Context) (bool, error)
	// BuilderTokens reports whether the live theme opted in to the design
	// tokens (theme.json builder.tokens); nil means no.
	BuilderTokens func() bool
	// BuilderParts lists the layout slots (header, footer, single, archive) the
	// live theme renders parts for (theme.json builder.parts); nil means none.
	BuilderParts func() []string
	// MediaFormats is the Image formats card on Media (owner
	// only); nil hides the card.
	MediaFormats MediaFormatsService
	// PageCache is the rendered-page cache behind Settings > Performance;
	// nil answers that page with 503.
	PageCache PageCacheService
	// Memory is the read-only memory snapshot behind Settings > Performance >
	// Memory; nil answers that page with 503.
	Memory MemoryService
	// SiteAccess is the public site gate (open, coming soon, maintenance,
	// password) behind Settings > Access & security > Site access; nil answers that page with 503.
	SiteAccess SiteAccessService
	// VersionRetention is the version history limit behind Settings > Publishing >
	// Versions and the rule on the versions panel; nil answers that page with
	// 503 and the panel states the default.
	VersionRetention VersionRetentionService
	// Trash is the Trash of entries and media behind Site > Trash and the retention field on
	// Settings > Publishing > Versions; nil answers that page with 503 and hides the field.
	Trash TrashService
	// MediaLimits is the owner's upload size limits behind Settings > Media;
	// nil answers that page with 503.
	MediaLimits MediaLimitsService
	// Review is the review step for changes to published content: the switch
	// behind Settings > Publishing > Entity models > Review and what the editors
	// show about a change waiting for review. Nil answers that page with 503
	// and every editor looks as it does with review off.
	Review ReviewFlow
	// Spam is the spam protection settings behind Settings > Forms > Spam
	// protection; nil answers that page with 503.
	Spam SpamService
	// PublicAPI is the switch behind Settings > Integrations > Public content API; nil answers that page with 503.
	PublicAPI PublicAPISettings
	// MCPSignIn is the switch behind Settings > Integrations > Connected apps; nil answers that page with 503.
	MCPSignIn MCPSignInSettings
	// MCPSignInNoAddress is true when the site has no public base URL: MCP sign-in then
	// answers 404 whatever the switch says, and the Connected apps page says so.
	MCPSignInNoAddress bool
	// MCPConsent is the MCP sign-in store behind the consent page (mcpoauth.Store); nil = page off.
	MCPConsent MCPConsentStore
	// MCPGrants lists and disconnects MCP connections (mcpoauth.Store); nil hides the lists.
	MCPGrants MCPGrantsStore
	// MCPIssuer is the public origin used as the OAuth issuer and audience base; "" = page off.
	MCPIssuer string
	// Comments is the comment store behind the Comments screen and Settings >
	// Comments; nil hides the sidebar item and the cards and answers those
	// pages with 503.
	Comments CommentsService
	// SEO is the SEO settings store behind Settings > SEO; nil answers those
	// pages with 503. Set it only when non-nil.
	SEO SEOService
	// Privacy is the cookie consent settings and choice counts behind Settings >
	// Privacy; nil answers that page with 503.
	Privacy PrivacyService
	// Tracking is the tag manager settings behind Settings > Privacy & tracking > Tracking; nil
	// answers that page with 503.
	Tracking TrackingService
	// LegacyTrackingPlugins names the retired gtm or google-analytics plugins
	// still installed, for a notice on Tracking; nil
	// shows none.
	LegacyTrackingPlugins func(ctx context.Context) []string
	// TrackingNeverLoads returns a predicate: true for a tag category the
	// consent banner does not ask, so a tag of it is never allowed; nil warns
	// about none.
	TrackingNeverLoads func(ctx context.Context) func(category string) bool
	// SiteGraph returns the site-wide Organization + WebSite JSON-LD graph
	// exactly as the public head emits it; nil hides the preview.
	SiteGraph func(r *http.Request) (map[string]any, error)
	// AIFiles returns the built state of /llms.txt and /llms-full.txt for the
	// AI files tab; nil shows both as "Not built yet".
	AIFiles func(ctx context.Context) (AIFilesStatus, error)
	// CrawlerSheet builds the crawler version (Markdown fact sheet) of an
	// entry exactly as the public site would serve it; nil answers the
	// preview with 404.
	CrawlerSheet func(r *http.Request, e *entity.Entity) (string, error)
	// EmailSettings is the SMTP configuration behind Settings > Email and the
	// setup wizard's Email step; nil answers those pages with 503.
	EmailSettings EmailSettingsService
	// EmailLog is the email log behind Settings > Email log and the retention
	// card on Settings > Email; nil answers the log pages with 503 and hides
	// the card.
	EmailLog EmailLogService
	// Fonts and FontsGoogle are the owner fonts behind Colours and fonts >
	// Fonts and the one-off Google Fonts download; nil answers the page with
	// 503 and hides the font pickers. Set them only when non-nil.
	Fonts       FontService
	FontsGoogle GoogleFonts
	// Updates is the automatic-update service behind Settings > Updates and
	// the owner banner; nil renders that page as unavailable and no banner.
	// Set it only when non-nil: a typed nil would defeat the check.
	Updates UpdatesService
	// Stats is the install stats service behind the Usage stats checkbox on
	// Settings > Updates and the one-time owner notice; nil hides both. Set it
	// only when non-nil.
	Stats StatsService
	// CSP is the page protection switch behind the Overview card; nil hides
	// the card. Set it only when non-nil.
	CSP CSPService
	// Overview is the per-user store of ticks, snoozes, dismissals and turn-offs on
	// Overview items; nil means nothing can be marked. Set it only when non-nil.
	Overview OverviewMarks
	// UpdatesUnavailable is why Updates is nil, shown on the page.
	UpdatesUnavailable string
	// Backups is the backup service behind Settings > Backups & recovery > Backups; nil answers
	// that page with 503. Set it only when non-nil.
	Backups BackupsService
	// BackupRestore restores a backup in place from Settings > Backups & recovery > Backups; nil
	// hides the Restore action. Set it only when non-nil and only with Backups.
	BackupRestore BackupRestoreService
	// Offsite is the off-site backup target on Settings > Backups & recovery > Backups; nil hides
	// the card. Set it only when non-nil and only with Backups.
	Offsite OffsiteService
	// BackupKey is the backup encryption setting on Settings > Backups & recovery > Backups; nil
	// hides the card. Set it only when non-nil and only with Backups.
	BackupKey BackupKeyService
	// Hosting is the static export service behind Settings > System > Hosting; nil answers
	// that page as unavailable. Set it only when non-nil.
	Hosting HostingService
	// AgentLogIngest is true when access-log ingest is configured: the ingest endpoint or the
	// access-log tailer.
	AgentLogIngest bool
	// MediaStorage checks that the media object storage is reachable, for the
	// Media storage row of the Site health card; nil (local media) hides the
	// row. It does not depend on Backups.
	MediaStorage MediaStorageProbe
	// Jobs is the scheduled-jobs overview on Settings > Jobs; nil answers that
	// page with 503.
	Jobs JobsService
	// Audit records an owner action in the admin audit log; nil skips it.
	Audit func(ctx context.Context, e AuditEvent)
	// AuditLog reads the audit log back; nil leaves the Audit log page
	// unmounted. Set it only when non-nil.
	AuditLog AuditReader
	// History is the site history behind the History page; nil hides the page
	// and its sidebar item.
	History HistoryReader
	// HistoryRestore previews and applies "Restore this state" on the History
	// page; nil hides the action and leaves its routes unmounted.
	HistoryRestore HistoryRestorer
	// ImportUndo previews and applies the undo of a WordPress import from its job page; nil hides the
	// Undo card and answers 404 on its routes.
	ImportUndo ImportUndoer
	// PreviewSites stores shared preview links to the whole site; nil answers 404 on its pages and hides the top-bar control.
	PreviewSites PreviewSiteStore
	// PreviewPins stores the comments visitors pin on preview sites; nil answers 404 on the comments page and hides the Comments row action.
	PreviewPins PreviewPinStore
	// AsOfLink is the public address that opens the site as it was at at, then
	// next; nil hides "View site on a date" and the "View site here" buttons.
	AsOfLink func(at time.Time, next string) string
	// BranchViewLink is the public address that opens the site on branch id, then next; nil hides "View site" in the branch strip.
	BranchViewLink func(id uuid.UUID, next string) string
	// Branches is the branch store behind the branch switcher and the branch saves; nil turns branches off.
	Branches BranchService
	// AuditRetention saves how long audit entries are kept; nil hides the
	// link and the retention page answers unavailable.
	AuditRetention AuditRetentionService
	Owners         OwnerCreator
	Starter        StarterInstaller
	// Kits lists and applies site kits; nil answers Settings > Kits as unavailable.
	Kits KitService
	// SetupCode gates the first owner; nil disables the wizard's first step.
	SetupCode *SetupCode
	// NeedsSetup reports a fresh install (no users yet); /admin/login then
	// sends visitors to the setup wizard. Nil means never.
	NeedsSetup func(context.Context) bool
	// FlashKey signs the flash cookie (derive it from the server secret).
	FlashKey []byte
	// SiteNameFallback is shown until the site config has a name.
	SiteNameFallback string
	// RateLimit wraps the unauthenticated auth screens; nil means none.
	RateLimit func(http.Handler) http.Handler
	// Growth holds the services of the menus, forms, redirects, dashboards,
	// linking and plugins screens (see growth.go).
	Growth GrowthDeps
	// Content holds the services behind the entity, schema, taxonomy and media
	// screens (v1-11).
	Content ContentDeps
	// People is the person behind each user account: the profile pages and
	// the sign-in profile gate. Nil skips the gate.
	People PeopleStore
	// PersonPath is the public path of a person by slug (the person content
	// type's URL pattern); nil or "" falls back to /author/{slug}.
	PersonPath func(ctx context.Context, slug string) string
	// Import runs the WordPress import wizard (importjob.Manager); nil answers 503.
	Import ImportService
	// Dir, when set, replaces the embedded templates/CSS/JS with files from
	// disk and rebuilds them per request (dev loop, HATAMOTO_ADMIN_DIR).
	Dir string
	// PublicAPIPrefix is the extra public API prefix (PUBLIC_API_PREFIX), empty
	// when only /api/v1/public is served. Form addresses shown in the admin use it.
	PublicAPIPrefix string
	// AppVersion is the running build's version (app.Version, stamped by the
	// Makefile); empty or a development build shows as "dev build".
	AppVersion string
	// Dev turns on the development-only pages (the styleguide, HATAMOTO_DEV=1).
	Dev bool
	// Demo is the public demo mode (HATAMOTO_DEMO=1): a fixed banner, the
	// public login on the sign-in page and the refusals of config.DemoConfig.
	Demo config.DemoConfig

	// PreviewHost is HATAMOTO_PREVIEW_HOST: when set, changeset previews are
	// framed from https://<host> instead of the admin's own origin.
	PreviewHost string
	// AdminPath is the URL prefix every admin route is served under. Empty
	// means DefaultAdminPath; otherwise it is "/" plus one lowercase [a-z0-9-]
	// segment of 1 to 64 characters, not starting or ending with "-". Reserved
	// names and the spec's length rules come in PR 2. Demo mode requires the
	// default.
	AdminPath string
	// Address is the live admin address: its state, the picker's checks and
	// the change itself. Nil hides the address screens (route-table builds).
	Address AddressService
	// Sudo, when set, holds the sudo grants. The server builds one and passes
	// it to every Admin it swaps in, so an owner keeps sudo across a change.
	// Nil means this Admin keeps its own.
	Sudo *SudoStore
}

// DefaultAdminPath is where the admin lives unless Deps.AdminPath says
// otherwise. It is the one place the prefix is spelled out.
const DefaultAdminPath = "/admin"

// Admin holds the parsed templates and assets and the HTTP handlers.
type Admin struct {
	deps    Deps
	kitJobs kitJobs // the wizard's background kit apply (kit_job.go)
	// importKept holds the settings and redirects files an import options
	// form accepted while it refused another file (import_kept.go).
	importKept keptFileStore
	// feedFetch downloads a feed address of the platform import wizard into a
	// temp file (the caller removes it); nil uses the safe fetcher. A test seam.
	feedFetch func(ctx context.Context, addr string) (string, error)
	// clock returns the current time; nil uses time.Now. A test seam for the undo window of a merged branch.
	clock func() time.Time
	// areas and settings are this Admin's secondary-nav areas: the shared
	// ones, unless module pages add Settings sections.
	areas    []*adminArea
	settings *adminArea
	nav      *Nav
	// refreshCommentsNav recounts the Comments sidebar item now; nil without a comment service.
	refreshCommentsNav func()
	// refreshReviewNav recounts the Review sidebar item now; nil without a review flow.
	refreshReviewNav func()
	adminFS          fs.FS
	// adminPath is the normalised URL prefix. It lives on Admin, never on
	// built state, so dev mode rebuilds keep it.
	adminPath string
	// legacy is the old-URL table under adminPath; robotsReturns matches the
	// analytics pages that may carry the robots policy form.
	legacy        []legacyRule
	robotsReturns *regexp.Regexp
	// csrfKey keys the synchronizer tokens (see csrf.go). csrfTokenFn is a
	// test seam that replaces the derivation; nil in production.
	csrfKey     []byte
	csrfTokenFn func(kind, id string) string
	// noFetchMetaLogged is the unix time of the last "no fetch metadata" warning.
	noFetchMetaLogged atomic.Int64
	// speculation is the shell's speculation rules JSON under adminPath, built once.
	speculation template.HTML
	// appVersion is Deps.AppVersion as the shell's colophon shows it.
	appVersion string

	mu      sync.RWMutex
	buildMu sync.Mutex // serialises the first build; see ensureBuilt
	// buildErrOnce logs a permanent (embedded) build error once, not per request.
	buildErrOnce sync.Once
	assets       *Assets
	pages        map[string]*pageSet
	// partials is the layouts and partials with no page parsed in, which
	// RenderPartial runs against.
	partials *pageSet
	loaded   bool // the assets and pages were built (on first use, or at once with a template dir)

	// secrets holds a freshly minted API key between the POST that created it
	// and the one GET that shows it.
	secrets secretStore
	// spentPending holds the ids of pending sign-ins that already finished,
	// so a copied cookie is no use after the real one signed in.
	spentPending spentIDs
	// spentProvider holds the ids of provider sign-in states already used,
	// until they expire.
	spentProvider spentIDs
	// convertReviews holds the plans whose dry run passed until the owner
	// opens the confirm page (see settings_locale_convert.go).
	convertReviews convertReviewStore
	// addrMailed remembers which users were already emailed their admin
	// address on the Done step, so a reload does not send it again.
	addrMailed sync.Map
	// notifyWG tracks the owner emails sent in the background after an address change.
	notifyWG sync.WaitGroup
	// staged holds packages between the permission prompt and its confirmation.
	staged staged
	// bridgeLimit throttles plugin page bridge calls per user and plugin.
	bridgeLimit bridgeLimiter
	// tickets issues the one-time, session-bound frame tickets, and holds the
	// drafts staged for the preview frame (frameticket.go).
	tickets *ticketStore
	// sudo holds password re-confirmation (sudo mode) state.
	sudo sudoState
}

// New parses every template and bundles the assets. A parse failure is
// returned so `serve` refuses to boot rather than 500 on every page.
func New(d Deps) (*Admin, error) {
	adminPath, err := normalizeAdminPath(d.AdminPath)
	if err != nil {
		return nil, err
	}
	d.AdminPath = adminPath
	// The demo refusals in config/demo.go match /admin only; fail closed until
	// they are prefix-aware.
	if d.Demo.Enabled && adminPath != DefaultAdminPath {
		return nil, fmt.Errorf("admin: demo mode needs the default admin path %s, got %q", DefaultAdminPath, adminPath)
	}
	if d.Nav == nil {
		d.Nav = defaultNav(adminPath)
	}
	if d.Dir == "" {
		d.Dir = os.Getenv("HATAMOTO_ADMIN_DIR")
	}
	if d.Sudo == nil {
		d.Sudo = NewSudoStore()
	}
	a := &Admin{deps: d, nav: d.Nav, adminFS: web.Admin(), adminPath: adminPath,
		legacy:        legacyRulesFor(adminPath),
		robotsReturns: robotsReturnsFor(adminPath),
		speculation:   speculationRulesFor(adminPath),
		appVersion:    displayAppVersion(d.AppVersion),
		csrfKey:       deriveCSRFKey(d.FlashKey),
	}
	a.wrapBranchStores()
	a.areas, a.settings = adminAreas, settingsArea
	if len(d.ModulePages) > 0 {
		a.settings = moduleSettingsArea(d.ModulePages)
		a.areas = []*adminArea{a.settings, themeArea, analyticsArea}
	}
	a.sudo.store = &d.Sudo.s
	a.tickets = &ticketStore{key: deriveTicketKey(a.csrfKey), backend: d.FrameTickets, log: a.logger}
	// Plugins is the owner's, and an editor's when a plugin UI admits them.
	d.Nav.update(pluginsID, func(it *NavItem) {
		it.Cap = ""
		it.Visible = func(v viewer) bool {
			return v.Can(authz.ActionPluginManage) || (v.Can(authz.ActionPluginUIAccess) && a.firstUIPlugin(v.Role) != "")
		}
		it.HrefFor = func(v viewer) string {
			if v.Can(authz.ActionPluginManage) {
				return a.url("plugins")
			}
			return a.url("plugins", url.PathEscape(a.firstUIPlugin(v.Role)), "app")
		}
	})
	if d.History != nil {
		d.Nav.update("history", func(it *NavItem) { it.Visible = nil })
	}
	a.wireNavCounts()
	if d.Dir != "" {
		a.adminFS = os.DirFS(d.Dir)
	}
	if d.Dir != "" {
		// A template dir is rebuilt on every request, so a broken tree shows at boot.
		if err := a.build(); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// Nav returns the sidebar registry (plugins register their items on it).
func (a *Admin) Nav() *Nav { return a.nav }

// AuditMCPRevokeFailed records that a person's MCP connections could not be revoked.
const AuditMCPRevokeFailed = "mcp_oauth.revoke_failed"

const msgGrantsNotRevoked = "Connected MCP clients could not be disconnected. Try again, or ask an owner."

// revokeGrants revokes uid's MCP connections. A failure is logged, audited with result
// error and returned, so the caller tells the person; it never blocks the sign-out itself.
func (a *Admin) revokeGrants(r *http.Request, uid uuid.UUID, reason string) error {
	if a.deps.Grants == nil {
		return nil
	}
	_, err := a.deps.Grants.RevokeGrantsForUser(r.Context(), uid)
	if err == nil {
		return nil
	}
	a.logger().Error("revoke mcp connections failed", "reason", reason, "err", err)
	if a.deps.Audit != nil {
		e := signInAuditEvent(r, AuditMCPRevokeFailed, "", "", audit.ResultError, map[string]any{"reason": reason})
		e.Target = uid.String()
		if u := userFrom(r.Context()); u != nil {
			e.ActorID, e.Actor = u.ID, u.Email
		}
		a.deps.Audit(r.Context(), e)
	}
	return err
}

func (a *Admin) logger() *slog.Logger {
	if a.deps.Logger != nil {
		return a.deps.Logger
	}
	return slog.Default()
}

// Mount registers every /admin route on r. Registration order is irrelevant:
// ServeMux picks the most specific pattern.
func (a *Admin) Mount(r *httpx.Group) {
	g := r.Group(a.adminPath, limitImportBody(a.adminPath, a.requestLocalizer), limitConvertBody(a.convertURL(), a.requestLocalizer), a.limitUploadBody, a.limitFormBody, a.guardFor(scopeAdmin))
	g.HandleFunc("GET /_/{path...}", a.serveAssets)
	root := r.Group("", a.guardFor(scopeRoot)) // /auth and /plugin-ui live outside the prefix
	// The previous admin signed in at /auth/login (and /auth/register); old
	// bookmarks and links land on the Go sign-in page.
	root.HandleFunc("GET /auth/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, a.url("login"), http.StatusFound)
	})
	root.HandleFunc("GET /-/edit", a.handleEditLink)
	a.mountPluginUIRoot(root)

	own := g.Group("", secureHeaders, a.demoGuard)
	own.HandleFunc("POST /theme", a.handleTheme)

	// account holds the signed-in user's own-account routes (sign-out, profile, security, sudo); authed adds the
	// write guard for every other screen.
	account := own.Group("", a.RequireSession, a.RequireTwoFactor, a.RequireProfile)
	// content holds the entity, editor and media screens: they ask content.write instead of site.write, and the
	// entity service and the media handlers decide per object.
	content := account.Group("", a.contentGuard, a.branchGuard)
	authed := account.Group("", a.writeGuard, a.branchGuard)
	authed.HandleFunc("GET /", a.handleHome)

	a.mountScreens(own, account, content, authed)
	if a.deps.Dev {
		authed.Group("", a.RequireCan(authz.ActionAdminStyleguide)).HandleFunc("GET /_styleguide", a.handleStyleguide)
	}

	// Lowest precedence: everything else under /admin.
	fallback := a.fallback()
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		g.Handle(m+" /{rest...}", fallback)
	}
}

// mountScreens is where each admin area registers its routes.
func (a *Admin) mountScreens(public, account, content, authed *httpx.Group) {
	limited := public
	if a.deps.RateLimit != nil {
		limited = public.Group("", a.deps.RateLimit)
	}
	a.mountLogin(limited, account)
	a.mountRecovery(limited)
	a.mountAccept(limited)
	a.mountSetup(limited, authed)
	a.mountUsers(authed)
	a.mountProfile(account)
	a.mountSudo(account)
	a.mountMCPConsent(account)
	a.mountPeople(authed)
	a.mountSettings(authed)
	a.mountGrowth(authed)
	a.mountContent(content, authed)
	a.mountComments(authed)
	a.mountGarden(authed)
	a.mountKits(authed)
	a.mountImport(authed)
	a.mountPageEditor(content, public)
	a.mountChangesets(authed, public)
	a.mountHistory(authed)
	a.mountBranches(authed)
	a.mountPreviewSites(authed)
}

// fallback serves unowned /admin paths: a session-gated 404 page.
func (a *Admin) fallback() http.Handler {
	return secureHeaders(legacyRedirectFor(a.legacy, a.RequireSession(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.errorT(w, r, http.StatusNotFound, msgErrNotFound, msgErrNoAddress)
	}))))
}

func (a *Admin) serveAssets(w http.ResponseWriter, r *http.Request) {
	as, pages := a.state()
	if pages == nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	as.Handler().ServeHTTP(w, r)
}

func (a *Admin) handleHome(w http.ResponseWriter, r *http.Request) { a.handleDashboard(w, r) }
