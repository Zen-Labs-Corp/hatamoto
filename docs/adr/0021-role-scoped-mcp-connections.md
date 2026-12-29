# ADR 0021: Role-scoped MCP connections

Status: accepted (owner may revise)

Extends: [ADR 0020](0020-mcp-oauth-sign-in.md). A sign-in connection acts as
the person; this ADR sets what it may do for each role.
Extends: [ADR 0013](0013-authorization-interface.md). The limit is one more
question asked through `authz.Can`.
Extends: [ADR 0011](0011-review-policy.md) and
[ADR 0016](0016-agent-publishing-policy.md). Live changes go through the
site's review rule and the publishing policy as today; the stricter wins.
Supersedes: the refusal-text sentence of ADR 0020 decision 7 ("Refusals use
the same `forbidden:` texts as keys"), for sign-in connections only. Decision 4
sets the new texts.
Issue: [#419](https://github.com/Zen-Labs-Corp/hatamoto/issues/419), raised in
[#231](https://github.com/Zen-Labs-Corp/hatamoto/issues/231).

## The rules in plain words

1. Any person whose role may use MCP clients can connect one by signing in
   (ADR 0020). This ADR does not change who may connect.
2. A connection makes content go live or come offline directly only when its
   person may decide reviews. With the built-in roles: Owner, Editor and
   Reviewer may; Author, Contributor and Read-only may not. This holds for
   every write path, not for two tools: a person's Public flag and a
   reusable block count too.
3. Such a limited connection may create drafts and edit the drafts its role
   allows.
4. Its publish request and its changes to live content wait for review when
   the site has a review rule, as today. When nothing holds the change, it is
   refused and the message says so.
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
for sign-in: every built-in role holds `apikey.creator.act`, the right asked
before a key or connection acts, so every built-in role may connect (ADR 0020
decision 4). Creating keys (`apikey.manage`) stays owner-only. The question is what such a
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

A sign-in connection may make content go live or come offline directly only
when its person may decide reviews. The check is `authz.Can` for the action
`entity.review.decide`, with the session subject of the person and the live
role (`authzsubject.ForSession(userID, role)`, as `CreatorCanAct` does). A key
subject would be wrong: keys never decide, so every role would be limited. An
error from the check counts as "may not": it fails closed.

With the built-in roles the result is: Owner, Editor and Reviewer are not
limited, which is the behaviour today. Author, Contributor and Read-only are
limited.

The limit is on what a write does, not on tool names. A limited connection
carries a marker on the context, and the entity service refuses, at two sets
of points:

- (a) Where it asks `entity.publish` or `entity.unpublish`. Besides
  `entities_publish` and `entities_unpublish` these are asked by create,
  update and restore when a person's Public flag moves the status
  (`personStatus`, `authorizeLocked`), and by the publish, unpublish and
  schedule paths. The refusal applies only when the change is not held; a
  held one asks `entity.review.request` instead (below).
- (b) Where a write would change live content and nothing holds it: an update
  or restore of a published or scheduled entry that the review gate does not
  stage, of a live person, and an edit or restore of an existing reusable
  block or theme part. None of these asks a publish action (a live edit asks
  `entity.update`, `entity.version.restore`), so (a) cannot see them.

The check points in `backend/internal/entity` are named in the Follow-ups.
An Author holds both publish actions for own objects, so without (a) the flag
would be a way round, and without (b) a live edit would land directly. Unpublish changes
what the public sees and cannot be staged as an edit, which is how ADR 0016
section 2 treats it too. Scheduling is not an MCP tool.

The propose path stays. On a site with a review rule, a limited connection's
publish request that the gate holds is not a publish: the service asks
`entity.review.request`, which Author and Contributor hold, and stages it as
`pending_review` exactly as today. Only a publish that would go live directly
(nothing holds it) is refused, with the text of decision 4. Without this a
Contributor could not send a new page for review over MCP at all.

Persons and reusable blocks are never staged (`gateable`), so the review rule
cannot hold them. Decided explicitly:

- Persons: a limited connection cannot set, clear or change a person's Public
  flag (point a), and cannot edit a person that is live (point b). It may create a person as a
  draft (Public off) and edit a draft person.
- Reusable blocks and theme parts: they show on live pages at once when
  edited (ADR 0016 section 2). A limited connection may create one, but an
  edit or restore of an existing one is refused (point b), as it would change
  live pages with no review.

The question is asked as the person, not by role id. ADR 0013 makes
`authz.Can` the only authority, and a module may replace the authorizer or
add roles, so a list of role ids in core would drift. The question also
matches the reason for the limit: a limited person proposes, and someone who
may decide approves.

No new authz action is added, so the action catalogue and the route golden
files do not change. The limit sits beside the review rule and the ADR 0016
policy; the stricter wins, and a policy Allow never lifts it. The tool layer
decides the limit and the entity service enforces it, so a refused call
writes nothing. The admin rights of an Author, who may publish own entries in
the admin, are unchanged.

### 2. Live content without a review step

For a limited connection, a write to a published or scheduled entry goes to
the review gate as it does today. The writes are `entities_update`,
`entities_restore`, `builder_apply_ops` and a move under another parent in
`entities_reorder`.

- Held by the review rule or by the publishing policy: the change is staged
  as `pending_review` with its changeset. The requester is the person, or
  `mcp-grant:<id>` when the policy alone holds it (ADR 0020 decision 7).
  Someone who may decide approves it; nobody decides their own change
  (ADR 0011).
- Not held, because the site has no review rule or the rule lets the change
  through: the call is refused and fails closed, like rule 4 of ADR 0016.

Whether a write is held is known only inside the entity write: the service
plans again once the row is locked (`settleLockedPlan`). So the refusal is
decided there, after the locked plan, by point (b) of decision 1. A
check in the MCP server before the call would race with an editor who
publishes the draft in between, and the edit would land live directly.
The repository then reads the status again under the row lock and refuses the write with the no-review text when the entry went live in between, for example because an editor published it.

The no-review text is used only when the person could request review of that
entry. Otherwise the normal role refusal applies: row 1 of decision 4, for
example when an Author asks to stage a publish of someone else's entry and
`entity.review.request` is denied. Draft writes are not
affected.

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
| Limit, the role may do it in the admin | `forbidden: your role (<Label>) cannot <verb> through an MCP client. <Next step>.`, for example `forbidden: your role (<Label>) cannot publish through an MCP client. Publish it in the admin, or ask an editor.` |
| Limit, live change that nothing holds | `forbidden: your role (<Label>) cannot change live content directly, and no review step holds this change. Ask an editor.` |
| The preset lacks a scope that "Read and edit" holds | `forbidden: this connection was approved as Read only. Connect again and choose Read and edit.` |
| No connection made by signing in can hold the scope (for example `read:reports`) | `forbidden: connections made by signing in cannot <verb>. Use an API key created by an owner.` |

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
0020 is accepted and shipped, and a new ADR keeps it stable, which is why this
does not extend the ADR of #418 as the issue suggests. ADR 0020 is not edited
otherwise; the Supersedes line in the header records the change to its
decision 7.

## Alternatives considered

- Limit by role id (Author, Contributor). Rejected: a module may replace the
  authorizer or add roles (ADR 0013), and a list in core would drift.
- A new authz action for publishing from a connection. Deferred: it changes
  the action catalogue and the route golden files for a choice the owner can
  make later.
- Refuse every publish from a limited connection, held or not. Rejected: the
  held publish is the propose path, the only way over MCP to send a new page
  for review, and it needs no extra authority.
- Limit only the two publish tools by name. Rejected: a person's Public flag
  and reusable blocks reach live content by other paths.
- Let an Author connection publish own entries, as in the admin. Rejected for
  now: the issue asks for "never publish". A stricter start can be loosened;
  a looser one cannot be taken back.
- Write live edits directly when the site has no review rule. Rejected: the
  issue asks that edits to live content go through review, and refusing
  fails closed.
- Always stage, with a default reviewer group, when the site has no rule.
  Deferred: it would invent a review rule the owner never set.
- Hide tools by role in `tools/list`. Rejected: the issue asks for clear
  refusals.
- A per-connection scope picker. Rejected: the presets and the live role
  cover it.

## Consequences

- Authors and Contributors can draft and propose through an MCP client;
  someone who may decide publishes.
- An Author connection can no longer publish or unpublish what the Author may
  publish in the admin, nor flip a person's Public flag or edit a live
  block.
- A publish request that the review gate holds still works for Author and
  Contributor; it waits as `pending_review`.
- On a site with no review rule, a limited connection cannot publish or
  change live content at all.
- Refusals for sign-in connections get new texts. MCP clients that matched
  the key texts for these tokens see the new text. Key texts do not change.
- No new action, route, table or setting is added, and the route golden files
  stay unchanged.

## Security

- The limit only removes authority; it never adds any. It fails closed when
  the check errors.
- It is asked as the person with the live role on every call, so a demotion
  applies at once.
- A staged change records the person as requester. A limited person cannot
  decide reviews, so they cannot approve their own change by any path,
  including the `mcp-grant:` requester of ADR 0020 decision 7.
- API keys are not affected.
- A limited write that was planned on a draft is checked again under the row lock: if the entry went live in the meantime, it is refused and nothing is written. For people who are not limited, the review gate still plans on the row read before the write, as it did before this ADR; that window is not changed here.

## Not decided

Each default below is the most reversible option, and the owner may change
it.

- Q1. Whether an Author connection may publish its own entries directly.
  Default: no; it may request review.
- Q2. Whether a limited connection may unpublish its own entries. Default:
  no.
- Q3. Which question sets the limit. Default: may decide reviews
  (`entity.review.decide`), not role ids and not a new action.
- Q4. What happens to a live edit when nothing holds it. Default: refused
  with the reason.
- Q5. The exact refusal sentences. Default: as in decision 4; steps 2 and 3
  may tune the verbs, not the prefix.

## Follow-ups

- Step 2 of #419: refusals in the MCP server, and the limit marker honoured
  in `internal/entity` at these points (line numbers at the time of writing),
  with a role matrix test that includes persons, blocks and a held publish:
  - (a) publish and unpublish: `authorizeReview` (`review_gate.go:123`, when
    the plan is not held; called from `service.go:454,799,903,1098`),
    `authorizeLocked` (`authz.go:116`; create at `service.go:380`, and the
    end of `settleLockedPlan`, `review_gate.go:163`) and `authorizeStored`
    (`authz.go:103`; `SetUnpublish` and `ClearUnpublish`, `service.go:1365,1376`).
  - (b) live content nothing holds: in `UpdateEntity` (`updateEntity`,
    `service.go:433`) right after the `settleLockedPlan` step
    (`service.go:580-585`), and in `RestoreVersion` (`RestoreVersionIf`,
    `service.go:1076`) right after `settleLockedPlan` (`service.go:1135`).
    The check runs for every row, because blocks and theme parts skip the
    review plan (`service.go:449,1093`) and `lockedStatus` is empty for them,
    so `settleLockedPlan` does not run; the condition is: the row is live or
    scheduled, or a reuse schema row (`IsReuseSchema`), and the plan is not
    held. A draft entry or draft person passes. Cases (1) live own entry with
    no rule, (2) live person name edit, (3) block edit and restore each need
    a test.
  The texts come from decision 4 of this ADR.
- Step 3 of #419: the consent screen says what a limited connection cannot
  do.
- Step 4 of #419: the role table in the MCP guide, a security model row and
  release notes.
