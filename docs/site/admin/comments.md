---
title: Turn on comments and moderate them
nav_title: Comments
description: Let visitors comment on your posts, decide which pages take comments, and approve, answer or bin what comes in.
next: comments-reference.md, roles-and-permissions.md, ../operate/email.md
---

In this guide you turn on comments for your site, choose where they appear and work through the first comments in the moderation queue. At the end visitors can comment on your posts without an account, anything with a link or from a new person waits for you, and spam is held out of sight.

Comments are part of Hatamoto and need no plugin. They are off on every site until an owner turns them on.

## Before you start

- An owner account. Editors can moderate comments but cannot turn them on.
- The site address set under **Settings > General**, and outgoing email working (see [Send email](../operate/email.md)). Commenters confirm their address once by email, and without mail nothing can be posted.

## Steps

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

::: steps
1. Open **Settings > Comments** (`<admin>/settings/comments`) and press the switch to turn comments on. A dialog, **Turn comments on?**, warns that comments invite spam. Tick **I understand this will invite spam** and confirm. The switch is written to the audit log.

2. Look over the settings that appear and press **Save** if you change any. The defaults suit most sites.

   | Group | Settings | Default |
   |---|---|---|
   | Trust levels | Approved comments and days before a commenter becomes known, then trusted | 3 comments and 7 days; 15 comments and 30 days |
   | Threads | Reply depth, top-level comments per page, sort order | 5 levels, 50 per page, newest first |
   | Limits | Close comments after N days, seconds between comments by one person, days a confirmed device is remembered, days before spam and trash are deleted, **Ask for a captcha** | 30 days, 120 seconds, 90 days, 30 days, off |
   | Notifications | **Email moderators**: for each comment, an hourly summary, or off | For each comment |

3. Decide where comments appear. Once comments are on, every post and page has a **Comments** card in its editor with **Inherit**, **Open**, **Closed (no new comments)** and **Hidden**. A content type you made yourself gets the same card in its type editor under **Settings > Entity models > Entity types**, as the default for its entries; the built-in post and page types follow the site setting, which is open. A closed page keeps its thread but takes no new comments; a hidden page shows none.

4. Post a test comment yourself from a private window. Enter a name, an email address and a comment. The page says to check your email; open the mail and press **Confirm**. Your comment now shows as yours, and the page tells you it waits for review, because a first comment from a new person always does.

5. Open **Comments** in the sidebar (`<admin>/comments`). The queue has the tabs **Pending**, **Approved**, **Spam**, **Trash** and **Dead**, and the sidebar item shows how many comments are waiting. Each row says why it was held, for example a link or a first comment. For your test comment, press **Approve**. Approving a first comment from a new person also offers to vouch for them, which raises their trust level so their next comment goes straight through.

6. Try the other actions on a second test comment: **Reply** answers as the site, **Edit** fixes a typo, **Mark as spam** can also teach the site to catch the same text, address or links again, and **Trash** removes it from the page. Select several rows to approve, mark as spam, trash or delete them together. Delete removes a comment and its replies for good and asks first.
:::

## Check it worked

Open a post as a visitor. The approved comment is on the page, under the form, and the comment count on the page matches the queue. In the admin, the sidebar item **Comments** shows no pending count when the queue is empty.

If the Comments settings page says the site address is missing, set it under **Settings > General** first; comments cannot be turned on without it. If a confirmation mail never arrives, check **Settings > Email** and send a test mail from there. A comment that a visitor swears they posted but you cannot find was probably held as spam: it looks posted to its sender and to nobody else, and it sits in the **Spam** tab, where you can approve it.

Comments from trusted commenters are approved at once, and a link holds a comment at every trust level. The limits per visitor, the blocklists and what is stored about commenters are in the [Comments reference](comments-reference.md).
