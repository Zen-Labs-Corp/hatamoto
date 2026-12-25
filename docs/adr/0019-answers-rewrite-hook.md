# ADR 0019: Rewrite source for the Answers page

Status: accepted (owner may revise)

Amends: [ADR 0004](0004-plugin-changesets.md) (section 1). A filter's answer
may become a suggested edit that core stages; section 1 said hooks cannot
write content.
Extends: [ADR 0004](0004-plugin-changesets.md) (section 12). Rules 1, 2 and 5
hold as written. Section 12 deferred delegated runs to a later ADR with its
own consent model; this ADR gives that consent model for one narrow input.
Issue: [#1045](https://github.com/Zen-Labs-Corp/hatamoto/issues/1045).

## The rules in plain words

1. Core holds no rewrite code, no provider setting and no credential. Better
   wording comes only from a plugin the owner installed.
2. Nothing is sent anywhere until a person who may review the draft (the right
   `plugin.changeset.review`) presses "Make a draft". With no rewrite plugin
   installed, nothing is sent and the button is absent.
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

The scorer parses the HTML body (the attribute `content`, else `body`) and
scores the text of its paragraphs, with entities decoded and inline tags
flattened (`seopanel/quotable.go`, `seopanel/panel.go`). Block-built pages are not scored, and only English is scored. A sentence
carries its decoded text, its reason and its phrase. It has no offset into the
stored HTML.

Two things exist to stage a draft. A plugin can stage a suggested edit (SDK
0.32): one open suggestion per plugin and entry, decided one suggestion at a
time on the changeset review screen. A human edit can also be staged as a
changeset, but only when review is on or a policy asks for it.

ADR 0004 rule 6 and section 12 defer one combination to a later ADR: a plugin
that reads the owner's content and reaches the network in the same task. A
rewrite source is that combination. This ADR is the consent model section 12
asked for, for one input: which objects (the skipped sentences of one page),
sent to which host (only the single enabled plugin that has `rewrite_provider`
and the `answers.rewrite` permission, named on the page before the press), for
one run (one press). The destination beyond that plugin is the plugin's own
network grant, shown at install.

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
`comment.check`. Only a single qualifying plugin is a source. If two plugins qualify, there is
no source: the page says that more than one plugin qualifies, and no button
shows, so the host is never a silent pick. The shape is the same as
`access_provider`, and an unused manifest field costs nothing to drop. The page
names the plugin before pressing.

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

Unknown ids and extra fields are ignored. Rewrites are plain text. The host
removes control characters, as the comment draft wrapper does, and then
HTML-escapes each rewrite before inserting it. A rewrite can never add markup
or links. The
reason is the same as for the other provider hooks: core takes back only the
named fields it asked for.

### 4. Limits and timeout

Input selection: the first 20 skipped sentences in page order go in per call.
A sentence over 600 bytes is not sent and is listed as "left as it was"; it is
never truncated. Ids are unique per call. If the answer repeats an id, the
first answer wins and the others are ignored. Each rewrite is at most 1,200
bytes. There is one call per press, and the circuit breaker applies.

The generic hook timeout range is 1 to 10,000 ms. The key
`limits.hook_timeouts_ms["answers.rewrite"]` gets its own range: default
20,000 ms, at most 45,000 ms. This is an exception for this key only. A source
that reaches a remote service needs seconds, not the 250 ms filter default.
Step 2 must make two code changes, not one:

- `Manifest.HookTimeout` (`pkg/sdk/manifest.go`) returns 20 s for
  `filter_answers_rewrite`; today it returns 250 ms for any filter. The export
  is new, so this is additive.
- The per-call cap in `wasmhost.go` (`Timeout: sdk.MaxTimeoutMS`, which Extism
  applies to every call) is raised to 45 s. Each call keeps its own, shorter
  deadline. Without this, every call is cut at 10 s whatever the manifest says.

`validateHookTimeouts` accepts 1 to 45,000 ms for this key only. Step 2 adds a
test: a guest that sleeps 12 s with a 15 s key must succeed.

The worst case of one press is the slot wait (2 s for a filter) plus a cold
start (5 s) plus the cap (45 s): 52 s, and staging takes a moment more. That
stays under a 60 s proxy read timeout. Step 3 gives the handler a caller
deadline of cap plus 7 s.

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

The host matches rewrites against the same decoded paragraph text the scorer
uses (the HTML walk in `quotable.go` and `panel.go`). A rewrite applies only
when the whole sentence sits inside one text node with no inline tags, and
that text node occurs exactly once among the scored paragraphs. The
replacement is written back into that text node, HTML-escaped. Every other
sentence (it crosses an inline tag, or its text is not unique) is listed as
"left as it was". If no rewrite applies, no draft is made and the message says
so. Sentences have no offsets, so a match inside one text node is the only way
that cannot change the wrong place, such as an attribute.

Step 2 names a test with fixtures that use an entity (`We&#8217;ve helped many
teams.`) and an inline tag (`Many <a href="/x">customers</a> use it.`): the
first is rewritten, the second is left as it was, and neither fixture alters
an attribute holding the same text.

### 7. The draft unit

The draft is one suggested edit per page, holding the whole body attribute. Core
stages it on behalf of the source plugin through the existing changeset engine,
with `suggested_by = 'plugin:<name>'`. A press does not replace an open
suggestion from the same plugin for that entry: the page links to the open
draft ("A draft is waiting for review") and the button is hidden until that
draft is accepted, rejected or expires. So no empty changeset is left behind by
a replaced suggestion, and the owner never loses a draft being read.

Staging on the plugin's behalf is a host action, not the plugin's
`changeset.entity.suggest` call. It still checks that the pressing user may
read the entry (`entities.read`), and it follows the drafts rules: the
run-only-published rule for plugin runs does not apply, because the reviewer
who presses can read a draft or member-only page. The rule that a plugin does
not suggest to its own entries (`ErrSuggestOwn`) and the one open suggestion
per plugin and entry both apply. The same unique index is keyed on the entry,
not the field, so an open SEO suggestion from the same plugin also blocks the
press. The review screen decides per suggestion, and a suggestion is a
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

Only a user holding `plugin.changeset.review` (the right that reviews the
draft) sees and may press "Make a draft", by a CSRF-protected POST. Other users
see neither the button nor the hint, so nobody is sent to a review screen that
refuses them. The press also needs `entities.read` on that entry, and a page
the viewer may not read stays a 404. The button is secondary, next to the
primary "Edit this page". Without a source, a reviewer sees a one-line hint.

One press per entry runs at a time. The in-flight press holds a per-entry lock,
and a second press meanwhile is refused with "A draft is being made". The
existing limiter (`middleware.RateLimiter`) is keyed by client address, so it
does not fit a per-entry limit, and the lock alone is used. A failed press
releases the lock; the breaker already limits repeated failures.

### 11. Expiry

The 72 hour rule of ADR 0004 is kept, and the page says when the draft
expires. Keeping it is reversible. A longer life needs its own decision.

### 12. Delivery order

This ADR comes first. Then SDK 0.37 with the host hook, then the admin action.
SDK 0.37 is additive: a plugin built for 0.36 keeps working. `Validate` refuses
a manifest that has `rewrite_provider` or the `answers.rewrite` permission, or
the `answers.rewrite` timeout key, and an `sdk` constraint that allows a
version below 0.37. Earlier additions did the same (`pkg/sdk/version.go`: "a
manifest that uses them and admits 0.34 is refused" for 0.35). It also refuses
`rewrite_provider` without the permission, and a timeout key above 45,000 ms.

### How this fits ADR 0004

Rule 1 holds: the answer only ever becomes a suggestion, so the live site does
not change until the owner accepts it. Rule 2 holds: the suggestion expires
after 72 hours. Section 1 is amended as the header says. Rule 5 holds: the page
stays the owner's, and the plugin creates only a suggestion, which the owner decides. Rule 6 and section 12 asked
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
  shows the current and the suggested value. After the draft is decided or
  expires, "Make a draft" stages a new suggestion from the current body.
- A plugin does not suggest to its own entries, so an entry the source plugin
  created gets no suggestion from it. The action reports that no draft was
  made.
- A press while an open draft from the plugin exists does not replace it. The page links to that draft until it is decided.
- Block-built and non-English pages get no button, because they are not scored.
- An admin request may wait up to the hook timeout. One press is one call.
- Core stays free of provider code. Which service writes the better wording is
  the plugin author's choice and the owner's install decision.

## Security

- What leaves core: only the skipped sentences (at most 20) of the one page
  and its locale. They go only to the one plugin that holds `answers.rewrite`
  and is the provider, and only when a person with `plugin.changeset.review`
  presses the button. Never the whole page, other entries, user data, settings or secrets.
- With no source installed nothing is called and nothing is sent. The POST is
  refused.
- Whether anything leaves the machine is the plugin's own network grant:
  `http.fetch` with its `allowed_hosts`, and `http.fetch.any`, which is shown
  as a warning at install. Core adds no network path.
- The sentences can come from an unpublished or member-only page. The press is
  the consent. The text next to the button names the plugin and the number of
  sentences before anything is sent. This is the consent model ADR 0004
  section 12 asked for, limited to this input, with the host fixed to the one
  named plugin.
- The answer is untrusted. It is size-capped, plain text, HTML-escaped on
  insert so it cannot add markup or links (ADR 0004 rule 3 holds), matched to
  known ids, and it only ever becomes a suggestion the owner reviews, with
  the high risk shown on the review screen. Rule 1 of ADR 0004 holds.
- Each press is recorded in the audit log.
- Presses are limited to one at a time per entry, so repeated clicks cannot
  pile up paid remote calls or hold the plugin's instance slots.

## Open questions

- None blocking.
- Whether a remote source needs more than 45 s. Raising the cap later is
  additive.
- Per-sentence accept. A follow-up issue if owners ask.
