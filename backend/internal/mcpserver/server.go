// Package mcpserver is the Model Context Protocol endpoint (/mcp): the tools
// an AI agent uses to draft, publish and inspect a site. Every tool calls the
// same internal services as the HTTP API (no HTTP self-calls), is gated by the
// caller's scopes (an API key or, when the owner allows it, a person's sign-in
// access token), and is audit-logged.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"hatamoto.dev/core/authz"
	"hatamoto.dev/core/internal/agentpolicystate"
	"hatamoto.dev/core/internal/agents"
	"hatamoto.dev/core/internal/analytics"
	"hatamoto.dev/core/internal/auditctx"
	hmauth "hatamoto.dev/core/internal/auth"
	"hatamoto.dev/core/internal/authzctx"
	"hatamoto.dev/core/internal/authzsubject"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/mcpoauth"
	"hatamoto.dev/core/internal/media"
	"hatamoto.dev/core/internal/menu"
	"hatamoto.dev/core/internal/redirect"
	"hatamoto.dev/core/internal/seosvc"
	"hatamoto.dev/core/internal/taxonomy"
)

// KeyService validates API keys (auth.APIKeyService).
type KeyService interface {
	ValidateKey(ctx context.Context, plainKey string) (*hmauth.APIKey, error)
	RecordUsage(ctx context.Context, keyID uuid.UUID, ipAddress string) error
}

// Limiter is the per-key rate limiter (middleware.APIKeyRateLimiter).
type Limiter interface {
	Allow(keyID uuid.UUID, rateLimit int) bool
}

// GrantStore verifies MCP sign-in access tokens (mcpoauth.Store).
type GrantStore interface {
	VerifyAccess(ctx context.Context, token string) (mcpoauth.Access, error)
	TouchGrant(ctx context.Context, grantID uuid.UUID) error
}

// Response is an in-process answer of the public site.
type Response struct {
	Status int
	Body   []byte
}

// Deps are the services the tools call. Every field but Limiter is required.
type Deps struct {
	Keys           KeyService
	Limiter        Limiter
	Entities       *entity.Service
	PublicEntities *entity.PostgresPublicRepository
	Media          *media.Service
	Menus          *menu.Service
	Taxonomy       *taxonomy.Service
	Redirects      *redirect.Service
	Crawlers       *agents.StatsRepository
	Referrals      *analytics.Reader
	Traffic        trafficReader
	Conversions    conversionsReader
	Audit          Auditor
	Logger         *slog.Logger

	// Grants verifies sign-in access tokens; nil refuses them.
	Grants GrantStore
	// OAuthEnabled reports the owner switch "Let people connect MCP clients by
	// signing in" (ADR 0020 Decision 10). nil means off: grant tokens are
	// refused and the 401 has no resource_metadata. It is called on every
	// request, so pass a cached read.
	OAuthEnabled func(ctx context.Context) bool

	// ClientIP is the caller's address as the API sees it (trusted-proxy
	// aware). Defaults to the connection's remote address.
	ClientIP func(*http.Request) string
	// PublicOrigin is the site's public origin (scheme://host from
	// PUBLIC_BASE_URL); a browser request carrying an Origin header must
	// match it or one of AllowedOrigins. Requests without Origin (non-browser
	// clients) are always allowed.
	PublicOrigin   string
	AllowedOrigins []string

	// Fetch serves a public GET path in process (sitemaps, llms.txt, pages).
	Fetch func(ctx context.Context, path string) (Response, error)
	// PageURL is the public path of an entity.
	PageURL func(ctx context.Context, e *entity.Entity) string
	// Changed drops cached pages and sitemaps after a write the entity
	// events do not cover (menus, redirects, terms).
	Changed func(ctx context.Context)

	// Duplicator serves entities_duplicate; optional, the tool says so when nil.
	Duplicator interface {
		Duplicate(ctx context.Context, userID, srcID uuid.UUID) (*entity.Entity, error)
	}

	// Comments serves the comments_* tools; optional, the tools say so when nil.
	Comments Comments

	// UserName resolves a person's display name for version history; nil means
	// names show as "Unknown user".
	UserName func(ctx context.Context, id uuid.UUID) (string, bool)

	// SEO and NotFound serve the seo_* tools; both are optional and the tools
	// say so when one is nil.
	SEO      seosvc.Service
	NotFound interface {
		List404Entries(ctx context.Context, p redirect.NotFoundListParams) ([]*redirect.NotFoundEntry, int, error)
	}

	// The builder tools. BuilderEntities defaults to Entities; the others
	// are optional and the tools that need one say so when it is nil.
	BuilderEntities entity.BuilderStore
	// Design resolves the site's design tokens and presets (builder_design).
	Design func(ctx context.Context) (DesignInfo, error)
	// Templates is the section template store (builder_templates_list).
	Templates TemplateStore
	// RenderPage renders a document in the page's context (builder_render).
	RenderPage func(ctx context.Context, req RenderRequest) (RenderResult, error)
}

// Server holds the registered tools.
type Server struct {
	d     Deps
	mcp   *mcp.Server
	specs []toolSpec // every registered tool, for the authz parity test
}

// MaxRequestBodyBytes is the largest MCP request accepted when media files may
// be mediaMaxMB: the file sent as base64 (4/3 of its size) plus 1 MiB of JSON
// framing. A web server in front of Hatamoto must let such a request through.
func MaxRequestBodyBytes(mediaMaxMB int) int64 {
	return int64(mediaMaxMB)*1024*1024/3*4 + 1<<20
}

// New builds the MCP server and returns its HTTP handler (streamable HTTP;
// every request must carry an API key or, when the owner allows it, a sign-in
// access token as "Authorization: Bearer <token>").
func New(d Deps, version string) http.Handler {
	s := &Server{d: d, mcp: mcp.NewServer(&mcp.Implementation{Name: "hatamoto", Version: version}, &mcp.ServerOptions{
		Instructions: "Hatamoto CMS. Create drafts with entities_create, review them, then entities_publish. " +
			"Read schemas_get first to learn which attributes a content type takes.",
	})}
	s.registerContent()
	s.registerInsight()
	s.registerBuilder()
	s.registerSEO()
	s.registerComments()

	// A base64 upload of the largest allowed file (plus JSON framing) must fit.
	// The SDK's DNS-rebinding guard rejects a non-loopback Host on a loopback
	// connection, which is exactly what a reverse proxy on the same machine
	// (Caddy, nginx) produces. Every request needs a secret bearer key that a
	// rebinding page cannot supply, and Origin is checked below instead.
	opts := &mcp.StreamableHTTPOptions{
		DisableLocalhostProtection: true,
		SessionTimeout:             30 * time.Minute,
	}
	if d.Media != nil {
		// Sized from the general limit on purpose: a media upload holds the
		// base64 text and the decoded bytes in memory, so audio and video above
		// it go through the admin uploader or the REST API instead. The handler
		// is built once at boot, so the cap uses the host ceiling; the per-call
		// limit is the effective one (Media.Limits), which never exceeds it.
		opts.MaxRequestBodyBytes = MaxRequestBodyBytes(d.Media.Config().MaxSizeMB)
	}
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.mcp }, opts)
	limited := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key, ok := keyFromContext(r.Context()); ok && s.d.Limiter != nil && !s.d.Limiter.Allow(key.ID, key.RateLimit) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		h.ServeHTTP(w, r)
	})
	plain := auth.RequireBearerToken(s.verify, nil)(limited)
	// The SDK writes resource_metadata only from a static option, so a second
	// wrapper carries it and the switch picks one per request.
	var meta http.Handler
	if u := mcpoauth.ResourceMetadataURL(d.PublicOrigin); u != "" {
		meta = auth.RequireBearerToken(s.verify, &auth.RequireBearerTokenOptions{ResourceMetadataURL: u})(limited)
	}
	return s.checkOrigin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if meta != nil && s.oauthOn(r.Context()) {
			meta.ServeHTTP(w, r)
			return
		}
		plain.ServeHTTP(w, r)
	}))
}

func (s *Server) oauthOn(ctx context.Context) bool {
	return s.d.OAuthEnabled != nil && s.d.OAuthEnabled(ctx)
}

func keyFromContext(ctx context.Context) (*hmauth.APIKey, bool) {
	if info := auth.TokenInfoFromContext(ctx); info != nil {
		k, ok := info.Extra["key"].(*hmauth.APIKey)
		return k, ok
	}
	return nil, false
}

// checkOrigin enforces the MCP spec's Origin rule: a request that names an
// Origin (a browser) must come from the site itself or an allow-listed origin.
func (s *Server) checkOrigin(next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, o := range append([]string{s.d.PublicOrigin}, s.d.AllowedOrigins...) {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o != "" {
			allowed[strings.ToLower(o)] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && !allowed[strings.ToLower(strings.TrimRight(o, "/"))] {
			http.Error(w, "Forbidden: origin not allowed", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// verify turns a bearer token into the calling API key. Revoked, expired and
// orphaned keys fail as in the API's key middleware.
func (s *Server) verify(ctx context.Context, token string, r *http.Request) (*auth.TokenInfo, error) {
	if strings.HasPrefix(token, mcpoauth.AccessPrefix) || strings.HasPrefix(token, mcpoauth.RefreshPrefix) {
		return s.verifyGrant(ctx, token)
	}
	key, err := s.d.Keys.ValidateKey(ctx, token)
	if err != nil || key == nil || !authzsubject.CreatorCanAct(ctx, key) {
		return nil, fmt.Errorf("%w: invalid api key", auth.ErrInvalidToken)
	}
	exp := time.Now().Add(time.Hour)
	if key.ExpiresAt != nil && key.ExpiresAt.Before(exp) {
		exp = *key.ExpiresAt
	}
	scopes := make([]string, len(key.Scopes))
	for i, sc := range key.Scopes {
		scopes[i] = string(sc)
	}
	ip := r.RemoteAddr
	if s.d.ClientIP != nil {
		ip = s.d.ClientIP(r)
	}
	go func(id uuid.UUID, ip string) {
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.d.Keys.RecordUsage(rctx, id, ip)
	}(key.ID, ip)
	return &auth.TokenInfo{Scopes: scopes, Expiration: exp, UserID: key.ID.String(), Extra: map[string]any{"key": key}}, nil
}

var errGrantToken = fmt.Errorf("%w: invalid access token", auth.ErrInvalidToken)

// verifyGrant turns a sign-in access token into an in-memory key of the person
// behind it, so every tool and the key limiter treat it like a key. Every
// refusal is the same fixed error; the token never reaches a log or an error.
func (s *Server) verifyGrant(ctx context.Context, token string) (*auth.TokenInfo, error) {
	res := mcpoauth.Resource(s.d.PublicOrigin)
	if !s.oauthOn(ctx) || s.d.Grants == nil || res == "" {
		return nil, errGrantToken
	}
	a, err := s.d.Grants.VerifyAccess(ctx, token)
	if err != nil {
		if s.d.Logger != nil && !errors.Is(err, mcpoauth.ErrInvalidToken) && !errors.Is(err, mcpoauth.ErrUserGone) {
			s.d.Logger.Warn("mcp grant verify failed", "err", err)
		}
		return nil, errGrantToken
	}
	if a.Resource != res {
		return nil, errGrantToken
	}
	exp := a.Expires
	if limit := time.Now().Add(time.Hour); limit.Before(exp) {
		exp = limit
	}
	uid := a.Person.UserID
	key := &hmauth.APIKey{ID: a.GrantID, Name: grantKeyName(a.ClientName), Scopes: grantScopes(a.Scopes, a.Person.Role),
		RateLimit: hmauth.DefaultRateLimit, ExpiresAt: &exp, IsActive: true, CreatedBy: &uid, CreatorRole: a.Person.Role}
	if !authzsubject.CreatorCanAct(ctx, key) {
		return nil, errGrantToken
	}
	go func(id uuid.UUID) {
		tctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.d.Grants.TouchGrant(tctx, id)
	}(a.GrantID)
	g := &grantCaller{ID: a.GrantID, ClientID: a.ClientID, ClientName: a.ClientName, PersonName: a.Person.Name}
	scopes := make([]string, len(key.Scopes))
	for i, sc := range key.Scopes {
		scopes[i] = string(sc)
	}
	return &auth.TokenInfo{Scopes: scopes, Expiration: exp, UserID: a.GrantID.String(),
		Extra: map[string]any{"key": key, "grant": g}}, nil
}

func keyOf(req *mcp.CallToolRequest) (*hmauth.APIKey, error) {
	if req.Extra != nil && req.Extra.TokenInfo != nil {
		if k, ok := req.Extra.TokenInfo.Extra["key"].(*hmauth.APIKey); ok {
			return k, nil
		}
	}
	return nil, errors.New("unauthenticated")
}

// toolSpec describes one tool and the scope it needs. Read tools carry a read
// scope, so a read-only key can never reach a write tool.
type toolSpec struct {
	name, description string
	scope             hmauth.APIKeyScope
	// action is the authz question asked for every call; scope stays for the
	// refusal text.
	action            authz.Action
	write, idempotent bool
	// destructive marks writes that replace or remove existing content; MCP
	// clients use it to ask the user first.
	destructive bool
	// proposeAction, when set, lets a sign-in connection whose person lacks action
	// but holds this one reach the service, which stages the change when the
	// review gate holds it and refuses it by the role model when not (ADR 0021
	// decision 1, the propose path). API keys ignore it.
	proposeAction authz.Action
}

// register adds a tool: scope check, rate limit, audit and error mapping wrap
// h, which returns the JSON-encodable result.
func register[In any](s *Server, spec toolSpec, h func(ctx context.Context, key *hmauth.APIKey, in In) (any, error)) {
	if spec.action == "" {
		panic("mcpserver: tool " + spec.name + " has no action")
	}
	s.specs = append(s.specs, spec)
	destructive := spec.destructive
	mcp.AddTool(s.mcp, &mcp.Tool{
		Name:        spec.name,
		Description: spec.description,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: !spec.write, IdempotentHint: spec.idempotent, DestructiveHint: &destructive},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		key, err := keyOf(req)
		if err != nil {
			return nil, nil, err
		}
		g := grantOf(req)
		ctx = withGrant(ctx, g)
		var out any
		ok, aerr := authz.Can(ctx, authzsubject.ForKey(key), spec.action, authz.Object{})
		if g != nil && !ok && aerr == nil && spec.proposeAction != "" {
			ok, aerr = authz.Can(ctx, authzsubject.ForKey(key), spec.proposeAction, authz.Object{})
		}
		switch {
		case (aerr != nil || !ok) && g != nil:
			if aerr != nil && s.d.Logger != nil {
				s.d.Logger.Warn("authz check failed", "tool", spec.name, "err", aerr)
			}
			err = grantGateRefusal(ctx, key, spec, aerr)
		case aerr != nil:
			if s.d.Logger != nil {
				s.d.Logger.Warn("authz check failed", "tool", spec.name, "err", aerr)
			}
			err = userErr("forbidden: the %s tool is not allowed for this key", spec.name)
		case !ok && hmauth.OwnerOnlyScope(spec.scope) && key.CreatorRole != "owner":
			err = userErr("forbidden: the %s scope needs a key created by an owner", spec.scope)
		case !ok && !key.HasScope(spec.scope):
			err = userErr("forbidden: the API key lacks the %s scope", spec.scope)
		case !ok:
			err = userErr("forbidden: the %s tool is not allowed for this key", spec.name)
		default:
			// The entity service checks the object with the key's creator and scopes.
			hctx := authzctx.With(ctx, authzsubject.ForKey(key))
			if g != nil && spec.write && liveLimited(ctx, key) {
				hctx = entity.WithLiveLimit(hctx)
			}
			if spec.write {
				hctx = auditctx.With(hctx, callerActor(key, g))
			}
			out, err = h(hctx, key, in)
		}
		s.record(ctx, key, spec.name, auditArgs(in), err)
		if err != nil {
			if g != nil {
				err = grantError(key, err)
			}
			return nil, nil, publicError(s.d.Logger, spec.name, err)
		}
		body, merr := jsonx.Marshal(out)
		if merr != nil {
			return nil, nil, errors.New("internal error")
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}}, nil, nil
	})
}

// userError is an error whose text is safe to show the agent.
type userError struct{ msg string }

func (e userError) Error() string { return e.msg }

func userErr(format string, a ...any) error { return userError{fmt.Sprintf(format, a...)} }

// publicError maps a service error to what the agent sees: known domain
// errors keep their text, anything else is logged and hidden.
func publicError(l *slog.Logger, tool string, err error) error {
	var ue userError
	switch {
	case errors.As(err, &ue):
		return ue
	case errors.Is(err, entity.ErrNotAllowed):
		return userErr("forbidden: %s", err.Error())
	case errors.Is(err, entity.ErrSentForReview):
		// Tools that report it as a result do so before this; the others (builder_apply_ops)
		// refuse with the sentence, since nothing was written and the change waits for a reviewer.
		var sent *entity.SentForReviewError
		errors.As(err, &sent)
		return userErr("pending_review: the change was sent for review (changeset %d) and goes live when a reviewer approves it; nothing is saved yet", sent.ChangesetID)
	case errors.Is(err, agentpolicystate.ErrDenied), errors.Is(err, agentpolicystate.ErrNeedsReview):
		// The agent policy's reason is meant for the agent.
		return userErr("forbidden: %s", err.Error())
	case errors.Is(err, entity.ErrReviewHold):
		// The cause (a policy or database error) goes to the log, not to the agent.
		if l != nil {
			l.Error("mcp tool refused by the review policy", "tool", tool, "error", err)
		}
		return userErr("forbidden: %s", entity.ErrReviewHold.Error())
	case errors.Is(err, entity.ErrReviewPending), errors.Is(err, entity.ErrReviewUnsupported):
		return err
	case errors.Is(err, entity.ErrSchemaNotFound), errors.Is(err, entity.ErrEntityNotFound),
		errors.Is(err, entity.ErrVersionNotFound), errors.Is(err, entity.ErrRestoreInvalid),
		errors.Is(err, entity.ErrSlugAlreadyExists), errors.Is(err, entity.ErrValidationFailed),
		errors.Is(err, entity.ErrParentNotFound), errors.Is(err, entity.ErrParentCycle), errors.Is(err, entity.ErrParentTooDeep),
		errors.Is(err, entity.ErrAuthorNotFound), errors.Is(err, entity.ErrHasChildren),
		errors.Is(err, entity.ErrRejectedByPlugin), errors.Is(err, entity.ErrInvalidStatus),
		errors.Is(err, entity.ErrInvalidDoc), errors.Is(err, entity.ErrPageSectionsRemoved),
		errors.Is(err, menu.ErrMenuNotFound), errors.Is(err, menu.ErrEntityMissing), errors.Is(err, menu.ErrInvalidLocation), errors.Is(err, menu.ErrInvalidLinkType), errors.Is(err, menu.ErrSlugAlreadyExists),
		errors.Is(err, redirect.ErrRedirectNotFound), errors.Is(err, redirect.ErrDuplicateSourcePath),
		errors.Is(err, redirect.ErrInvalidStatusCode), errors.Is(err, redirect.ErrInvalidPattern), errors.Is(err, redirect.ErrUnsafePattern),
		errors.Is(err, media.ErrFileTooLarge), errors.Is(err, media.ErrImageTooLarge), errors.Is(err, media.ErrInvalidMimeType),
		errors.Is(err, media.ErrInvalidSVG), errors.Is(err, media.ErrInvalidFolder),
		errors.Is(err, taxonomy.ErrTermSlugConflict),
		errors.Is(err, ErrCommentNotFound), errors.Is(err, ErrCommentState),
		errors.Is(err, ErrCommentInvalid), errors.Is(err, ErrCommentsUnavailable):
		return err
	}
	if l != nil {
		l.Error("mcp tool failed", "tool", tool, "error", err)
	}
	return errors.New("internal error")
}

func parseID(field, v string) (uuid.UUID, error) {
	id, err := uuid.Parse(v)
	if err != nil {
		return uuid.Nil, userErr("%s must be a UUID", field)
	}
	return id, nil
}
