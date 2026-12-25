# ADR 0019: Rewrite source for the Answers page

Status: accepted (owner may revise)

Extends: [ADR 0004](0004-plugin-changesets.md) (plugin changesets). Rules 1, 2
and 5 hold as written. Section 12 deferred delegated runs to a later ADR with
its own consent model; this ADR gives that consent model for one narrow input.
Issue: [#1045](https://github.com/Zen-Labs-Corp/hatamoto/issues/1045).

## The rules in plain words

1. Core holds no rewrite code, no provider setting and no credential. Better
   wording comes only from a plugin the owner installed.
2. Nothing is sent anywhere until the owner presses "Make a draft". With no
   rewrite plugin installed, nothing is sent and the button is absent.
3. A press sends the skipped sentences of that one page and the page locale to
   the one named plugin. Never the whole page, user data or settings.
4. The answer becomes a suggested edit of the page. Nothing is published until
   the owner accepts it on the review screen.
5. A suggestion nobody decides within 72 hours is deleted (ADR 0004 rule 2).
6. Any failure stages nothing.

## Context

The Answers page detail (`/admin/analytics/answers?page=<id>`) marks each
sentence of a page as likely quoted or likely skipped. Its Fixes card gives
rule-based lines for the page as a whole, not one per sentence, at most 8.
"Edit this page" opens the editor.

Issue #1045 asks for what #386 first described: one click makes a draft with
the better wording, which the owner approves as usual. Core has no source of
better wording, and it should not grow one.

The scorer reads the plain body string (the attribute `content`, else `body`).
Block-built pages are not scored, and only English is scored. A sentence
carries its text, its reason and its phrase. It has no offset into the stored
HTML.

Two things exist to stage a draft. A plugin can stage a suggested edit (SDK
0.32): one open suggestion per plugin and entry, decided one suggestion at a
time on the changeset review screen. A human edit can also be staged as a
changeset, but only when review is on or a policy asks for it.

ADR 0004 rule 6 and section 12 defer one combination to a later ADR: a plugin
that reads the owner's content and reaches the network in the same task. A
rewrite source is that combination. This ADR is the consent model section 12
asked for, for one input: which objects (the skipped sentences of one page),
sent to whom (the one plugin the owner installed and granted the permission),
for one run (one press).

## Decision

### 1. A plugin hook only, no provider setting

Better wording comes from a plugin hook. A provider setting in core would put
credentials and provider code in core, and it could not be taken back without
a contract break. A hook is the most reversible choice. The precedent is
`access.check` and the `access_provider` manifest field (SDK 0.31): one
provider plugin answers a core question through a host wrapper that cleans the
answer.

### 2. The source plugin

The source is the enabled plugin whose manifest sets `rewrite_provider: true`
and that holds the permission `answers.rewrite` (SDK 0.37, additive). The hook
is registered only while the permission is held, as `comments.read` gates
`comment.check`. If two plugins qualify, the first by name is used and the page
names it. The shape is the same as `access_provider`, and an unused manifest
field costs nothing to drop. One difference: a second provider is not refused
at install, because choosing one is harmless here. The owner sees the name
before pressing.

### 3. Hook shape

The hook is a filter named `answers.rewrite` (Go token
`sdk.AnswersRewriteF`, export `filter_answers_rewrite`). The input:

```json
{"locale": "en", "sentences": [{"id": "s3", "text": "Many customers use it.", "reason": "vague", "phrase": "many"}]}
```

The output:

```json
{"rewrites": [{"id": "s3", "text": "1,200 customers used it in 2025."}]}
```

Unknown ids and extra fields are ignored. The host cleans each text to plain
text with control characters removed, as the comment draft wrapper does. The
reason is the same as for the other provider hooks: core takes back only the
named fields it asked for.

### 4. Limits and timeout

At most 20 sentences go in per call, each at most 600 bytes. Each rewrite is at
most 1,200 bytes. There is one call per press, and the circuit breaker applies.

The generic hook timeout range is 1 to 10,000 ms. The key
`limits.hook_timeouts_ms["answers.rewrite"]` gets its own range: default
20,000 ms, at most 60,000 ms. This is an exception for this key only. A source
that reaches a remote service needs seconds, not the 250 ms filter default,
and 60 s keeps one press below common proxy read timeouts.

Two host limits still apply. Each host call the plugin makes (for example one
`http.fetch`) is bounded by the 15 s host call ceiling, so a source that needs
longer splits its work. The admin server's write timeout is 30 s by default,
so the POST handler extends its own write deadline to cover the call, as the
media upload and CSV import handlers do.

### 5. Failure closes the action only

An error, a trap, a timeout, an open breaker, an empty answer or an oversize
answer stages nothing. The page shows "The rewrite plugin did not answer. No
draft was made." A partial or doubtful answer must not reach the review screen,
and nothing else on the page depends on the hook.

### 6. How rewrites are applied

Core replaces the exact sentence text in the stored body string, and only when
that text occurs exactly once. Other sentences are counted as "left as it was".
No HTML is parsed beyond this. If no rewrite applies, no draft is made and the
message says so. Sentences have no offsets, so an exact unique match is the
only way that cannot change the wrong place.

### 7. The draft unit

The draft is one suggested edit per page, holding the whole body attribute. Core
stages it on behalf of the source plugin through the existing changeset engine,
with `suggested_by = 'plugin:<name>'`. A new press replaces the open
suggestion. The review screen decides per suggestion, and a suggestion is a
top-level attribute, so one suggestion per page is the unit that already ships.

### 8. No migration

The changeset tables and the open-suggestion unique index already hold one open
suggestion per plugin and entry. Nothing new is stored, and no cache of
rewrites is kept.

### 9. Where the draft shows

The draft shows on the plugin's changeset review page. The Answers detail links
to it ("Review the draft") and finds the open suggestion with a new read in the
changeset engine. The read changes no schema.

### 10. Who may press

A viewer with `entity.update` on that entry may press, by a CSRF-protected
POST. A page the viewer may not read stays a 404. The button reads "Make a
draft" and is secondary, next to the primary "Edit this page". Without a
source there is no button, only a one-line hint.

### 11. Expiry

The 72 hour rule of ADR 0004 is kept, and the page says when the draft
expires. Keeping it is reversible. A longer life needs its own decision.

### 12. Delivery order

This ADR comes first. Then SDK 0.37 with the host hook, then the admin action.
SDK 0.37 is additive: a plugin built for 0.36 keeps working.

### How this fits ADR 0004

Rule 1 holds: the answer only ever becomes a suggestion, so the live site does
not change until the owner accepts it. Rule 2 holds: the suggestion expires
after 72 hours. Rule 5 holds: the page stays the owner's, and the plugin
creates only a suggestion, which the owner decides. Rule 6 and section 12 asked
for a consent model before a plugin may read content and reach the network in
one task. The model here is the press of "Make a draft", with the plugin named
next to the button, for the skipped sentences of one page. The hook is a filter
call, not a run, like `comment.check`: the plugin sees content it was granted
and may hold `http.fetch`. This does not open delegated runs in general.

## Alternatives considered

Provider setting in core. An endpoint, a key and a model field in site
settings. Rejected: it puts credentials and provider code in core, bakes one
vendor choice into a neutral core, and cannot be removed without a break.

One suggestion per sentence, accepted one by one. Rejected for now: it needs a
new changeset item kind and a new review screen, while the shipped unit is a
top-level attribute. It can follow if owners ask.

A human-edit changeset through `SubmitEdit`. Rejected: it stages nothing when
review is off and no policy is set, so a default install would get no draft.
It also has no expiry, and it makes the change the owner's own edit instead of
a suggestion from a plugin.

## Consequences

- New SDK surface in 0.37: one filter, one permission, one manifest field and
  one timeout key with its own range. The plugin API reference and the SDK
  changelog are updated in the build step, not here.
- Accepting the suggestion sets the whole body as it was at the press. An edit
  made to the body after the press is overwritten on accept. The review screen
  shows the current and the suggested value, and "Make a draft again" stages
  a new suggestion from the current body.
- A plugin does not suggest to its own entries, so an entry the source plugin
  created gets no suggestion from it. The action reports that no draft was
  made.
- Block-built and non-English pages get no button, because they are not scored.
- An admin request may wait up to the hook timeout. One press is one call.
- Core stays free of provider code. Which service writes the better wording is
  the plugin author's choice and the owner's install decision.

## Security

- What leaves core: only the skipped sentences (at most 20) of the one page
  and its locale. They go only to the one plugin that holds `answers.rewrite`
  and is the provider, and only when a person with `entity.update` presses the
  button. Never the whole page, other entries, user data, settings or secrets.
- With no source installed nothing is called and nothing is sent. The POST is
  refused.
- Whether anything leaves the machine is the plugin's own network grant:
  `http.fetch` with its `allowed_hosts`, and `http.fetch.any`, which is shown
  as a warning at install. Core adds no network path.
- The sentences can come from an unpublished or member-only page. The press is
  the consent. The text next to the button names the plugin and the number of
  sentences before anything is sent. This is the consent model ADR 0004
  section 12 asked for, limited to this input.
- The answer is untrusted. It is size-capped, cleaned to plain text, matched
  to known ids, and it only ever becomes a suggestion the owner reviews, with
  the high risk shown on the review screen. Rule 1 of ADR 0004 holds.
- Each press is recorded in the audit log.

## Open questions

- None blocking.
- Whether a remote source needs more than 60 s. Raising the cap later is
  additive.
- Per-sentence accept. A follow-up issue if owners ask.
