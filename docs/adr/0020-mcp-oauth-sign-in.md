# ADR 0020: Sign-in for MCP clients

Status: accepted (owner may revise)

Extends: [ADR 0010](0010-sign-in-providers.md). The consent screen is one
more consumer of the admin sign-in. There is no new sign-in path.
Extends: [ADR 0013](0013-authorization-interface.md). A connection is a new
key-like subject decided through `authz.Can`.
Extends: [ADR 0016](0016-agent-publishing-policy.md). A grant is an MCP caller
and the publishing policy of ADR 0016 sees it as one.
Extends: [ADR 0017](0017-public-content-api.md). The new paths follow the same
off-by-default model.
Issue: [#418](https://github.com/Zen-Labs-Corp/hatamoto/issues/418), raised in
[#231](https://github.com/Zen-Labs-Corp/hatamoto/issues/231).

## The rules in plain words

1. A person can connect an MCP client to `/mcp` by signing in to the site
   instead of pasting an API key.
2. It is off by default. While it is off, the new paths answer 404 and `/mcp`
   answers as it does today.
3. Sign-in is the admin sign-in (password, passkey, providers). Every sign-in
   rule applies: lockout, second factor, access end date.
4. The person approves on a consent screen. It names the client, the return
   address, the person's name and role, and offers one of two presets. Only
   a person whose role may use MCP clients can approve.
5. The connection acts as that person. It holds the granted scopes AND the
   person's live role, and never more than either. Its scopes are capped at
   what the person held when they approved, so a promotion never widens
   them.
6. A role change, a removal or the end of access takes effect on the next
   request.
7. Writes are audited under the person's name, via mcp, with the client name
   and the grant id.
8. The person and the owner can list and revoke connections. Revoking stops
   both tokens at once.
9. Tokens are opaque random strings, stored as SHA-256 hashes and never
   logged.
10. An access token lasts 1 hour, a refresh token 30 days (rotating), and an
    authorization code 60 seconds (single use).
11. API keys keep working unchanged.
12. Turning the switch on makes the private admin address discoverable
    without signing in (see Security). The owner is told so at the switch.
13. This ADR adds no code. Steps 2 to 6 of #418 implement it.

## Context

Today a person who wants an MCP client to reach the site creates an API key
and pastes it into the client's configuration. That needs an owner, a visit to
Settings and a secret copied by hand. The connector screens of hosted MCP
clients ask for a site address and then expect a sign-in in the browser.

The MCP authorization specification (revision 2025-06-18 and later) builds on
OAuth 2.1. A server tells a client where to sign in with protected-resource
metadata, and the client registers itself and asks for a token.

Core has none of this. `/mcp` accepts only API key bearers, and its 401 carries
no `resource_metadata` pointer, so a client cannot discover how to sign in.
The admin sign-in (ADR 0010) sits behind the private admin address, which only
a person who is about to sign in should learn, and this feature has to hand
it to the browser (see Decision 4). The SDK in use already ships the
pieces for the metadata pointer, and core does not use them yet.

## Decision

### 1. Spec and roles

Core is the authorization server and the resource server, in the same process
(ADR 0002), on one origin: the public base URL. The protocol is OAuth 2.1 with
RFC 9728 (protected-resource metadata), RFC 8414 (server metadata), RFC 7591
(dynamic client registration), RFC 8707 (resource indicators, audience
`<origin>/mcp`) and RFC 7009 (revocation). PKCE with `S256` is the only
method. The grants are `authorization_code` and `refresh_token`. Core is not
an OIDC provider and issues no ID tokens.

### 2. Discovery

A 401 from `/mcp` carries `WWW-Authenticate: Bearer
resource_metadata="<origin>/.well-known/oauth-protected-resource"`. That
document lists the resource and the issuer. The same document is also served at
`/.well-known/oauth-protected-resource/mcp` (RFC 9728 path form), for clients
that probe instead of reading the header. The server metadata also sets
`authorization_response_iss_parameter_supported` to true. The server metadata at
`/.well-known/oauth-authorization-server` lists:

- `authorization_endpoint`: `/oauth/authorize`
- `token_endpoint`: `/oauth/token`
- `registration_endpoint`: `/oauth/register`
- `revocation_endpoint`: `/oauth/revoke`
- `code_challenge_methods_supported`: `["S256"]`
- `grant_types_supported`: `authorization_code`, `refresh_token`
- `token_endpoint_auth_methods_supported`: `["none"]`
- `scopes_supported`: the scopes of the two presets

### 3. Client registration

Registration is dynamic and open to public clients only. The method is `none`
and there is no client secret. `redirect_uris` are stored and matched
exactly, with one exception: the port of an `http://127.0.0.1` or
`http://[::1]` redirect may vary (OAuth 2.1 section 8.4.2, RFC 8252 section
7.3). `localhost` is not accepted as a loopback host, because it can resolve
elsewhere. Each address must be `https` or that loopback `http` form. Private-use
schemes (`vendor-app://cb`) are refused in version 1, which excludes
some desktop clients; Q1 and #419 may revisit it. Fragments are refused. The
client name is shown as plain text, escaped, and its length is capped.

Registration has a per-IP rate limit (the existing limiter, keyed by client
address) and a cap on the total number of clients. A client that never
received a grant is purged after 24 hours. A client with a grant is purged 30
days after its last grant ended or was last used. When the cap is reached,
the oldest never-granted client is evicted instead of refusing the new one, so
a flood cannot lock everyone out. The record holds an id, a name and the
redirect addresses, so replacing it later (see Not decided, Q1) is cheap.

### 4. Sign-in and consent screen

`/oauth/authorize` is public. It checks the client, the `redirect_uri`
(exact, apart from the loopback port), `response_type=code`, the PKCE
challenge and `resource`. `state` is required by this server, which goes
beyond OAuth 2.1 (PKCE already covers it); the response carries `iss`
(RFC 9207). A bad client or a bad redirect address shows an error page and
never redirects. Any other error found before the person has signed in and
seen the consent screen also shows the neutral error page and does not
redirect, because anyone can register a redirect address (RFC 9700 section
4.11.2). Errors go back to the client only from the consent step (Cancel, a
role that cannot connect, an expired pending request), through the 200 page of
the consent POST.

A valid request is stored server-side as a pending authorization request: a
random id, the validated parameters, a life of 10 minutes, one use. Step 2
adds its table, with a total cap and a purge job, because rows are created
without authentication. Nothing else travels through `next`: the client parameters
never pass through the sign-in form or the URL, so the consent page cannot be
reached with parameters that skipped these checks, and `SafeNextFor` (which
drops a `next` over 2048 bytes) cannot cut a long `state`.

Every `/oauth/*` response and the metadata error pages send
`Cache-Control: no-store` (RFC 6749 section 5.1 requires it for token
responses; the authorize page holds a pending request id and the admin
address).

`/oauth/authorize` answers 200 with a neutral page and a "Continue to sign
in" link, not a redirect. This makes the next hop same-site, which the
`SameSite=Strict` admin session cookie needs: a cross-site redirect chain would
not carry it, and a person already signed in would be asked to sign in again
(the `continueSignIn` pattern of `login_provider.go`). The link leads to the
admin sign-in with `next` set to `<admin>/oauth/consent?req=<id>`. The admin
sign-in accepts only paths under the admin address as `next`, so the consent
page inherits every sign-in rule with no new sign-in code.

The link carries the private admin address, so a scanner that registers a
client and calls `/oauth/authorize` learns it. This is accepted as the cost of
the feature (see Security). It is why the switch is off by default and why the
switch help text says it. The request that earns the address needs a
registered client and a valid PKCE request, and every such request is rate
limited and creates a pending row that expires.

Consent needs a live admin session. The consent GET and POST ask
`apikey.creator.act` as the person, the same action a connection is held to on
every call. A person who lacks it (every built-in role holds it today, so
only a module or a custom authorization rule can withhold it) sees a page
saying their role cannot connect MCP clients, and the client receives `access_denied`; no grant is made. The POST is CSRF-protected,
consumes the pending request id once and checks that it is still valid and
that the client still exists (the cap may have evicted it mid-flow), then
mints the code from the stored request and the session user, never from
posted fields. The screen shows the client name, the host of the return
address, the person's name and role, and the choice of preset. Cancel returns
`access_denied`. There is no consent skip in version 1.

The admin CSP has `form-action 'self'`, which Chromium also applies to
redirects after a form post. So the consent POST does not answer with a
redirect to the client. It answers 200 with a page whose link and meta
refresh go to the client's redirect address with the code (or the error), the
same pattern as `continueSignIn`. The CSP is not relaxed, and the page keeps
the admin framing denial (`X-Frame-Options: DENY`, `frame-ancestors 'none'`),
whatever the client. The address is the stored, validated redirect address,
with the query built by URL encoding (`url.Values`: `state`, `code`, `iss`).
Step 4 documents `View.ContinueTo` as no longer same-origin only, and puts
nothing but that address in it. The step-5 browser check (admin-qa) must drive the
whole flow in Chromium, including this hop, because a Go test with no
browser cannot catch a blocked navigation.

### 5. Scope presets

Two presets, chosen on the consent screen:

- "Read only": `read:entities`, `read:media`, `read:seo`, `read:comments`.
- "Read and edit": the same plus `write:entities`, `write:media`,
  `write:menus`, `write:redirects`, `write:terms`, `write:seo`,
  `write:comments`.

The grant stores a preset's scopes only as far as the person held them at
consent: the owner-only scopes are left out when the person is not the owner.
The consent screen says which are left out. The live role still narrows the
grant on every call, and a later promotion does not widen it: the person
connects again and consents to the wider set. A preset never holds `*`, `write:settings`, `write:themes`, forms, reports,
citations or query suites. `read:seo`, `write:seo` and `write:terms` are
owner-only scopes today. A finer choice per connection is #419.

### 6. Tokens and lifetimes

Tokens are 32 random bytes, opaque, stored as SHA-256 (as sessions and API
keys are). Access tokens start with `hmo_` and refresh tokens with `hmr_`,
distinct from `nxk_`.

- Authorization code: 60 seconds, single use, bound to the client, the
  redirect address, the PKCE challenge and the resource. Presenting a used
  code again revokes the tokens already issued from it.
- Access token: 1 hour.
- Refresh token: 30 days from its own issue, rotated on every use, so it is
  sliding: a grant in regular use does not expire, and an unused one ends
  after 30 days. Spent refresh token hashes are kept until the grant ends.
  The previous token of a pair may be presented again for 30 seconds after
  its rotation. It then returns the same new pair, which core keeps in
  process memory only, for those 30 seconds and never on disk (core is one
  process, ADR 0002). So a retry or two parallel refreshes of an honest client
  do not disconnect it, and tokens are never stored readable. If the pair is no
  longer in memory (after a restart), a replay inside the window gets
  `invalid_grant` and does not revoke the grant. Any reuse after the window
  revokes the whole grant and is audited. A replay never creates a second
  refresh chain.
- `/oauth/token` checks `resource` on both grants against the code and the
  grant. Before it issues anything on a refresh it applies the checks of
  Decision 7 (person exists and has access, switch on, grant not revoked,
  client still exists, `apikey.creator.act`), as `/mcp` does.

Tokens and codes are never logged and never written to the audit.

### 7. Grant and authority

There is one grant per person and client, holding the granted scopes. A second
consent replaces the scopes and revokes the older tokens.

On each call, and on each refresh, core checks that the token is valid, the
grant is not revoked, the person still exists with valid access and the switch
is on. It then builds a key-like subject: the granted scopes AND the
person's live role, with the access end date included, AND `apikey.creator.act`
asked as the person. The subject goes through `authz.Can`. Refusals use the
same `forbidden:` texts as keys. The per-grant rate limit reuses the key limiter.

The publishing policy and the review rule of ADR 0016 must see a grant call as
a keyed caller, or they are skipped or fail closed. At HEAD
`agentpolicystate.KeyActor` accepts only `Kind == audit.KindAPIKey` with a
key id, and `Enforce` returns `ErrPolicy` when the subject has a key id but the
actor is not a key actor. Step 3 changes this exactly as follows:

- A new actor kind `audit.KindGrant` is added. Its `KeyID` is the grant id,
  its `ID` is the person and its `Name` is the person's display name.
- `KeyActor` accepts `KindAPIKey` and `KindGrant`, each with a non-empty
  `KeyID`. The authz subject of a grant carries `KeyID` = the grant id, so
  `Enforce` finds a matching actor and applies the policy.
- `agentpolicy.Request` gains a `Subject` field (`key` or `grant`). For a
  grant, `RequestFor` sets it to `grant` and the requester text to
  `mcp-grant:<grant id>`, instead of trimming `api-key:` from the name.
  `Changes(keyID)` for a staged grant change takes the grant id alone,
  because key and grant ids are unique UUIDs and cannot collide. ADR 0016
  allows `Request` to gain fields.
- `audit.KindGrant` is in the public `hatamoto.dev/core/audit` package, so
  sinks and plugins see a new `ActorKind` value. The step-3 changelog says so.

### 8. Audit

The actor is the person's display name, via mcp, and the detail holds the
client name and the grant id. `hatamoto_mcp_audit` gains a nullable `grant_id`
beside `api_key_id`. It is a plain nullable uuid with no foreign key, like
`api_key_id`, so audit rows outlive the grant and the person. A grant row leaves `api_key_id` empty, sets `grant_id`,
and puts the person's display name in `api_key_name` (the column the audit
page shows as the actor). The audit page (`server/admin_audit.go`) filters by
`api_key_id` and lists the "k:" facet from it today. Step 6 changes both to
use `coalesce(api_key_id, grant_id)` so grant rows can be filtered and
listed; until then they show but cannot be filtered. Connecting, revoking (and by whom) and a refresh-reuse
revoke are admin audit events through `audit.Record` (ADR 0009).

### 9. Revocation

A person revokes their own connections in Your profile > Connected apps. The owner
sees and revokes all of them in Settings > Integrations > Connected
apps (step 6 follows this location, not the shorter one in the brief). `/oauth/revoke` (RFC 7009) answers 200 for tokens it does not know. Revoking
either token of a grant revokes the grant, matching rule 8.

Removing a person, ending their access and "sign out everyone" revoke all of
that person's grants. Only two of these have a hook that revokes API keys
today (`RevokeAllForCreator`: the provisioner, `authbridge/provisioner.go`,
and the hourly access job, `server/user_access.go`). The other hooks are
added in step 3, and each calls a new `RevokeGrantsForUser`:

- the provisioner and the access job, beside `RevokeAllForCreator`;
- `handleLogout` with `all=1` (`admin/login.go`), which today calls only
  `Sessions.RevokeAllForUser`;
- the person delete in `admin/users.go`, which also calls only
  `Sessions.RevokeAllForUser`. The grant rows are removed with the person
  (foreign key cascade) after revoking, so a token fails closed either way;
- `signOutOthers` (`admin/profile_security.go`), the path of second-factor
  removal and new recovery codes. Password reset is not decided here (Q2).

Revocation is immediate: the next request with either token fails. Lowering a
role does not revoke the grant, it narrows the next call. Restoring a role
does not revive a revoked grant.

### 10. The owner switch

"Let people connect MCP clients by signing in" is off by default and sits in
Settings > Integrations, beside the API keys and the public API
switch. Its help text says that turning it on makes the private admin address
discoverable without signing in. It also says that turning the switch off
and choosing a new address with `hatamoto admin-url set` restores Layer C.
While it is off:

- the metadata documents, `/oauth/*` and the consent page answer 404;
- the 401 from `/mcp` has no `resource_metadata`;
- tokens of existing grants are refused but kept, so turning the switch on
  again restores them unless they were revoked.

### 11. What stays an API key

`nxk_` keys work at `/mcp` and on the REST API with the switch on or off.
Token verification takes the grant path only for the grant prefixes. The
REST API refuses `hmo_` tokens in version 1, so nobody wires grants into
`restAuditActor`. Keys
remain the answer for scripts, servers and anything without a browser.

### 12. Storage

Five additive tables hold clients, grants, codes, tokens and pending
authorization requests (step 2). The audit table
gets the nullable `grant_id` column. No existing column changes. The rollback
floor is the previous release, which ignores the new tables.

## Alternatives considered

Signed JWT access tokens. Rejected: a role change or a revoke could not take
effect on the next call without a lookup, which gives up what the tokens were
meant to save.

Client ID Metadata Documents only. Deferred: it needs an outbound fetch, and
dynamic registration works with clients today.

A public consent page. Rejected: it would be a second sign-in path, against
ADR 0010.

A separate OAuth library or an external authorization server. Rejected by ADR
0002: core is one binary with no required service.

Reusing API key rows for grants. Rejected: keys are managed by the owner and
are long-lived, and a grant belongs to a person and expires.

## Consequences

- A person without technical help can connect an MCP client with no key.
- A person sees their own list of connections. This is new: API keys stay
  owner-only.
- A role change applies at once with no token rewrite, at the cost of one
  lookup per call, the same as keys.
- The new public paths enter the route golden files, and the new admin pages
  enter the admin route golden file and the authorization catalogue.
- The private admin address is no longer known only to people who sign in.
  Core publishes it to anyone who registers a client and starts a request.
  This removes Layer C of `docs/SECURITY_MODEL.md` (the per-install admin
  address) on every install that turns the switch on. Step 6 adds that
  carve-out to the security model, including that turning the switch off and
choosing a new address with `hatamoto admin-url set` restores Layer C.
- A person who is already signed in sees the consent page after one extra
  click, and a person below the roles that may connect MCP clients sees a
  refusal page.

## Security

- Redirect addresses match exactly, and a bad client or redirect never
  redirects. `/oauth/authorize` never redirects before the person has signed
  in.
- PKCE with `S256` is required. `resource` is required and checked against
  this site's `/mcp`.
- The consent POST is CSRF-protected, needs a live admin session, a role
  that may connect MCP clients, and a pending request id that works once.
  Its response is a 200 page, never a redirect under the admin CSP.
- The admin address is disclosed to a caller that holds a valid registered
  client and a valid PKCE request. The alternative of a public consent page
  was rejected (ADR 0010), and a header check such as `Sec-Fetch-User` can be
  forged, so it is not relied on. The owner accepts this by turning the
  switch on.
- Authority is capped at the scopes held at consent, and a promotion does not
  widen it.
- Registration, token and revocation requests are rate limited.
- Tokens are hashed at rest and never logged. A spent refresh token that
  comes back revokes the grant.
- The client name is escaped wherever it is shown.
- Every failed check fails closed and issues no token.

## Not decided

Each default below is the most reversible option, and the owner may change it.

- Q1. Client ID Metadata Documents. Default: dynamic registration only.
- Q2. Whether "sign out everyone" and password reset revoke grants. Default:
  "sign out everyone", second-factor removal and new recovery codes: yes;
  password reset: yes, once it has a hook.
- Q3. Whether consent can be remembered. Default: never skipped.
- Q4. Where the consent page lives. Default: under the admin address, with
  the address disclosure of Security as its cost.
- Q5. Token prefixes and preset contents. Default: as in Decisions 5 and 6.
- Q6. The per-grant rate limit. Default: the key limiter, keyed by grant id.

## Follow-ups

- Listing in the connector directories of hosted MCP clients, and live tests
  with hosted MCP clients. Both need accounts and sit outside core.
- Client ID Metadata Documents, fetched through `safefetch`.
- Role-scoped connections: [#419](https://github.com/Zen-Labs-Corp/hatamoto/issues/419),
  decided in [ADR 0021](0021-role-scoped-mcp-connections.md).
- Implementation, steps 2 to 6 of #418.
