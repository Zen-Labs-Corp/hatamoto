---
title: Roles and permissions
nav_title: Roles and permissions
description: What each of the six built-in roles may do with content, reviews, settings, plugins and API keys.
---

This page lists what each role may do on a stock install. To invite people and give them a role, follow [Users and API keys](users-and-api-keys.md).

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

## Overview

Every account has one **role**, which decides what the account may do. There are six built-in roles, shown here in the order of the filter on the users list:

| Role | The admin describes it as |
|---|---|
| Owner | manages content, users and settings |
| Editor | manages content |
| Author | writes and publishes own content |
| Contributor | writes, sends for review |
| Reviewer | approves others' changes |
| Read-only | sees the admin, changes nothing |

The tables below show the default rules, the ones a stock Hatamoto install uses. A wrapper module, a custom build of Hatamoto, can replace these rules, so check with whoever runs your site if it uses one.

Three words recur in the tables:

- **Yes**: the role may do it for any entry or file.
- **Own**: the role may do it only for entries or files that the account created. "Created" means the account that made the entry, not the byline. An entry with no known creator is nobody's own.
- **Own drafts**: like Own, and only while the entry is still a draft.

## Content

Every role can see entries, drafts, the media list, menus, redirects, content types, taxonomy terms, the forms list, the dashboard and analytics. Every role can also change their own profile and password.

| Action | Owner | Editor | Author | Contributor | Reviewer | Read-only |
|---|---|---|---|---|---|---|
| Create an entry | Yes | Yes | Yes | Yes | No | No |
| Edit an entry | Yes | Yes | Own | Own drafts | Yes | No |
| Publish or unpublish an entry | Yes | Yes | Own | No | Yes | No |
| Delete an entry | Yes | Yes | Own | Own drafts | No | No |
| Restore an earlier version | Yes | Yes | Own | Own drafts | Yes | No |
| Restore from Trash (an entry or a file, where the role may delete it) | Yes | Yes | As delete | As delete | As delete | No |
| Delete forever, Empty trash | Yes | No | No | No | No | No |
| Upload media | Yes | Yes | Yes | Yes | Yes | No |
| Change or delete media | Yes | Yes | Own | Own | Own | No |
| Duplicate, export, reorder or share a preview link | Yes | Yes | No | No | No | No |
| Share a preview site (the whole site, drafts included) and revoke it | Yes | Yes | No | No | No | No |
| Link translations, take over or hand back an entry | Yes | Yes | No | No | No | No |
| Assign taxonomy terms, insert internal links | Yes | Yes | No | No | No | No |
| Preview a page in the render or theme preview | Yes | Yes | No | No | No | No |
| Manage menus, redirects and link rules | Yes | Yes | No | No | No | No |
| Manage forms and read their submissions | Yes | Yes | No | No | No | No |
| Manage reusable blocks, section templates and style presets | Yes | Yes | No | No | No | No |
| Manage people and bylines | Yes | Yes | No | No | No | No |
| Read and moderate comments, manage comment blocklists | Yes | Yes | No | No | No | No |
| Create and switch branches (`branch.use`) | Yes | Yes | No | No | No | No |
| Merge a branch into live and undo a merge (`branch.merge`) | Yes | No | No | No | No | No |

On a branch, saving the site title, colours and fonts, theme strings or the active theme's settings needs an Owner, as on Live: an editor on a branch cannot open or save those screens. Applying a branch needs the permission that saves each of its changes, whoever presses the button: merging, approving the last review stage and undoing a merge are refused when the branch holds a change you could not save yourself. A branch with a site or theme setting therefore needs an Owner, and deleting an entry on a branch needs the permission to delete it. Editors can send a branch for review, approve a branch that holds only entries and discard their own branches. Scheduling an entry counts as publishing. A contributor never publishes, so a contributor's entry always waits for someone with publish rights.

Managing the taxonomies themselves, meaning the groups of terms such as categories and tags, is for owners only. Editors can assign existing terms to entries.

## Review

Review is a switch at **Settings > Review** (`<admin>/settings/review`). It is off by default. While it is off, none of the rules below hold anyone back. While it is on, publishing, scheduling or changing published content from a role without the bypass right waits for a decision.

| Action | Owner | Editor | Author | Contributor | Reviewer | Read-only |
|---|---|---|---|---|---|---|
| Send a change for review | Yes | Yes | Own | Own | Yes | No |
| Publish without review | Yes | No | No | No | Yes | No |
| Decide a review | Yes | Yes | No | No | Yes | No |

With Review on, editors, authors and contributors are held, and only owners and reviewers publish directly. An editor is not a bypass role. A contributor can send their own entry for review at any status, including a published one.

## Site administration

These are for owners only. Editors, authors, contributors, reviewers and read-only accounts do not get them.

- Every screen under **Settings** that has a rule of its own: General, Branding, Locales, Email, Privacy and tracking, SEO, Performance, Updates, Jobs, Hosting, Backups, Export, Search and replace, Public content API, Review, Site access and Admin address.
- Users, including inviting, deleting and giving the owner role.
- Content types (the kinds of content, such as pages and posts) and taxonomies.
- Themes, colours and fonts, the design system and layout parts.
- API keys and webhooks.
- The audit log, cache flushing, the WordPress import, kits and the robots policy.
- Settings for analytics, comments, forms and media.

Some editor rights look like administration but are not: reusable blocks, section templates, style presets, people and bylines, forms, link rules, and reading the comment settings.

## Plugins

Installing, removing and configuring plugins, granting them permissions and reviewing their changes are owner only.

The plugin list itself is for owners. An editor can open a plugin's own admin page when the plugin's manifest lists the editor role for its UI, and call a plugin route when that route's `roles` list includes the editor role. Authors, contributors, reviewers and read-only accounts never see plugin pages.

A plugin's own permissions, such as writing entities, are grants you give the plugin. They are separate from the roles of people.

## API keys

An API key has no role of its own. It acts within two limits at once:

- The **current** role of the account that created it. A key can never do what its creator may not.
- The scopes you chose for the key. A **scope** limits what a key may do, such as reading entries or writing media.

Because the role is read each time the key is used, demoting the creator narrows the key at once. If the creator is deleted or their access ends, the key stops working.

By default only owners can create keys, so in practice keys carry an owner's role. Some points to know:

- The scopes `read:seo`, `write:seo`, `write:terms`, `write:forms`, `write:settings` and `write:themes` work only when the creator is an owner, even if the key holds `*`.
- Some actions have no scope, so no key can do them whatever its creator is: managing users, settings that `write:settings` and `write:seo` do not cover (such as email, cookie consent and the age gate), plugins, removing themes (`write:themes` lets an owner-created key list, install, activate and configure themes; the design tokens route `PUT /api/v1/settings/site/theme` needs `write:settings`), keys and webhooks, deleting, exporting and sharing entries, and deciding a review. A key never approves a change.
- With Review on, a key's publishing follows its creator's role. Keys made by an owner or reviewer publish directly. Keys made by an editor, author or contributor are held. [Edit your site with AI safely](../ai-seo/edit-your-site-with-ai-safely.md) shows how to use this.

For the list of scopes and the command line, see the [Settings reference](settings-users-email.md).

## Limits and errors

- A site always keeps one owner. The last owner cannot be deleted or demoted. An owner with an access end date needs another owner who has no end date.
- Only an owner can give the owner role. Anyone else is stopped with **Not allowed**.
- A screen above your role shows a **Not allowed** page.
- The admin is in English only, whatever locales the site has. Roles do not change that. See [Localization](localization.md).

## Related

- [Users and API keys](users-and-api-keys.md): invite a person, change a role, create a key.
- [Settings reference](settings-users-email.md): the users table, key scopes and the command line.
- [Auth and security](../architecture/auth-and-security.md): how sign-in, sessions and keys are checked.
