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
   address, the person's name and role, and offers one of two presets.
5. The connection acts as that person. It holds the granted scopes AND the
   person's live role, and never more than either.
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
12. This ADR adds no code. Steps 2 to 6 of #418 implement it.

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
a person who is about to sign in should learn. The SDK in use already ships the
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
document lists the resource and the issuer. The server metadata at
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
exactly. Each must be `https`, or `http` to a loopback host. The client name is
shown as plain text, escaped, and its length is capped. Registration has a
per-address rate limit and a cap on the total number of clients. A client
with no grant for 30 days is purged. The record holds an id, a name and the
redirect addresses, so replacing it later (see Not decided, Q1) is cheap.

### 4. Sign-in and consent screen

`/oauth/authorize` is public. It checks the client, the exact `redirect_uri`,
`response_type=code`, the PKCE challenge, `resource` and `state`. A bad client
or a bad redirect address shows an error page and never redirects. Every other
error goes back to the registered redirect address with an OAuth error code.

A valid request sends the browser to the admin sign-in, with `next` set to the
consent page under the admin address. The admin sign-in accepts only paths
under the admin address as `next`, so the consent page inherits every sign-in
rule with no new sign-in code. The private address is disclosed only to a
person who is about to sign in.

Consent needs a live admin session and is a CSRF-protected POST. The screen
shows the client name, the host of the return address, the person's name and
role, and the choice of preset. Cancel returns `access_denied`. There is no
consent skip in version 1.

### 5. Scope presets

Two presets, chosen on the consent screen:

- "Read only": `read:entities`, `read:media`, `read:seo`, `read:comments`.
- "Read and edit": the same plus `write:entities`, `write:media`,
  `write:menus`, `write:redirects`, `write:terms`, `write:seo`,
  `write:comments`.

A preset never holds `*`, `write:settings`, `write:themes`, forms, reports,
citations or query suites. `read:seo`, `write:seo` and `write:terms` are
owner-only scopes today. A grant made by a person who is not the owner holds
them, and every call that needs them is refused by the live role, exactly as
with a key. The consent screen says so next to the preset. A finer choice per
connection is #419.

### 6. Tokens and lifetimes

Tokens are 32 random bytes, opaque, stored as SHA-256 (as sessions and API
keys are). Access tokens start with `hmo_` and refresh tokens with `hmr_`,
distinct from `nxk_`.

- Authorization code: 60 seconds, single use, bound to the client, the
  redirect address, the PKCE challenge and the resource.
- Access token: 1 hour.
- Refresh token: 30 days from issue, rotated on every use. Reuse of a spent
  refresh token revokes the whole grant and is audited.

Tokens and codes are never logged and never written to the audit.

### 7. Grant and authority

There is one grant per person and client, holding the granted scopes. A second
consent replaces the scopes and revokes the older tokens.

On each call core checks that the token is valid, the grant is not revoked and
the switch is on. It then builds a key-like subject: the granted scopes AND the
person's live role, with the access end date included, AND `apikey.creator.act`
asked as the person. The subject goes through `authz.Can`. Refusals use the
same `forbidden:` texts as keys. The publishing policy and the review rule of
ADR 0016 see the call as an MCP caller, with the grant id as the key id. The
per-grant rate limit reuses the key limiter.

### 8. Audit

The actor is the person's display name, via mcp, and the detail holds the
client name and the grant id. `hatamoto_mcp_audit` gains a nullable `grant_id`
beside `api_key_id`. Connecting, revoking (and by whom) and a refresh-reuse
revoke are admin audit events through `audit.Record` (ADR 0009).

### 9. Revocation

A person revokes their own connections in Account > Connected apps. The owner
sees and revokes all of them in Settings > System > Integrations > Connected
apps. `/oauth/revoke` (RFC 7009) answers 200 for tokens it does not know.

Removing a person, ending their access and "sign out everyone" revoke all of
that person's grants. These use the same hooks that revoke API keys today.
Revocation is immediate: the next request with either token fails. Lowering a
role does not revoke the grant, it narrows the next call. Restoring a role
does not revive a revoked grant.

### 10. The owner switch

"Let people connect MCP clients by signing in" is off by default and sits in
Settings > System > Integrations, beside the API keys and the public API
switch. While it is off:

- the metadata documents, `/oauth/*` and the consent page answer 404;
- the 401 from `/mcp` has no `resource_metadata`;
- tokens of existing grants are refused but kept, so turning the switch on
  again restores them unless they were revoked.

### 11. What stays an API key

`nxk_` keys work at `/mcp` and on the REST API with the switch on or off.
Token verification takes the grant path only for the grant prefixes. Keys
remain the answer for scripts, servers and anything without a browser.

### 12. Storage

Four additive tables hold clients, grants, codes and tokens. The audit table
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
- The private admin address is shown to a person who is about to sign in.

## Security

- Redirect addresses match exactly, and a bad client or redirect never
  redirects.
- PKCE with `S256` is required. `resource` is required and checked against
  this site's `/mcp`.
- The consent POST is CSRF-protected and needs a live admin session.
- Registration, token and revocation requests are rate limited.
- Tokens are hashed at rest and never logged. A spent refresh token that
  comes back revokes the grant.
- The client name is escaped wherever it is shown.
- Every failed check fails closed and issues no token.

## Not decided

Each default below is the most reversible option, and the owner may change it.

- Q1. Client ID Metadata Documents. Default: dynamic registration only.
- Q2. Whether "sign out everyone" revokes grants. Default: yes.
- Q3. Whether consent can be remembered. Default: never skipped.
- Q4. Where the consent page lives. Default: under the admin address.
- Q5. Token prefixes and preset contents. Default: as in Decisions 5 and 6.
- Q6. The per-grant rate limit. Default: the key limiter, keyed by grant id.

## Follow-ups

- Listing in the connector directories of hosted MCP clients, and live tests
  with hosted MCP clients. Both need accounts and sit outside core.
- Client ID Metadata Documents, fetched through `safefetch`.
- Role-scoped connections: [#419](https://github.com/Zen-Labs-Corp/hatamoto/issues/419).
- Implementation, steps 2 to 6 of #418.
