---
title: Comments reference
nav_title: Comments reference
description: Every comment setting, what holds a comment for review, the trust levels, what is stored about commenters, and the limits.
---

This page lists how comments behave once they are on: the settings, the checks a comment goes through, the trust levels, notifications, what is stored and the limits. To turn comments on and work the queue, follow [Turn on comments and moderate them](comments.md). The developer description, including the routes, tables and theme partials, is in [COMMENTS.md](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/docs/COMMENTS.md) in the repository.

## Overview

Comments are built into Hatamoto and are off until an owner turns them on under **Settings > Comments**. Visitors need no account: they confirm their email address once from a mail and stay recognised on that device. Owners and editors moderate from the **Comments** screen, which has the tabs Pending, Approved, Spam, Trash and Dead, with search, filters by entry, trust and "has links", and bulk actions. Every comment with a link, and every first comment from a new commenter, waits for review. Spam is held quietly: its sender sees it as posted and nobody else does.

## Settings

| Setting | Values | Default | Meaning |
|---|---|---|---|
| Approved comments to become known, days since first approval (known) | numbers | 3, 7 | When a new commenter becomes known. |
| Approved comments to become trusted, days since first approval (trusted) | numbers | 15, 30 | When a known commenter becomes trusted. A trusted commenter also needs 90 days without a spam mark. |
| Reply depth | 1 to 10 | 5 | How deep replies nest; 1 shows a flat list. |
| Top-level comments per page | number | 50 | Older comments are on `?cpage=N` pages, which are `noindex`. |
| Sort order | Newest first, Oldest first | Newest first | Order of the thread. A plugin that owns a content type can order its comments by rank instead. |
| Close comments after (days) | number | 30 | An open page stops taking comments this many days after it was published; 0 keeps them open. |
| Seconds between comments by one person | number | 120 | Slow mode. Trusted commenters are exempt. |
| Remember a confirmed device for (days) | number | 90 | How long the `hm_c` commenter cookie lasts. |
| Delete spam and trash after (days) | number | 30 | Counted from the last status change. |
| Ask for a captcha | on or off | off | Shows the captcha provider set up on the Forms Spam tab (see [Settings reference](settings-users-email.md)); with no provider, nothing is shown. |
| Email moderators | For each comment, Hourly summary, Off | For each comment | How owners and editors hear of waiting comments. |

A post or page overrides the site setting from the **Comments** card in its editor: Inherit, Open, Closed (no new comments) or Hidden. A content type you created can set the same default for its entries in its type editor; the built-in post and page types cannot yet.

### Community policy

Under **Settings > Comments > Content types** an owner can switch a content type you created to the community policy: comments with links and first comments post at once, without review, while spam checks, blocked commenters, duplicates, captcha, surge mode and slow mode still hold comments. Turning it on takes a confirmation, and every change is audited. The policy sets its own reply depth (1 to 32, default 10), edit window (1 to 1440 minutes, default 15) and slow mode for that type. It also makes the type a sign-in type: the form has no name or email field, and a visitor must sign in at `/-/comments/signin` first. The built-in post and page types cannot use it.

## What holds a comment

A comment goes through these checks, cheapest first. Anything that rejects a bot answers with the same redirect a held comment gets, so nothing tells a bot what it tripped.

1. Comments are on and the page is open. A closed page stores nothing.
2. Surge mode: above a site-wide rate every new comment is held, whatever the trust level, and every owner gets one email when a surge starts.
3. The single-use form token, which is bound to the page and the visitor's network and works once for 4 hours.
4. Rate limits per address, network, email and page.
5. A filled honeypot, or a request from another site.
6. The captcha, when it is on.
7. Size: 5000 characters of body and 80 of name, and a valid email address. These are the only mistakes a person is shown and can fix.
8. The blocklists: email domains (seeded with disposable mail services), link domains, and the texts, addresses and networks learned from **Mark as spam**.
9. A duplicate body posted recently on the site.
10. Any link holds the comment as pending, at every trust level, except in replies written by an owner or editor as the site.
11. A spam score, plus whatever a plugin adds; a plugin that errors or times out holds the comment.

Then trust decides: a trusted commenter is approved, everyone else waits. A commenter can edit or delete their own comment for 15 minutes; an edit that adds a link sends it back to the queue.

## Trust levels

| Level | How a commenter gets there | Effect |
|---|---|---|
| New | First comment | Every comment waits for review. |
| Known | The known thresholds above, or a moderator's **Vouch** | Comments without links are approved. |
| Trusted | The trusted thresholds above, and no spam mark for 90 days | Approved at once, exempt from slow mode. Links still hold. |
| Blocked | A moderator's **Block**, or a spam mark | Every comment is held and hidden from everyone but its sender. |

Trust belongs to the email address, so a lost cookie costs one more confirmation and keeps the level. An owner or editor signed in to the admin posts as the site, with no confirmation, trust or slow mode.

## Notifications

Moderators with an email address get a mail per waiting comment (at most one every 10 minutes per person, the rest in one summary), an hourly summary, or nothing, as set above. A commenter who ticked **Email me when someone replies** gets a mail when a reply is approved, at most one every 15 minutes, and nobody is mailed about their own reply. Every mail has a one-click unsubscribe link. All of this needs the site address and outgoing email.

## Commenters, privacy and retention

**Settings > Comments > Commenters** lists everyone who commented. From there an owner or editor can vouch for or block a person and sign them out on every device, and an owner can export everything stored about them or erase them. Erasing deletes their comments that have no replies, anonymises the rest and removes the commenter; it does not reach older backups. **Settings > Comments > Blocklists** holds the email and link domains, which owners and editors edit, and the learned spam texts, addresses and networks, which can only be cleared.

No raw IP address is stored, only keyed hashes, and there is no website field. The email is stored as a lookup hash plus a sealed copy. Spam and trash are deleted after the purge days above, unconfirmed drafts after 24 hours. Confirmation and reply mails are logged with a masked address and no body. If the server secret changes, every commenter starts again at new and the stored emails become unreadable.

## Where else comments go

- The WordPress import brings comments across from a WXR export file with their status, threading and dates, skips pingbacks and trackbacks, and never turns comments on. The live REST import brings none; see [What does not come across from WordPress](../migrate-contribute/wordpress-not-imported.md).
- Site exports and backups carry comments. An archive restored under a different server secret loses the commenter emails.
- Webhooks fire for created, approved, spam and deleted comments; see [Webhooks](webhooks.md). AI agents with the `read:comments` and `write:comments` scopes can list, approve, reply to and mark comments as spam over [MCP](../ai-seo/mcp.md).
- On a static site the thread is in the exported HTML and the form loads from the running server; see the [Static hosting reference](../operate/static-hosting-reference.md).
- Waiting comments show as one item in the admin Overview inbox.

## Limits and errors

- Comments cannot be turned on until the site address is set; the settings page says so and links to Settings > General.
- Without outgoing email no confirmation or sign-in mail goes out, so nobody new can post.
- The form works without JavaScript. A theme replaces the thread, one comment or the form by shipping a `comments-list`, `comments-item` or `comments-form` file under `partials/`, and the rest keep the default; see [Layouts](../themes/layout.md) for how a theme overrides files.
- The community policy is not available on the built-in post and page types.
- A captcha on the comment form of a static export needs the provider's script on the static page.
- Erasing a commenter does not change older backups, and network-wide blocks learned from spam stay after an erase because other people share the network.
