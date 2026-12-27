# ADR 0021: Role-scoped MCP connections

Status: accepted (owner may revise)

Extends: [ADR 0020](0020-mcp-oauth-sign-in.md). A sign-in connection acts as
the person; this ADR sets what it may do for each role.
Extends: [ADR 0013](0013-authorization-interface.md). The limit is one more
question asked through `authz.Can`.
Extends: [ADR 0011](0011-review-policy.md) and
[ADR 0016](0016-agent-publishing-policy.md). Live changes go through the
site's review rule and the publishing policy as today; the stricter wins.
Issue: [#419](https://github.com/Zen-Labs-Corp/hatamoto/issues/419), raised in
[#231](https://github.com/Zen-Labs-Corp/hatamoto/issues/231).

## The rules in plain words

1. Any person whose role may use MCP clients can connect one by signing in
   (ADR 0020). This ADR does not change who may connect.
2. A connection publishes or takes content offline only when its person may
   decide reviews. With the built-in roles: Owner, Editor and Reviewer may;
   Author, Contributor and Read-only may not.
3. Such a limited connection may create drafts and edit the drafts its role
   allows.
4. Its changes to live content wait for review when the site has a review
   rule. When nothing holds the change, it is refused and the message says
   the site has no review step.
5. Tools are never hidden. `tools/list` is the same for every role; a tool
   the person cannot use is refused when it is called.
6. A refusal names the role and says what to do next. API key texts stay as
   they are.
7. The two presets stay. The role narrows the connection on every call.
8. A role change narrows the next call (ADR 0020 decision 9).
9. The admin rights of every role are unchanged; only MCP connections are
   limited. API keys are unchanged.
10. This ADR adds no code. Steps 2 to 4 of #419 implement it.

## Context

ADR 0020 lets a person connect an MCP client by signing in. The connection
acts as that person. It holds the granted scopes and the person's live role,
and never more than either. Consent drops the owner-only scopes, and a role
change takes effect on the next request.

The premise of the issue, that only editors and above can connect, is stale
for sign-in: every built-in role holds the right to create keys, so every
built-in role may connect (ADR 0020 decision 4). The question is what such a
connection may do.

What is missing:

- No decision on whether an Author connection may publish. The role model
  lets an Author publish own entries, while the issue asks for "never
  publish".
- Refusals for sign-in connections reuse the API key texts, which talk about
  a key and its scopes, not about the person's role.
- The consent screen has one description for every role.
- The tests that pin Author, Contributor, Reviewer and Read-only behaviour
  run through API keys. Sign-in connections are tested for Owner and Editor
  only.
- The MCP guide has no table of what each role can do.

This ADR settles the first two and the tool behaviour behind them. Steps 3 and
4 of #419 cover the consent copy and the docs.

## Decision

### 1. Publishing from a connection

A sign-in connection may publish, take content offline, or write live content
directly only when its person may decide reviews. The check is
`authz.Can` with the subject built from the person and the live role, for the
action `entity.review.decide`. An error from the check counts as "may not":
it fails closed.

With the built-in roles the result is: Owner, Editor and Reviewer are not
limited, which is the behaviour today. Author, Contributor and Read-only are
limited.

The limit covers `entities_publish` and `entities_unpublish`. Unpublish
changes what the public sees and cannot be staged as an edit, which is how
ADR 0016 section 2 treats it too. Scheduling is not an MCP tool.

The question is asked as the person, not by role id. ADR 0013 makes
`authz.Can` the only authority, and a module may replace the authorizer or
add roles, so a list of role ids in core would drift. The question also
matches the reason for the limit: a limited person proposes, and someone who
may decide approves.

No new authz action is added, so the action catalogue and the route golden
files do not change. The limit sits beside the review rule and the ADR 0016
policy; the stricter wins, and a policy Allow never lifts it. It is checked
before the tool runs, so a refused call writes nothing. The admin rights of an
Author, who may publish own entries in the admin, are unchanged.

### 2. Live content without a review step

For a limited connection, a write to a published or scheduled entry goes to
the review gate as it does today. The writes are `entities_update`,
`entities_restore`, `builder_apply_ops` and a move under another parent in
`entities_reorder`.

- Held by the review rule: the change is staged as `pending_review` with its
  changeset. The requester is the person. Someone who may decide approves it;
  nobody decides their own change (ADR 0011).
- Not held, because the site has no review rule or the rule lets the change
  through: the call is refused and fails closed, like rule 4 of ADR 0016.

The no-review-step text is used only when the person could request review of
that entry. Otherwise the normal role refusal applies. Draft writes are not
affected. Blocks, theme parts and persons keep their own rules.

### 3. Tools are refused, not hidden

`tools/list` is the same for every role and every connection. A tool the
person cannot use is refused when it is called, with the text of decision 4.
Hiding a tool would make it vanish without a reason and would differ per role
in what MCP clients cache.

### 4. Refusal wording

These texts apply to sign-in connections only. `<Label>` is the display name
of the live role; an unknown role shows its id.

| Case | Text |
|---|---|
| Role model refuses | `forbidden: your role (<Label>) cannot <verb>. <next step>`, for example `forbidden: your role (Contributor) cannot publish. Ask an editor or reviewer to publish it.` |
| Owner-only scope | `forbidden: your role (<Label>) cannot <verb>. This needs an owner.`, for example `... cannot change SEO settings. This needs an owner.` |
| Limit, the role may do it in the admin | `forbidden: your role (<Label>) cannot publish through an MCP client. Publish it in the admin, or ask an editor.` |
| Limit, live edit with no review step | `forbidden: your role (<Label>) cannot change live content directly, and this site has no review step. Ask an editor.` |
| The preset lacks the scope | `forbidden: this connection was approved as Read only. Connect again and choose Read and edit.` |

The key texts (`the API key lacks the <scope> scope` and the others) do not
change. The `pending_review:` text does not change. Refusals are audited as
they are today.

### 5. No finer choice per connection

There are two presets, as in ADR 0020. The consent screen drops the
owner-only scopes, and the live role narrows the connection on each call.
There is no scope picker. This settles the note about #419 in ADR 0020
decision 5.

### 6. Reviewer and Read-only

The role model is unchanged for both. A Reviewer may decide reviews, so the
Reviewer connection is not limited and may publish as in the admin. The
connection of a Read-only person can only read, whatever preset was chosen;
write tools are refused with the role text.

### 7. Private-use redirect schemes

They are still refused. Question 1 of ADR 0020 stays open and is not part of
#419.

### 8. A role change

A demotion narrows the next call, as in ADR 0020 decision 9. Scopes never
widen after consent (ADR 0020 decision 5). The limit follows the live role,
so a promotion to a role that may decide reviews lifts the limit on the next
call, inside the scopes consented to. No scope is widened by this, and it is
the same live-role rule as ADR 0020 decision 7.

### 9. Where this is written

This is a new ADR, with one pointer line in the Follow-ups of ADR 0020. ADR
0020 is not edited otherwise.
