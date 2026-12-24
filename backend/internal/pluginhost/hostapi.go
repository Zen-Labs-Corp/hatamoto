package pluginhost

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/textproto"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/time/rate"

	"hatamoto.dev/core/internal/changeset"
	"hatamoto.dev/core/internal/email"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/form"
	"hatamoto.dev/core/internal/formlink"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/logutil"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/plugrun"
	"hatamoto.dev/core/internal/pmlink"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/taxonomy"
	"hatamoto.dev/sdk"
)

// Mailer is the slice of the email service mail.send uses.
type Mailer interface {
	IsConfigured() bool
	SendPlugin(ctx context.Context, plugin string, to []string, subject, htmlBody, textBody string, opts email.PluginSendOptions) error
}

// EntityPaths gives the entities.* host functions the public site's view of
// an entity: where it lives and which entity lives at a path. The server
// implements it over the URL registry and the public resolver, so a plugin
// sees exactly the URLs the site serves.
type EntityPaths interface {
	// Path is the canonical public path of ent ("/a/b").
	Path(ctx context.Context, ent *entity.Entity) string
	// Resolve returns the published entity served at path, or
	// entity.ErrEntityNotFound. With localePrefix a leading locale segment
	// ("/xx/about") is read as that locale; without it the path is read as
	// the site language only.
	Resolve(ctx context.Context, path string, localePrefix bool) (*entity.Entity, error)
	// BaseURL is the configured public origin ("" when none is set).
	BaseURL(ctx context.Context) string
}

// TranslationGroups is the slice of the translation group store the
// entities.* host functions use; *entity.GroupStore satisfies it.
type TranslationGroups interface {
	Link(ctx context.Context, ids ...uuid.UUID) (uuid.UUID, error)
	GroupOf(ctx context.Context, id uuid.UUID) (*uuid.UUID, error)
	GroupsFor(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]entity.GroupMember, error)
	Members(ctx context.Context, id uuid.UUID) ([]entity.Member, error)
}

// Services are the core services host functions call. A nil service makes its
// functions fail with "unavailable".
type Services struct {
	Entities *entity.Service
	// EntityWrites serves entities.create/update/delete for the one content type
	// a plugin owns; nil = unavailable. *entity.Service implements it.
	EntityWrites EntityWriter
	Paths        EntityPaths // optional: without it entities carry no path/url and cannot be read by path
	// Groups links translations. Without it translation_of is unavailable and
	// entities carry no translation_group.
	Groups TranslationGroups
	Terms  *taxonomy.Service
	Menus  *menu.Service
	Media  *media.Service
	// MediaAccess reads a media item's access level; nil = every item is public.
	MediaAccess interface {
		Get(ctx context.Context, id uuid.UUID) (entity.Access, error)
	}
	Redirects *redirect.Service
	Forms     *form.Service
	// Comments serves comments.thread/counts/by_author/subtree (approved comments; dead ones per the thread rule); nil = unavailable.
	Comments CommentReader
	// CommentModerator serves the comments.moderate functions; nil = unavailable.
	CommentModerator CommentModerator
	// CommentIdentity serves comments.identity.ensure/revoke; nil = unavailable.
	CommentIdentity CommentIdentity
	// Sealer serves data.seal/data.open; nil = unavailable (no server secret).
	Sealer *Sealer
	// FileLinks signs forms.file_link tokens; nil = unavailable (no server secret).
	FileLinks *formlink.Signer
	// FileLinkAudit records a form.file_link mint: actor the plugin, target the
	// submission id; nil = not recorded.
	FileLinkAudit func(ctx context.Context, plugin string, submission uuid.UUID, detail map[string]any)
	// MediaLinks signs media.sign and media.bundle tokens; nil = unavailable (no server secret).
	MediaLinks *pmlink.Signer
	// MediaBundles stores media.bundle layouts; nil = unavailable.
	MediaBundles MediaBundleStore
	// MediaLinkAudit records a media.sign or media.bundle mint (action, target
	// the first media id or the bundle id); nil = not recorded.
	MediaLinkAudit func(ctx context.Context, plugin, action, target string, detail map[string]any)
	// Audit records a plugin's successful write on the owner-visible audit log; nil = not recorded.
	Audit    func(ctx context.Context, action, target string, detail map[string]any)
	Mail     Mailer
	Settings *SettingsStore
	DB       *PluginDB
	Fetcher  *Fetcher
	// Packages gives packages.inspect its verdict; nil makes it unavailable.
	Packages PackageInspector
	// FetchPerMinute caps one plugin's outbound http.fetch requests per
	// minute; 0 means DefaultFetchPerMinute.
	FetchPerMinute int
	// MailQuotas holds the owner-set mail.send recipients per hour; nil means
	// DefaultMailPerHour for every plugin.
	MailQuotas MailQuotas

	// Run services. A nil one makes the functions that need it unavailable.
	Changesets *changeset.Engine
	Runs       *plugrun.Store
	Uploads    UploadReader
	Site       SiteSource
	// SlugTaken reports whether a published, public entity holds the slug.
	SlugTaken func(ctx context.Context, schema, slug, locale string) (bool, error)
	// PublicEntityIDs and PublicMediaStems say which entities and media files
	// an anonymous visitor can see; the fetch phase of a run reads only those
	// (nil: those reads are unavailable there).
	PublicEntityIDs  func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error)
	PublicMediaStems func(ctx context.Context, stems []string) (map[string]bool, error)
	// LivePath reports whether path is served by live content now; a staged
	// redirect may not start there.
	LivePath func(ctx context.Context, path string) bool
	Blobs    StagedBlobs

	// Events stores the events a plugin emits with events.emit; nil = unavailable.
	Events EventPublisher
}

// DefaultFetchPerMinute is the outbound request cap per plugin.
const DefaultFetchPerMinute = 600

// hostCallTimeout bounds one host function call (the hook call's own deadline
// applies as well).
const hostCallTimeout = 15 * time.Second

// maxHostResultBytes bounds what one host function returns to a guest.
const maxHostResultBytes = 2 << 20

// maxRequestBytes bounds one host call's request. The wasm host enforces the
// same limit; it is repeated here so a call that does not come through it is
// bounded too.
const maxRequestBytes = 1 << 20

// API answers a plugin's hm_call requests. Every call is permission checked
// against the plugin's grants and bound to a deadline.
type API struct {
	svc      Services
	grants   Grants
	manifest func(plugin string) (sdk.Manifest, bool)
	log      *slog.Logger

	// provider names the site's access provider; nil (a rig without a runtime)
	// means there is none, so no plugin reads the body of a gated entry.
	provider func() (AccessProviderInfo, bool)

	// visitor asks the access provider about the visitor of the scoped
	// request (answer, provider name, whether identity may be used);
	// visitorSubject derives the per-plugin subject. Both nil: no provider,
	// no identity.
	visitor        func(ctx context.Context, caller string, cookie func(string) (string, bool)) (sdk.AccessVisitorValue, string, bool)
	visitorSubject func(provider, plugin, subject string) string

	mu       sync.Mutex
	limiters map[string]*pluginLimits
}

type pluginLimits struct {
	log, mail, fetch *rate.Limiter
	writes           *rate.Limiter // entities.* and comments.* writes, one budget
	reads            *rate.Limiter // comments.by_author and comments.subtree, one budget
	links            *mintWindow   // forms.file_link mints
	bundles          *mintWindow   // media.bundle mints

	// Guarded by API.mu.
	quota int   // mail.send recipients per hour the mail limiter was built for
	hour  int64 // unix hour the sent counter belongs to
	sent  int   // recipients mailed in that hour
}

// burstFor is the mail limiter's burst for a quota of n recipients per hour:
// 1/36 of the hour's allowance, between 10 (one call's maximum) and 100.
func burstFor(n int) int { return min(100, max(10, n/36)) }

// NewAPI returns the host-function dispatcher. manifest looks up a loaded
// plugin's manifest.
func NewAPI(svc Services, grants Grants, manifest func(string) (sdk.Manifest, bool), log *slog.Logger) *API {
	if log == nil {
		log = slog.Default()
	}
	return &API{svc: svc, grants: grants, manifest: manifest, log: log, limiters: map[string]*pluginLimits{}}
}

func (a *API) limits(plugin string) *pluginLimits {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.limitsLocked(plugin)
}

// limitsLocked is limits for a caller that holds a.mu.
func (a *API) limitsLocked(plugin string) *pluginLimits {
	l := a.limiters[plugin]
	if l == nil {
		perMin := a.svc.FetchPerMinute
		if perMin <= 0 {
			perMin = DefaultFetchPerMinute
		}
		quota := DefaultMailPerHour
		if a.svc.MailQuotas != nil {
			quota = a.svc.MailQuotas.MailPerHour(plugin)
		}
		l = &pluginLimits{
			log:   rate.NewLimiter(10, 20), // 10 lines/s, burst 20
			mail:  rate.NewLimiter(rate.Limit(quota)/3600, burstFor(quota)),
			quota: quota,
			fetch: rate.NewLimiter(rate.Every(time.Minute/time.Duration(perMin)), min(perMin, 60)),
			// 60 writes per minute, burst 20; fixed, not owner-tunable.
			writes: rate.NewLimiter(rate.Every(time.Second), 20),
			// 30 comment reads per second (1,800 per minute), burst 60; fixed, not owner-tunable.
			reads: rate.NewLimiter(30, 60),
			// 60 mints per minute; fixed.
			links:   &mintWindow{},
			bundles: &mintWindow{},
		}
		a.limiters[plugin] = l
	}
	return l
}

// SetMailQuota applies a new mail.send quota to the plugin's running limiter:
// no restart, and the tokens it holds are kept.
func (a *API) SetMailQuota(plugin string, perHour int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l := a.limitsLocked(plugin)
	l.quota = perHour
	l.mail.SetLimit(rate.Limit(perHour) / 3600)
	l.mail.SetBurst(burstFor(perHour))
}

// MailQuotaState returns the plugin's live quota and the recipients it mailed
// in the current clock hour (counted since this process started).
func (a *API) MailQuotaState(plugin string) (perHour, sentThisHour int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l := a.limitsLocked(plugin)
	if l.hour != time.Now().Unix()/3600 {
		return l.quota, 0
	}
	return l.quota, l.sent
}

type callEnv struct {
	plugin   string
	manifest sdk.Manifest
}

type hostFn struct {
	perm sdk.Permission // "" = always allowed
	run  func(ctx context.Context, a *API, e *callEnv, args jsontext.Value) (any, error)
}

func herr(code, format string, v ...any) *sdk.HostError {
	return &sdk.HostError{Code: code, Message: fmt.Sprintf(format, v...)}
}

// Call implements wasmhost.HostCall.
func (a *API) Call(ctx context.Context, plugin string, in []byte) []byte {
	ctx, cancel := context.WithTimeout(ctx, hostCallTimeout)
	defer cancel()
	res, err := a.dispatch(ctx, plugin, in)
	resp := sdk.CallResponse{OK: err == nil}
	if err == nil {
		b, merr := jsonx.MarshalPinned(res)
		switch {
		case merr != nil:
			err = herr(sdk.ErrInternal, "result not encodable")
		case len(b) > maxHostResultBytes:
			err = herr(sdk.ErrInvalidArgument, "result over %d bytes; ask for less", maxHostResultBytes)
		default:
			resp.Result = b
		}
	}
	if err != nil {
		resp.OK = false
		resp.Error = a.toHostError(plugin, err)
	}
	out, _ := jsonx.MarshalPinned(resp)
	return out
}

func (a *API) toHostError(plugin string, err error) *sdk.HostError {
	var he *sdk.HostError
	switch {
	case errors.As(err, &he):
		return he
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return herr(sdk.ErrTimeout, "call timed out")
	case errors.Is(err, ErrFetchBlocked), errors.Is(err, ErrSQLBlocked):
		return herr(sdk.ErrBlocked, "%s", err.Error())
	case errors.Is(err, ErrRoleUnavailable):
		return herr(sdk.ErrUnavailable, "%s", err.Error())
	case errors.Is(err, changeset.ErrNotOwned):
		return herr(sdk.ErrNotOwned, "object belongs to the owner")
	case errors.Is(err, ErrCommentIdentityUnavailable):
		return herr(sdk.ErrUnavailable, "%s", err.Error())
	case errors.Is(err, ErrCommentNotOwned):
		return herr(sdk.ErrNotOwned, "comment is not on the plugin's content type")
	case errors.Is(err, changeset.ErrNotStaged), errors.Is(err, changeset.ErrExpired):
		return herr(sdk.ErrUnavailable, "%s", err.Error())
	case errors.Is(err, changeset.ErrSingleton), errors.Is(err, changeset.ErrInvalidItem), errors.Is(err, changeset.ErrUnknownKind),
		errors.Is(err, changeset.ErrUnsupportedOp), errors.Is(err, changeset.ErrNoWriter), errors.Is(err, changeset.ErrQuotaExceeded):
		return herr(sdk.ErrInvalidArgument, "%s", err.Error())
	case isNotFound(err):
		return herr(sdk.ErrNotFound, "%s", err.Error())
	case isInvalid(err):
		return herr(sdk.ErrInvalidArgument, "%s", err.Error())
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "42501": // insufficient_privilege: the plugin role may not touch that
			return herr(sdk.ErrBlocked, "database: %s", pe.Message)
		case "25006": // read_only_sql_transaction: a write in a read only transaction
			return herr(sdk.ErrBlocked, "database: read only for this call: %s", pe.Message)
		case "57014": // query_canceled: statement_timeout
			return herr(sdk.ErrTimeout, "database: statement timeout")
		}
		return herr(sdk.ErrInvalidArgument, "database: %s", pe.Message)
	}
	a.log.Error("host function failed", slog.String("plugin", plugin), slog.Any("error", err))
	return herr(sdk.ErrInternal, "internal error")
}

func isNotFound(err error) bool {
	for _, e := range []error{
		entity.ErrEntityNotFound, entity.ErrSchemaNotFound, taxonomy.ErrTermNotFound, menu.ErrMenuNotFound,
		menu.ErrMenuItemNotFound, media.ErrMediaNotFound, redirect.ErrRedirectNotFound, form.ErrFormNotFound,
		form.ErrSubmissionNotFound, changeset.ErrNotFound,
	} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func isInvalid(err error) bool {
	for _, e := range []error{
		entity.ErrValidationFailed, entity.ErrSlugAlreadyExists, entity.ErrInvalidStatus, entity.ErrRejectedByPlugin,
		entity.ErrParentNotFound, entity.ErrParentCycle, entity.ErrParentTooDeep, entity.ErrAmbiguousSlug, entity.ErrAuthorNotFound, entity.ErrHasChildren,
		entity.ErrInvalidDoc, entity.ErrPageSectionsRemoved,
		taxonomy.ErrTermSlugConflict, menu.ErrSlugAlreadyExists, menu.ErrInvalidLinkType, menu.ErrInvalidLocation, menu.ErrInvalidAttrs,
		media.ErrInvalidMimeType, media.ErrFileTooLarge, media.ErrInvalidFile, media.ErrImageTooLarge,
		redirect.ErrDuplicateSourcePath, redirect.ErrInvalidStatusCode, redirect.ErrInvalidPattern, redirect.ErrUnsafePattern,
	} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

func (a *API) dispatch(ctx context.Context, plugin string, in []byte) (any, error) {
	if len(in) > maxRequestBytes {
		return nil, herr(sdk.ErrInvalidArgument, "request too large (over %d bytes)", maxRequestBytes)
	}
	var req sdk.CallRequest
	if err := jsonx.UnmarshalPinned(in, &req); err != nil {
		return nil, herr(sdk.ErrInvalidArgument, "request is not a JSON {fn, args}")
	}
	// Run and changeset functions are new in 0.17 and bounded from the start;
	// the functions that predate them keep their old, looser acceptance.
	if runOnly[req.Fn] || shapeChecked[req.Fn] {
		if err := defaultShape.check(req.Args); err != nil {
			return nil, herr(sdk.ErrInvalidArgument, "arguments: %v", err)
		}
	}
	if repl, gone := removedFns[req.Fn]; gone {
		return nil, herr(sdk.ErrUnavailable, "%s was removed in SDK 0.17; use %s inside a run", req.Fn, repl)
	}
	fn, ok := hostFns[req.Fn]
	if !ok {
		return nil, herr(sdk.ErrUnknownFunction, "no host function %q", req.Fn)
	}
	if fn.perm != "" && !a.grants.Has(plugin, fn.perm) {
		he := herr(sdk.ErrCapabilityDenied, "%s needs the %q permission, which the owner has not granted", req.Fn, fn.perm)
		he.Capability = fn.perm
		return nil, he
	}
	m, ok := a.manifest(plugin)
	if !ok {
		return nil, herr(sdk.ErrUnavailable, "plugin not loaded")
	}
	if err := phaseGate(ctx, req.Fn); err != nil {
		return nil, err
	}
	return fn.run(ctx, a, &callEnv{plugin: plugin, manifest: m}, req.Args)
}

// decodeArgs strictly decodes args into T (unknown fields are an error: a typo
// should not silently do nothing).
func decodeArgs[T any](raw jsontext.Value) (T, error) {
	return decodeArgsWith[T](raw)
}

// decodeArgsWith is decodeArgs plus extra decode options, applied last.
func decodeArgsWith[T any](raw jsontext.Value, extra ...jsonv2.Options) (T, error) {
	var v T
	if len(bytes.TrimSpace(raw)) == 0 {
		return v, nil
	}
	opts := append([]jsonv2.Options{jsonx.PinnedUnmarshal, jsonv2.RejectUnknownMembers(true)}, extra...)
	if err := jsonx.Unmarshal(raw, &v, opts...); err != nil {
		return v, herr(sdk.ErrInvalidArgument, "bad arguments: %v", err)
	}
	return v, nil
}

func parseID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, herr(sdk.ErrInvalidArgument, "bad id %q", s)
	}
	return id, nil
}

func unavailable(what string) error { return herr(sdk.ErrUnavailable, "%s is not available", what) }

func clamp(v, def, max int) int {
	switch {
	case v <= 0:
		return def
	case v > max:
		return max
	}
	return v
}

// HostFunctionsFor returns the names of the host functions a plugin holding
// perms may call (functions that need no permission included), sorted.
func HostFunctionsFor(perms []sdk.Permission) []string {
	var out []string
	for name, f := range hostFns {
		if f.perm == "" || slices.Contains(perms, f.perm) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// hostFns is the table of host functions. Names and permissions are the
// contract documented in docs/PLUGIN_API.md.
var hostFns = map[string]hostFn{
	"permissions":              {run: fnPermissions},
	sdk.FnLog:                  {perm: sdk.PermLog, run: fnLog},
	sdk.FnSettingsGet:          {perm: sdk.PermSettings, run: fnSettingsGet},
	sdk.FnMailSend:             {perm: sdk.PermMailSend, run: fnMailSend},
	sdk.FnHTTPFetch:            {perm: sdk.PermHTTPFetch, run: fnHTTPFetch},
	sdk.FnPackagesInspect:      {perm: sdk.PermPackagesInspect, run: fnPackagesInspect},
	sdk.FnKVGet:                {perm: sdk.PermKV, run: fnKVGet},
	sdk.FnKVSet:                {perm: sdk.PermKV, run: fnKVSet},
	sdk.FnKVDelete:             {perm: sdk.PermKV, run: fnKVDelete},
	sdk.FnKVList:               {perm: sdk.PermKV, run: fnKVList},
	sdk.FnDBQuery:              {perm: sdk.PermDB, run: fnDBQuery},
	sdk.FnDBExec:               {perm: sdk.PermDB, run: fnDBExec},
	sdk.FnEntitiesGet:          {perm: sdk.PermEntitiesRead, run: fnEntitiesGet},
	sdk.FnEntitiesList:         {perm: sdk.PermEntitiesRead, run: fnEntitiesList},
	sdk.FnEntitiesTranslations: {perm: sdk.PermEntitiesRead, run: fnEntitiesTranslations},
	sdk.FnTermsList:            {perm: sdk.PermTermsRead, run: fnTermsList},
	sdk.FnTermsGet:             {perm: sdk.PermTermsRead, run: fnTermsGet},
	sdk.FnMenusList:            {perm: sdk.PermMenusRead, run: fnMenusList},
	sdk.FnMenusGet:             {perm: sdk.PermMenusRead, run: fnMenusGet},
	sdk.FnMediaGet:             {perm: sdk.PermMediaRead, run: fnMediaGet},
	sdk.FnMediaList:            {perm: sdk.PermMediaRead, run: fnMediaList},
	sdk.FnRedirectsList:        {perm: sdk.PermRedirectsRead, run: fnRedirectsList},
	sdk.FnFormsList:            {perm: sdk.PermFormsRead, run: fnFormsList},
	sdk.FnCommentsThread:       {perm: sdk.PermCommentsRead, run: fnCommentsThread},
	sdk.FnCommentsCounts:       {perm: sdk.PermCommentsRead, run: fnCommentsCounts},
	sdk.FnFormsSubmissions:     {perm: sdk.PermFormsRead, run: fnFormsSubmissions},
	sdk.FnFormsFileLink:        {perm: sdk.PermFormsFilesLink, run: fnFormsFileLink},
	sdk.FnMediaSign:            {perm: sdk.PermMediaPrivate, run: fnMediaSign},
	sdk.FnMediaBundle:          {perm: sdk.PermMediaPrivate, run: fnMediaBundle},
	sdk.FnAccessVisitor:        {perm: sdk.PermAccessRead, run: fnAccessVisitor},

	// SDK 0.27 functions (entities.* writes live in hostapi_entitywrite.go, comments.* in hostapi_comments.go).
	sdk.FnEntitiesCreate:    {perm: sdk.PermEntitiesWriteOwn, run: fnEntitiesCreate},
	sdk.FnEntitiesUpdate:    {perm: sdk.PermEntitiesWriteOwn, run: fnEntitiesUpdate},
	sdk.FnEntitiesDelete:    {perm: sdk.PermEntitiesWriteOwn, run: fnEntitiesDelete},
	sdk.FnCommentsMarkDead:  {perm: sdk.PermCommentsModerate, run: fnCommentsMarkDead},
	sdk.FnCommentsRestore:   {perm: sdk.PermCommentsModerate, run: fnCommentsRestore},
	sdk.FnCommentsSetRank:   {perm: sdk.PermCommentsModerate, run: fnCommentsSetRank},
	sdk.FnCommentsSetViewer: {perm: sdk.PermCommentsModerate, run: fnCommentsSetViewer},
	sdk.FnCommentsByAuthor:  {perm: sdk.PermCommentsRead, run: fnCommentsByAuthor},
	sdk.FnCommentsSubtree:   {perm: sdk.PermCommentsRead, run: fnCommentsSubtree},

	// SDK 0.29 functions (hostapi_identity.go).
	sdk.FnCommentsIdentityEnsure: {perm: sdk.PermCommentsIdentity, run: fnCommentsIdentityEnsure},
	sdk.FnCommentsIdentityRevoke: {perm: sdk.PermCommentsIdentity, run: fnCommentsIdentityRevoke},

	// SDK 0.30 functions (hostapi_seal.go).
	sdk.FnDataSeal: {perm: sdk.PermDataSeal, run: fnDataSeal},
	sdk.FnDataOpen: {perm: sdk.PermDataSeal, run: fnDataOpen},
}

func fnPermissions(_ context.Context, a *API, e *callEnv, _ jsontext.Value) (any, error) {
	g := a.grants.Granted(e.plugin)
	if g == nil {
		g = []sdk.Permission{}
	}
	out := map[string]any{"granted": g, "requested": e.manifest.Asked()}
	if slices.Contains(g, sdk.PermMailSend) {
		perHour, _ := a.MailQuotaState(e.plugin)
		out["mail"] = map[string]any{"recipients_per_hour": perHour}
	}
	return out, nil
}

// --- log, settings, mail, fetch ----------------------------------------------

func fnLog(_ context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct{ Level, Message string }](raw)
	if err != nil {
		return nil, err
	}
	if !a.limits(e.plugin).log.Allow() {
		return nil, herr(sdk.ErrRateLimited, "log rate limit (10 lines/s, burst 20)")
	}
	if len(args.Message) > 4<<10 {
		args.Message = args.Message[:4<<10] + "...(truncated)"
	}
	lvl := slog.LevelInfo
	switch args.Level {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	}
	a.log.Log(context.Background(), lvl, args.Message, slog.String("plugin", e.plugin))
	return map[string]any{}, nil
}

func fnSettingsGet(ctx context.Context, a *API, e *callEnv, _ jsontext.Value) (any, error) {
	if a.svc.Settings == nil {
		return nil, unavailable("settings")
	}
	stored, err := a.svc.Settings.Get(ctx, e.plugin)
	if err != nil {
		return nil, err
	}
	if len(e.manifest.SettingsSchema) > 0 {
		stored = MergeDefaults(e.manifest.SettingsSchema, stored)
	}
	return jsontext.Value(stored), nil
}

func fnMailSend(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		To      []string `json:"to"`
		Subject string   `json:"subject"`
		Text    string   `json:"text"`
		HTML    string   `json:"html"`
		// Headers may hold only the list headers; see sdk.MailSendArgs.
		Headers map[string]string `json:"headers"`
		// Private (SDK 0.36) keeps the body out of the email log.
		Private bool `json:"private"`
	}](raw)
	if err != nil {
		return nil, err
	}
	switch {
	case len(args.To) == 0 || len(args.To) > 10:
		return nil, herr(sdk.ErrInvalidArgument, "to: 1 to 10 recipients")
	case args.Subject == "" || len(args.Subject) > 200 || strings.ContainsAny(args.Subject, "\r\n"):
		return nil, herr(sdk.ErrInvalidArgument, "subject: 1 to 200 characters, one line")
	case args.Text == "" && args.HTML == "":
		return nil, herr(sdk.ErrInvalidArgument, "text or html is required")
	case len(args.Text) > 256<<10 || len(args.HTML) > 256<<10:
		return nil, herr(sdk.ErrInvalidArgument, "body over 256 KiB")
	}
	for _, to := range args.To {
		addr, err := mail.ParseAddress(to)
		if err != nil || addr.Address != to {
			return nil, herr(sdk.ErrInvalidArgument, "recipient %q is not a plain address", to)
		}
	}
	list, err := mailListHeaders(args.Headers)
	if err != nil {
		return nil, err
	}
	if a.svc.Mail == nil || !a.svc.Mail.IsConfigured() {
		return nil, unavailable("mail")
	}
	// One token per recipient: the limit bounds the mails a plugin sends,
	// not the calls it makes.
	if ok, quota := a.takeMail(e.plugin, len(args.To)); !ok {
		return nil, herr(sdk.ErrRateLimited, "mail quota (%d recipients per hour) reached", quota)
	}
	if err := a.svc.Mail.SendPlugin(ctx, e.plugin, args.To, args.Subject, args.HTML, args.Text, email.PluginSendOptions{List: list, Private: args.Private}); err != nil {
		if errors.Is(err, email.ErrBadHeader) {
			return nil, herr(sdk.ErrInvalidArgument, "unsafe header value")
		}
		return nil, err
	}
	a.countMail(e.plugin, len(args.To))
	return map[string]any{"sent": len(args.To)}, nil
}

// mailListHeaders turns the headers member of mail.send into validated list
// headers. Only List-Unsubscribe and List-Unsubscribe-Post are allowed
// (names are case-insensitive); values are not echoed in errors.
func mailListHeaders(headers map[string]string) (email.ListHeaders, error) {
	var list email.ListHeaders
	for k, v := range headers {
		var dst *string
		switch textproto.CanonicalMIMEHeaderKey(k) {
		case sdk.HeaderListUnsubscribe:
			dst = &list.Unsubscribe
		case sdk.HeaderListUnsubscribePost:
			dst = &list.UnsubscribePost
		default:
			return list, herr(sdk.ErrInvalidArgument, "headers: %q is not allowed (only List-Unsubscribe and List-Unsubscribe-Post)", logutil.CapField(k))
		}
		if *dst != "" || v == "" {
			return list, herr(sdk.ErrInvalidArgument, "headers: %s given twice or empty", textproto.CanonicalMIMEHeaderKey(k))
		}
		*dst = v
	}
	if err := list.Validate(); err != nil {
		return list, herr(sdk.ErrInvalidArgument, "headers: %v", err)
	}
	return list, nil
}

// takeMail takes n recipients from the plugin's mail limiter and returns the
// quota in force, read under the same lock as the limiter.
func (a *API) takeMail(plugin string, n int) (bool, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l := a.limitsLocked(plugin)
	return l.mail.AllowN(time.Now(), n), l.quota
}

// countMail adds n delivered recipients to the plugin's hour counter.
func (a *API) countMail(plugin string, n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l := a.limitsLocked(plugin)
	if h := time.Now().Unix() / 3600; l.hour != h {
		l.hour, l.sent = h, 0
	}
	l.sent += n
}

func fnHTTPFetch(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	req, err := decodeArgs[FetchRequest](raw)
	if err != nil {
		return nil, err
	}
	f := a.svc.Fetcher
	if f == nil {
		return nil, unavailable("http.fetch")
	}
	if !a.limits(e.plugin).fetch.Allow() {
		return nil, herr(sdk.ErrRateLimited, "http.fetch rate limit for this plugin reached; try again shortly")
	}
	hosts := effectiveHosts(ctx, e.manifest.AllowedHosts)
	if !a.grants.Has(e.plugin, sdk.PermHTTPFetchAny) {
		hosts = withoutWildcard(hosts) // "*" is honoured only with its own grant
	}
	return f.Do(ctx, e.plugin, hosts, req)
}

// --- kv and db ------------------------------------------------------------------

func (a *API) db(ctx context.Context, plugin string) (*PluginDB, error) {
	if a.svc.DB == nil {
		return nil, unavailable("plugin database")
	}
	if err := a.svc.DB.Provision(ctx, plugin); err != nil {
		return nil, err
	}
	return a.svc.DB, nil
}

func checkKVKey(k string) error {
	if k == "" || len(k) > maxKVKeyBytes {
		return herr(sdk.ErrInvalidArgument, "key: 1 to %d bytes", maxKVKeyBytes)
	}
	return nil
}

func fnKVGet(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct{ Key string }](raw)
	if err != nil {
		return nil, err
	}
	if err := checkKVKey(args.Key); err != nil {
		return nil, err
	}
	db, err := a.db(ctx, e.plugin)
	if err != nil {
		return nil, err
	}
	v, found, err := db.KVGet(ctx, e.plugin, args.Key)
	if err != nil {
		return nil, err
	}
	if !found {
		return map[string]any{"found": false}, nil
	}
	return map[string]any{"found": true, "value": jsontext.Value(v)}, nil
}

func fnKVSet(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		Key        string         `json:"key"`
		Value      jsontext.Value `json:"value"`
		TTLSeconds int            `json:"ttl_seconds"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if err := checkKVKey(args.Key); err != nil {
		return nil, err
	}
	if len(args.Value) == 0 || len(args.Value) > maxKVValueBytes || !args.Value.IsValid(jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true)) {
		return nil, herr(sdk.ErrInvalidArgument, "value: JSON of at most %d bytes", maxKVValueBytes)
	}
	if args.TTLSeconds < 0 {
		return nil, herr(sdk.ErrInvalidArgument, "ttl_seconds must not be negative")
	}
	db, err := a.db(ctx, e.plugin)
	if err != nil {
		return nil, err
	}
	return map[string]any{}, db.KVSet(ctx, e.plugin, args.Key, args.Value, time.Duration(args.TTLSeconds)*time.Second)
}

func fnKVDelete(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct{ Key string }](raw)
	if err != nil {
		return nil, err
	}
	if err := checkKVKey(args.Key); err != nil {
		return nil, err
	}
	db, err := a.db(ctx, e.plugin)
	if err != nil {
		return nil, err
	}
	return map[string]any{}, db.KVDelete(ctx, e.plugin, args.Key)
}

func fnKVList(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		Prefix string
		Limit  int
	}](raw)
	if err != nil {
		return nil, err
	}
	db, err := a.db(ctx, e.plugin)
	if err != nil {
		return nil, err
	}
	keys, err := db.KVList(ctx, e.plugin, args.Prefix, clamp(args.Limit, 100, maxKVListLimit))
	if err != nil {
		return nil, err
	}
	return map[string]any{"keys": keys}, nil
}

type sqlArgs struct {
	SQL  string         `json:"sql"`
	Args jsontext.Value `json:"args"`
}

func fnDBQuery(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	in, err := decodeArgs[sqlArgs](raw)
	if err != nil {
		return nil, err
	}
	args, err := DecodeArgs(in.Args)
	if err != nil {
		return nil, herr(sdk.ErrInvalidArgument, "%v", err)
	}
	db, err := a.db(ctx, e.plugin)
	if err != nil {
		return nil, err
	}
	return db.Query(ctx, e.plugin, in.SQL, args...)
}

func fnDBExec(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	in, err := decodeArgs[sqlArgs](raw)
	if err != nil {
		return nil, err
	}
	args, err := DecodeArgs(in.Args)
	if err != nil {
		return nil, herr(sdk.ErrInvalidArgument, "%v", err)
	}
	db, err := a.db(ctx, e.plugin)
	if err != nil {
		return nil, err
	}
	n, err := db.Exec(ctx, e.plugin, in.SQL, args...)
	return map[string]any{"rows_affected": n}, err
}

// --- entities --------------------------------------------------------------------

type entityDTO struct {
	ID         string `json:"id"`
	SchemaSlug string `json:"schema_slug"`
	Slug       string `json:"slug"`
	Locale     string `json:"locale"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Version    int    `json:"version"`
	// TranslationGroup is the id shared by the entity's translations, absent
	// when it has none (or the host has no translation groups).
	TranslationGroup string `json:"translation_group,omitempty"`
	// ParentID is the parent entity, absent for a root row. Path is the
	// canonical public path and URL the same with the public origin in front
	// (just the path while no origin is configured); both are absent when the
	// host has no URL routing.
	ParentID   string         `json:"parent_id,omitempty"`
	Path       string         `json:"path,omitempty"`
	URL        string         `json:"url,omitempty"`
	Attributes jsontext.Value `json:"attributes"`
	// BodyWithheld is true only on a gated entry whose body this plugin does
	// not get: attributes hold the teaser. Absent everywhere else, so a public
	// entry keeps its bytes.
	BodyWithheld bool       `json:"body_withheld,omitempty"`
	PublishedAt  *time.Time `json:"published_at,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at"`
	// Terms is set only for a plugin entitled to it (see termsEntitled). A nil
	// pointer leaves the key out, so every other plugin sees the same bytes as
	// before; a pointer to an empty slice is "terms": [].
	Terms *[]entityTermDTO `json:"terms,omitempty"`
}

type entityTermDTO struct {
	Kind string `json:"kind"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// entityDTOFor is entityDTO for a plugin: the full text of a gated entry goes
// only to the site's access provider, and not in the fetch phase of a run.
// Every other caller, and any doubt (no provider, a second flagged plugin, no
// call environment), gets the teaser. Public entries come back unchanged.
func (a *API) entityDTOFor(ctx context.Context, env *callEnv, e *entity.Entity) entityDTO {
	if a.isAccessProvider(ctx, env) {
		return a.entityDTO(ctx, e)
	}
	gated := entity.AccessOf(e.Attributes).Gated()
	dto := a.entityDTO(ctx, entity.TeaserOf(e))
	dto.BodyWithheld = gated
	return dto
}

// refuseGatedBody refuses a write of body attributes by a plugin that is not
// the access provider when the entry it targets is gated: the plugin read only
// the teaser, so what it writes would replace the body or pass for it. gated
// is asked only when attrs sets a body attribute.
func (a *API) refuseGatedBody(ctx context.Context, env *callEnv, attrs jsontext.Value, gated func() bool) error {
	if len(attrs) == 0 || !entity.WritesBody(attrs) || a.isAccessProvider(ctx, env) || !gated() {
		return nil
	}
	return invalid("content, body, page_doc and page_sections cannot be written to a gated entry: this plugin reads only its teaser (see body_withheld)")
}

// storedGated reports whether the stored entry with this id is gated.
func (a *API) storedGated(ctx context.Context, id uuid.UUID) bool {
	if a.svc.Entities == nil {
		return false
	}
	ent, err := a.svc.Entities.GetEntity(ctx, id)
	return err == nil && entity.AccessOf(ent.Attributes).Gated()
}

// isAccessProvider reports whether env is the one active access provider
// outside the fetch phase of a run.
func (a *API) isAccessProvider(ctx context.Context, env *callEnv) bool {
	if env == nil || !env.manifest.AccessProvider || a.provider == nil || inFetchPhase(ctx) {
		return false
	}
	prov, ok := a.provider()
	return ok && prov.Plugin == env.plugin
}

func (a *API) entityDTO(ctx context.Context, e *entity.Entity) entityDTO {
	if e.Schema == nil {
		if s, err := a.svc.Entities.GetSchema(ctx, e.SchemaID); err == nil {
			e.Schema = s
		}
	}
	dto := entityDTO{
		ID: e.ID.String(), Slug: e.Slug, Locale: e.Locale, Name: e.Name, Status: string(e.Status),
		Version: e.Version, Attributes: entity.DerivedAttributes(e.Attributes), PublishedAt: e.PublishedAt, UpdatedAt: e.UpdatedAt,
	}
	if e.Schema != nil {
		dto.SchemaSlug = e.Schema.Slug
	}
	if e.ParentID != nil {
		dto.ParentID = e.ParentID.String()
	}
	if a.svc.Paths != nil {
		dto.Path = a.svc.Paths.Path(ctx, e)
		dto.URL = dto.Path
		if base := a.svc.Paths.BaseURL(ctx); base != "" {
			dto.URL = strings.TrimRight(base, "/") + dto.Path
		}
	}
	return dto
}

// entityDTOGrouped is entityDTO plus the translation group. A missing field
// always means "ungrouped", so a failed lookup is an error, never a silent
// omission. For create, update and status the write is already committed when
// the lookup runs; the plugin sees internal and can read the entity back.
func (a *API) entityDTOGrouped(ctx context.Context, env *callEnv, e *entity.Entity) (entityDTO, error) {
	dto := a.entityDTOFor(ctx, env, e)
	if a.svc.Groups == nil {
		return dto, nil
	}
	g, err := a.svc.Groups.GroupOf(ctx, e.ID)
	if err != nil {
		a.log.Warn("translation group lookup failed", slog.String("entity_id", e.ID.String()), slog.Any("error", err))
		return entityDTO{}, herr(sdk.ErrInternal, "translation group lookup failed")
	}
	if g != nil {
		dto.TranslationGroup = g.String()
	}
	return dto, nil
}

// optionalID reads an optional entity id argument that may be explicitly null
// (or empty), which means "no parent". set is false when the argument was not
// sent at all.
func optionalID(raw jsontext.Value) (id *uuid.UUID, set bool, err error) {
	if raw == nil {
		return nil, false, nil
	}
	var s *string
	if err := jsonx.UnmarshalPinned(raw, &s); err != nil {
		return nil, true, herr(sdk.ErrInvalidArgument, "parent_id must be a string or null")
	}
	if s == nil || *s == "" {
		return nil, true, nil
	}
	u, err := parseID(*s)
	if err != nil {
		return nil, true, err
	}
	return &u, true, nil
}

func fnEntitiesGet(ctx context.Context, a *API, env *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		ID       string         `json:"id"`
		Slug     string         `json:"slug"`
		Path     string         `json:"path"`
		ParentID jsontext.Value `json:"parent_id"`
		// SchemaSlug narrows a {slug, parent_id} lookup to one schema.
		SchemaSlug string `json:"schema_slug"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Entities == nil {
		return nil, unavailable("entities")
	}
	selectors := 0
	for _, set := range []bool{args.ID != "", args.Path != "", args.Slug != ""} {
		if set {
			selectors++
		}
	}
	if selectors > 1 {
		return nil, herr(sdk.ErrInvalidArgument, "send only one of id, path, or slug")
	}
	if args.Slug == "" && (args.SchemaSlug != "" || len(args.ParentID) > 0) {
		return nil, herr(sdk.ErrInvalidArgument, "parent_id and schema_slug go with slug")
	}
	var ent *entity.Entity
	switch {
	case args.ID != "":
		id, err := parseID(args.ID)
		if err != nil {
			return nil, err
		}
		ent, err = a.svc.Entities.GetEntity(ctx, id)
		if err != nil {
			return nil, err
		}
	case args.Path != "":
		if a.svc.Paths == nil {
			return nil, unavailable("entity paths")
		}
		if !strings.HasPrefix(args.Path, "/") || strings.ContainsAny(args.Path, "?#") {
			return nil, herr(sdk.ErrInvalidArgument, "path must be an absolute url path such as /a/b")
		}
		if ent, err = a.svc.Paths.Resolve(ctx, args.Path, requiresLocale(env)); err != nil {
			return nil, err
		}
	case args.Slug != "":
		parent, set, err := optionalID(args.ParentID)
		if err != nil {
			return nil, err
		}
		if set {
			ent, err = a.svc.Entities.GetEntityByParentSlug(ctx, parent, args.Slug, args.SchemaSlug)
		} else {
			if args.SchemaSlug != "" {
				return nil, herr(sdk.ErrInvalidArgument, "schema_slug needs parent_id (null for a root)")
			}
			ent, err = a.svc.Entities.GetEntityBySlug(ctx, args.Slug)
		}
		if err != nil {
			return nil, err
		}
	default:
		return nil, herr(sdk.ErrInvalidArgument, "id, path, or slug (with an optional parent_id) is required")
	}
	if runSeesOnlyPublished(ctx, ent.Status) {
		return nil, herr(sdk.ErrNotFound, "entity not found")
	}
	if inFetchPhase(ctx) {
		vis, err := a.publicEntities(ctx, []uuid.UUID{ent.ID})
		if err != nil {
			return nil, err
		}
		if !vis[ent.ID] {
			return nil, herr(sdk.ErrNotFound, "entity not found")
		}
	}
	dto, err := a.entityDTOGrouped(ctx, env, ent)
	if err != nil {
		return nil, err
	}
	if a.termsEntitled(env) {
		if err := a.attachTerms(ctx, []*entityDTO{&dto}, []uuid.UUID{ent.ID}); err != nil {
			return nil, err
		}
	}
	return dto, nil
}

// termsEntitled reports whether the calling plugin sees entity terms: its sdk
// range requires 0.20 or later and it holds terms.read. The range is checked
// first so callers without a grant store (unit rigs) never reach it.
func (a *API) termsEntitled(env *callEnv) bool {
	return requiresTerms(env) && a.grants != nil && a.grants.Has(env.plugin, sdk.PermTermsRead)
}

// attachTerms sets Terms on every dto (ids[i] belongs to dtos[i]) with one
// query. A missing key means "not entitled", so a failed lookup is an error,
// never a silent omission.
func (a *API) attachTerms(ctx context.Context, dtos []*entityDTO, ids []uuid.UUID) error {
	if a.svc.Terms == nil {
		return unavailable("terms")
	}
	byEntity, err := a.svc.Terms.TermsForEntities(ctx, ids)
	if err != nil {
		a.log.Warn("entity terms lookup failed", slog.Any("error", err))
		return herr(sdk.ErrInternal, "terms lookup failed")
	}
	for i, dto := range dtos {
		terms := make([]entityTermDTO, 0, len(byEntity[ids[i]]))
		for _, t := range byEntity[ids[i]] {
			terms = append(terms, entityTermDTO{Kind: t.Kind, Slug: t.Slug, Name: t.Name})
		}
		dto.Terms = &terms
	}
	return nil
}

// runSeesOnlyPublished reports whether a read of an entity with this status
// must be refused: inside a run the transform phase reads published content
// only (ADR 0004 s2), so drafts, scheduled and archived entities cannot be
// copied into staged content or out through a later phase.
func runSeesOnlyPublished(ctx context.Context, status entity.EntityStatus) bool {
	_, inRun := RunFrom(ctx)
	return inRun && status != entity.StatusPublished
}

// inFetchPhase reports whether ctx is the fetch phase of a run, the phase that
// can reach the network: its reads see only what an anonymous visitor sees.
func inFetchPhase(ctx context.Context) bool {
	rc, ok := RunFrom(ctx)
	return ok && rc.Phase == sdk.RunPhaseFetch
}

// publicEntities returns which of ids the public site shows.
func (a *API) publicEntities(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	if a.svc.PublicEntityIDs == nil {
		return nil, unavailable("public content")
	}
	return a.svc.PublicEntityIDs(ctx, ids)
}

func fnEntitiesList(ctx context.Context, a *API, env *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		SchemaSlug string                `json:"schema_slug"`
		Status     string                `json:"status"`
		Search     string                `json:"search"`
		Term       *sdk.EntityTermFilter `json:"term"`
		Limit      int                   `json:"limit"`
		Cursor     string                `json:"cursor"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Entities == nil {
		return nil, unavailable("entities")
	}
	filter := &entity.ListEntitiesFilter{Search: args.Search}
	if args.SchemaSlug != "" {
		s, err := a.svc.Entities.GetSchemaBySlug(ctx, args.SchemaSlug)
		if err != nil {
			return nil, err
		}
		filter.SchemaID = &s.ID
	}
	if _, inRun := RunFrom(ctx); inRun {
		if args.Status != "" && args.Status != string(entity.StatusPublished) {
			return nil, herr(sdk.ErrInvalidArgument, "a run reads published entities only")
		}
		args.Status = string(entity.StatusPublished)
	}
	if args.Status != "" {
		st := entity.EntityStatus(args.Status)
		if !entity.ValidStatus(st) {
			return nil, herr(sdk.ErrInvalidArgument, "status %q", args.Status)
		}
		filter.Status = &st
	}
	if args.Term != nil {
		// Unlike the terms.* functions this one is not gated by the dispatcher,
		// so the grant is checked here.
		if a.grants == nil || !a.grants.Has(env.plugin, sdk.PermTermsRead) {
			he := herr(sdk.ErrCapabilityDenied, "the term filter needs %s", sdk.PermTermsRead)
			he.Capability = sdk.PermTermsRead
			return nil, he
		}
		if !taxonomy.ValidKind(args.Term.Kind) {
			return nil, herr(sdk.ErrInvalidArgument, "term kind %q", args.Term.Kind)
		}
		if a.svc.Terms == nil {
			return nil, unavailable("terms")
		}
		t, err := a.svc.Terms.GetTermBySlug(ctx, args.Term.Kind, args.Term.Slug)
		if errors.Is(err, taxonomy.ErrTermNotFound) {
			return map[string]any{"items": []any{}, "next_cursor": (*string)(nil)}, nil
		}
		if err != nil {
			return nil, err
		}
		filter.TermID, filter.TermExact = &t.ID, true
	}
	page := &entity.KeysetPage{Limit: clamp(args.Limit, 50, entity.MaxListLimit), Direction: "next"}
	if args.Cursor != "" {
		page.Cursor = &args.Cursor
	}
	res, err := a.svc.Entities.ListEntities(ctx, filter, page)
	if err != nil {
		return nil, err
	}
	if inFetchPhase(ctx) && len(res.Items) > 0 {
		ids := make([]uuid.UUID, len(res.Items))
		for i, it := range res.Items {
			ids[i] = it.ID
		}
		vis, err := a.publicEntities(ctx, ids)
		if err != nil {
			return nil, err
		}
		res.Items = slices.DeleteFunc(res.Items, func(e *entity.Entity) bool { return !vis[e.ID] })
	}
	var groups map[uuid.UUID]entity.GroupMember
	if a.svc.Groups != nil && len(res.Items) > 0 {
		ids := make([]uuid.UUID, 0, len(res.Items))
		for _, it := range res.Items {
			ids = append(ids, it.ID)
		}
		if groups, err = a.svc.Groups.GroupsFor(ctx, ids); err != nil {
			a.log.Warn("translation group lookup failed", slog.Any("error", err))
			return nil, herr(sdk.ErrInternal, "translation group lookup failed")
		}
	}
	items := make([]entityDTO, 0, len(res.Items))
	for _, it := range res.Items {
		dto := a.entityDTOFor(ctx, env, it)
		if g, ok := groups[it.ID]; ok {
			dto.TranslationGroup = g.Group.String()
		}
		items = append(items, dto)
	}
	if len(items) > 0 && a.termsEntitled(env) {
		ptrs := make([]*entityDTO, len(items))
		ids := make([]uuid.UUID, len(items))
		for i := range items {
			ptrs[i], ids[i] = &items[i], res.Items[i].ID
		}
		if err := a.attachTerms(ctx, ptrs, ids); err != nil {
			return nil, err
		}
	}
	return map[string]any{"items": items, "next_cursor": res.NextCursor}, nil
}

// localeRequiredSince is the first SDK version whose plugins must name the
// locale of the entities they create.
const localeRequiredSince = "0.15.0"

// termsRequiredSince is the first SDK version whose plugins get entity terms.
const termsRequiredSince = "0.20.0"

// requiresLocale reports whether the calling plugin was built for SDK 0.15 or
// later only. Older plugins keep the site language as the default.
func requiresLocale(env *callEnv) bool {
	return envRequires(env, localeRequiredSince)
}

// requiresTerms reports whether the calling plugin was built for SDK 0.20 or
// later only. Older plugins never see entity terms.
func requiresTerms(env *callEnv) bool {
	return envRequires(env, termsRequiredSince)
}

func envRequires(env *callEnv, since string) bool {
	if env == nil {
		return false
	}
	return rangeRequires(env.manifest.SDK, append(slices.Clone(sdk.CompatibleWith), sdk.Version), since)
}

// rangeRequiresLocale reports whether rng admits some version in compatible
// at or after localeRequiredSince and none before it.
func rangeRequiresLocale(rng string, compatible []string) bool {
	return rangeRequires(rng, compatible, localeRequiredSince)
}

// rangeRequires reports whether rng admits some version in compatible at or
// after since and none before it.
func rangeRequires(rng string, compatible []string, since string) bool {
	admitsNew := false
	for _, v := range compatible {
		ok, err := sdk.Satisfies(v, rng)
		if err != nil {
			return false
		}
		if !ok {
			continue
		}
		if older, _ := sdk.Satisfies(v, "<"+since); older {
			return false
		}
		admitsNew = true
	}
	return admitsNew
}

type translationDTO struct {
	ID     string `json:"id"`
	Locale string `json:"locale"`
	Status string `json:"status"`
	Path   string `json:"path,omitempty"`
}

// fnEntitiesTranslations lists the members of an entity's translation group
// (the entity itself included), ordered by locale. It reads each member once
// to place it, so a group costs one query per member.
func fnEntitiesTranslations(ctx context.Context, a *API, _ *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		ID string `json:"id"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Entities == nil {
		return nil, unavailable("entities")
	}
	if a.svc.Groups == nil {
		return nil, unavailable("translations")
	}
	id, err := parseID(args.ID)
	if err != nil {
		return nil, err
	}
	members, err := a.svc.Groups.Members(ctx, id)
	if err != nil {
		return nil, err
	}
	out := []translationDTO{}
	if _, inRun := RunFrom(ctx); inRun { // published members only, and only for a published entity
		members = slices.DeleteFunc(members, func(m entity.Member) bool { return m.Status != string(entity.StatusPublished) })
		if inFetchPhase(ctx) && len(members) > 0 {
			ids := make([]uuid.UUID, len(members))
			for i, m := range members {
				ids[i] = m.ID
			}
			vis, err := a.publicEntities(ctx, ids)
			if err != nil {
				return nil, err
			}
			members = slices.DeleteFunc(members, func(m entity.Member) bool { return !vis[m.ID] })
		}
		if !slices.ContainsFunc(members, func(m entity.Member) bool { return m.ID == id }) {
			return nil, herr(sdk.ErrNotFound, "entity not found")
		}
	}
	if len(members) < 2 {
		return out, nil
	}
	for _, m := range members {
		dto := translationDTO{ID: m.ID.String(), Locale: m.Locale, Status: m.Status}
		if a.svc.Paths != nil {
			ent, err := a.svc.Entities.GetEntity(ctx, m.ID)
			if err != nil {
				return nil, err
			}
			if ent.Schema == nil {
				if ent.Schema, err = a.svc.Entities.GetSchema(ctx, ent.SchemaID); err != nil {
					return nil, err
				}
			}
			dto.Path = a.svc.Paths.Path(ctx, ent)
		}
		out = append(out, dto)
	}
	slices.SortStableFunc(out, func(x, y translationDTO) int { return strings.Compare(x.Locale, y.Locale) })
	return out, nil
}

// --- terms ----------------------------------------------------------------------

func fnTermsList(ctx context.Context, a *API, _ *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		Kind, Search string
		Limit        int
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Terms == nil {
		return nil, unavailable("terms")
	}
	res, err := a.svc.Terms.ListTerms(ctx, args.Kind, args.Search, 1, clamp(args.Limit, 100, 500))
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": res.Items, "total": res.Total}, nil
}

func fnTermsGet(ctx context.Context, a *API, _ *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct{ Kind, Slug string }](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Terms == nil {
		return nil, unavailable("terms")
	}
	return a.svc.Terms.GetTermBySlug(ctx, args.Kind, args.Slug)
}

// --- menus ----------------------------------------------------------------------

func fnMenusList(ctx context.Context, a *API, _ *callEnv, _ jsontext.Value) (any, error) {
	if a.svc.Menus == nil {
		return nil, unavailable("menus")
	}
	items, err := a.svc.Menus.ListMenus(ctx)
	return map[string]any{"items": items}, err
}

func fnMenusGet(ctx context.Context, a *API, _ *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct{ Slug string }](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Menus == nil {
		return nil, unavailable("menus")
	}
	m, err := a.svc.Menus.GetMenuBySlug(ctx, args.Slug)
	if err != nil {
		return nil, err
	}
	return a.svc.Menus.GetMenuWithItems(ctx, m.ID)
}

// --- media ----------------------------------------------------------------------

type mediaDTO struct {
	ID        string  `json:"id"`
	Filename  string  `json:"filename"`
	MimeType  string  `json:"mime_type"`
	FileSize  int64   `json:"file_size"`
	PublicURL *string `json:"public_url,omitempty"`
	Width     *int    `json:"width,omitempty"`
	Height    *int    `json:"height,omitempty"`
	AltText   *string `json:"alt_text,omitempty"`
	Caption   *string `json:"caption,omitempty"`
	Credit    *string `json:"credit,omitempty"`
	// Access is set for a gated item (SDK 0.32); such an item carries no public_url.
	Access *mediaAccessDTO `json:"access,omitempty"`
}

type mediaAccessDTO struct {
	Level string   `json:"level"`
	Tiers []string `json:"tiers,omitempty"`
}

// mediaDTOFor is toMediaDTO with the item's access level: a gated item (or one
// whose level cannot be read) shows its level and no public_url.
func (a *API) mediaDTOFor(ctx context.Context, m *media.Media) mediaDTO {
	d := toMediaDTO(m)
	if a.svc.MediaAccess == nil {
		return d
	}
	acc, err := a.svc.MediaAccess.Get(ctx, m.ID)
	if err == nil && !acc.Gated() {
		return d
	}
	d.PublicURL = nil
	d.Access = &mediaAccessDTO{Level: string(entity.LevelUnknown)}
	if err == nil {
		d.Access = &mediaAccessDTO{Level: string(acc.Level), Tiers: acc.Tiers}
	}
	return d
}

func toMediaDTO(m *media.Media) mediaDTO {
	return mediaDTO{ID: m.ID.String(), Filename: m.OriginalFilename, MimeType: m.MimeType, FileSize: m.FileSize,
		PublicURL: m.PublicURL, Width: m.Width, Height: m.Height, AltText: m.AltText, Caption: m.Caption, Credit: m.Credit}
}

// seesPrivateMedia reports whether plugin may see items of private folders in
// media.get and media.list: it holds media.private (media.read is the
// function's own permission), and the call is not in a run's fetch phase.
func (a *API) seesPrivateMedia(ctx context.Context, plugin string) bool {
	return !inFetchPhase(ctx) && a.grants != nil && a.grants.Has(plugin, sdk.PermMediaPrivate)
}

func fnMediaGet(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct{ ID string }](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Media == nil {
		return nil, unavailable("media")
	}
	id, err := parseID(args.ID)
	if err != nil {
		return nil, err
	}
	m, err := a.svc.Media.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.Private && !a.seesPrivateMedia(ctx, e.plugin) {
		return nil, herr(sdk.ErrNotFound, "media not found")
	}
	if inFetchPhase(ctx) {
		vis, err := a.publicMedia(ctx, []*media.Media{m})
		if err != nil {
			return nil, err
		}
		if len(vis) == 0 {
			return nil, herr(sdk.ErrNotFound, "media not found")
		}
	}
	return a.mediaDTOFor(ctx, m), nil
}

// publicMedia keeps the media files a public page references.
func (a *API) publicMedia(ctx context.Context, items []*media.Media) ([]*media.Media, error) {
	if a.svc.PublicMediaStems == nil {
		return nil, unavailable("public media")
	}
	stems := make([]string, 0, len(items))
	for _, m := range items {
		if s := strings.TrimSuffix(m.Filename, path.Ext(m.Filename)); s != "" {
			stems = append(stems, s)
		}
	}
	vis, err := a.svc.PublicMediaStems(ctx, stems)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(m *media.Media) bool { return !vis[strings.TrimSuffix(m.Filename, path.Ext(m.Filename))] }), nil
}

func fnMediaList(ctx context.Context, a *API, e *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		Search, Folder string
		MimeType       string `json:"mime_type"`
		Limit, Offset  int
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Media == nil {
		return nil, unavailable("media")
	}
	res, err := a.svc.Media.List(ctx, &media.ListMediaFilter{Search: args.Search, Folder: args.Folder, MimeType: args.MimeType,
		IncludePrivate: a.seesPrivateMedia(ctx, e.plugin)},
		media.ClampListLimit(args.Limit), max(args.Offset, 0))
	if err != nil {
		return nil, err
	}
	if inFetchPhase(ctx) {
		if res.Items, err = a.publicMedia(ctx, res.Items); err != nil {
			return nil, err
		}
	}
	items := make([]mediaDTO, 0, len(res.Items))
	for _, m := range res.Items {
		items = append(items, a.mediaDTOFor(ctx, m))
	}
	return map[string]any{"items": items, "total": res.Total}, nil
}

// --- redirects ------------------------------------------------------------------

func fnRedirectsList(ctx context.Context, a *API, _ *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		Search  string
		Page    int
		PerPage int `json:"per_page"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Redirects == nil {
		return nil, unavailable("redirects")
	}
	items, total, err := a.svc.Redirects.ListRedirects(ctx, redirect.RedirectListParams{
		Search: args.Search, Page: clamp(args.Page, 1, 1_000_000), PerPage: clamp(args.PerPage, 50, 200)})
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": items, "total": total}, nil
}

// --- forms ----------------------------------------------------------------------

func fnFormsList(ctx context.Context, a *API, _ *callEnv, _ jsontext.Value) (any, error) {
	if a.svc.Forms == nil {
		return nil, unavailable("forms")
	}
	forms, err := a.svc.Forms.ListForms(ctx, "")
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(forms))
	for _, f := range forms {
		items = append(items, map[string]any{"id": f.ID, "name": f.Name, "slug": f.Slug, "status": f.Status, "fields": f.Fields})
	}
	return map[string]any{"items": items}, nil
}

func fnFormsSubmissions(ctx context.Context, a *API, _ *callEnv, raw jsontext.Value) (any, error) {
	args, err := decodeArgs[struct {
		FormSlug string `json:"form_slug"`
		Limit    int
		Offset   int
	}](raw)
	if err != nil {
		return nil, err
	}
	if a.svc.Forms == nil {
		return nil, unavailable("forms")
	}
	f, err := a.svc.Forms.GetFormBySlug(ctx, args.FormSlug)
	if err != nil {
		return nil, err
	}
	subs, total, err := a.svc.Forms.ListSubmissions(ctx, f.ID, &form.ListSubmissionsParams{
		Limit: clamp(args.Limit, 50, 200), Offset: max(args.Offset, 0)})
	if err != nil {
		return nil, err
	}
	// Visitor metadata (IP address, user agent) is never handed to plugins.
	items := make([]map[string]any, 0, len(subs))
	for _, s := range subs {
		items = append(items, map[string]any{"id": s.ID, "status": s.Status, "data": s.Data, "created_at": s.CreatedAt})
	}
	return map[string]any{"items": items, "total": total}, nil
}
