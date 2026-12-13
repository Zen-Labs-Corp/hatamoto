---
title: Restrict a post to members
nav_title: Members-only content
description: Show the start of a post to everyone and the rest only to members or paying subscribers, with a plugin deciding who is in.
next: blog-and-people.md, comments.md, ../plugins/overview.md
---

In this guide you mark a post as members-only or paid, choose where the free part ends, and check what a visitor without access sees. At the end everyone sees the title and the opening, members see the whole post, and search engines are told that the rest is not free.

Hatamoto core holds the access level of a post, the cut that ends the free part, and the rules for what every reader, feed and crawler gets. Who counts as a member is decided by one **access provider**, a plugin that keeps the accounts and, if you sell subscriptions, the payments. The first-party Members plugin is one: email sign-in with single-use links, free and paid tiers billed through Stripe Checkout, and newsletters. Without a provider, every reader gets the free part and nothing else, and the editor offers no level but Public.

## Before you start

- A running Hatamoto site you can sign in to as an owner or editor, on Hatamoto v1.5.1 or later. Older releases, v1.5.0 included, store the level but do not hold the post back.
- An access provider plugin installed and set up, for example the Members plugin from **Settings > Plugins**, with its own pages (sign-in, plans, account) in place. Its README has the steps. Only one access provider can be installed at a time.
- A post to restrict. The level and the cut live in the blog editor, so they apply to posts and to any content type that uses it; pages built in the page builder have neither.

## Steps

::: steps
1. Open the post in the editor. In the **Post** tab on the right, find the card **Who can read this**. Its choices come from the provider: **Public**, plus levels such as **Members** and **Paid subscribers**, and **Specific tiers** with a tick box per tier when the provider sells several.

2. Choose a level. The help under the choices says what happens next: readers without access see the start of the post, up to the cut.

3. Put the cursor at the end of the last paragraph everyone may read, type `/` and choose **Cut: readers without access stop here**. A post takes one cut; a second one is refused with "This entry already has a cut". Without a cut, readers without access get the excerpt or the first words, and a post so short that those words would give most of it away shows only the title.

4. Save or publish the post as usual.

5. Open the post in a private window. You see the part before the cut and, where the cut was, the provider's gate: with the Members plugin, a card that says the post is for members or paying subscribers, with a **Join free** or **See plans** link and a sign-in link. A theme can replace that card with its own, for example one that lists the plans and prices the provider offers. Nothing after the cut is in the page, so viewing the source shows nothing either.

6. Sign in as a member (make a free account through the provider's pages if you need one) and open the post again. The whole post shows, and the part after the cut sits in an element with the class `hm-gated` in case your theme wants to style it.
:::

Media files can be restricted the same way: on a file's page in the media library, **Who can open this file** offers the same levels, and the file and its image variants are then served only to staff and to visitors the provider allows. Files served from another address than the site's own `/media/` path cannot be restricted.

## Check it worked

As a visitor you see the opening and the gate; as a member you see the whole post. A translation made from the post keeps its level. The post's structured data carries `isAccessibleForFree: false`, and the RSS and Atom feeds, site search, `llms.txt` and listing cards carry only the free part. A visitor who just joined sees the whole post on the next load, because the free view of a restricted post is never kept in a shared cache.

If the **Who can read this** card shows Public only, no access provider is installed or it did not answer; install or fix the plugin. If it reads "The access provider did not answer; this entry stays members", the stored level is kept and nothing changes until the provider answers again. If a member sees only the free part, the provider said no or failed: any error, timeout or wrong answer shows the free part, never the rest, so check the provider's own settings and that the member's plan covers the level or tier you chose. Imports from other publishing platforms keep each post's audience (public, members, paid or named tiers), so posts that arrive restricted need the same provider before they open.
