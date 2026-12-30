---
title: Prepare changes on a branch
nav_title: Branches
description: Make a branch, edit pages, menus, redirects, media alt text and some site settings on it (alt text and settings are not shown in View site yet) while the live site stays as it is, and switch back to Live.
next: content.md, media-menus-redirects.md, roles-and-permissions.md
---

In this guide you make a **branch**, a named set of changes that is kept apart from your live site, and save a few edits to it. At the end you have a branch with a page and a menu changed on it, and visitors still see the site as it was. A branch can also hold some site settings, which step 7 describes.

Behind the scenes a branch is a **changeset**, a list of changes kept apart from the live site that the admin can later publish or throw away. You can prepare changes on a branch and look at the whole site as it would be with them. The Branch page shows where someone changed the same thing on the live site, and lets you settle each case. Merging the branch into the live site comes in a later release.

## Before you start

- An owner or editor account. Other roles do not see branches.
- Something to change, for example a published page and a menu.

## Steps

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

::: steps
1. Open the **Branch** switcher in the top bar. It reads **Live** until you choose a branch. Press **New branch**, type a name such as `Spring sale` and press **Create branch**. A name has 1 to 80 characters, and two open branches cannot share one. You are switched to the new branch at once.

2. Look at the strip at the top of the page. It says **Editing branch Spring sale** and has two links, **Branch page** and **Switch to Live**. It stays on every admin page until you switch back. Your choice is kept in your sign-in session, so it follows you from page to page and ends when you sign out.

3. Open a published page under **Pages**, change its title and press **Save to branch**. The page on the live site does not change. Reload the editor and it shows your new title, because on a branch the editor reads your saved change first.

4. Open **Menus**, change an item and save to the branch the same way. Terms, redirects and the alt text of a media file work like this too. A new media upload goes live at once, because files are not kept on a branch.

5. Go back to the **Pages** list. A page you changed carries the mark **Changed on branch**. A page you made on the branch is marked **New on branch**, and a deleted one **Deleted on branch**. The same marks appear in the lists of terms, menus and redirects.

6. Press **Branch page** in the strip. The table **Changes on this branch** lists each object once, with its type, who saved it and when. Saving the same page again replaces its entry in the table and does not add a second one.

7. Owners can also save some site settings to the branch: the site title, tagline, logo and favicon under **Settings > General**, the brand and theme colours, fonts and corner sizes under **Theme > Colours and fonts**, the strings under **Theme > Strings**, and the active theme's own settings. Each field is saved on its own, so two people who change different fields do not collide. A field you changed carries **Changed on branch** and shows the live value, and **Reset** puts that field back to live. An editor can work on a branch but cannot open or save these screens, because they are for owners.

   Try an area a branch cannot hold, for example **Plugins**. The page shows **Switch to Live to change this.** and the actions are off. The same goes for the rest of Settings (email, sign-in, privacy, SEO, locales, language, URLs, the domain, design tokens and additional CSS), for switching themes and the other theme screens, and for content types, plugins, users, forms, webhooks, comments, scheduled publishing, term assignments and media captions. They can only be changed on Live.

8. Press **Switch to Live** in the strip, or choose **Live** in the switcher. The strip goes away and the admin shows the live site again. Your branch stays open. Choose it in the switcher to continue, or open **All branches** there to see every branch, its owner and how many changes it holds. **Show merged and discarded** adds the closed ones.
:::

## View the site on a branch

Open the site as it would look with the branch applied, and share it with people who have no account.

::: steps
1. While you are on a branch, press **View site** in the strip. The site opens in a new tab with the branch applied: changed pages, new pages, menus, terms and redirects show as you saved them, and a page you deleted on the branch is gone.

2. A bar at the top of every page says **Branch: Spring sale**, with a link back to the Branch page and **Exit branch view**. The view lasts 2 hours, and it ends sooner when you press **Exit branch view**, press **Switch to Live** in the admin or the branch is merged or discarded. Forms, comments and sign-in do nothing in this view.

3. To show the branch to someone else, open the Branch page and press **Share preview link**. Give the link a name, pick 1, 7 or 30 days and, if you like, set a password. Copy the link from the page that opens: it is shown once. The person who owns the branch and any Owner can create links, if their role may share previews.
:::

A link ends when you revoke it, when it expires or when the branch is merged or discarded. Visitors then see "This preview has ended". Links are listed, and revoked, under **Preview sites**.

Some things stay live in the branch view, because a branch cannot hold them yet:

- term assignments, bylines, SEO settings and language overrides;
- search, which shows live results and says so;
- the sitemap, feeds, `robots.txt` and `llms.txt`, static export and IndexNow pings.

Site and theme settings saved on a branch are not shown in the branch view yet. Menus placed in a page with the menu widget also show the live menu for now. The site header and footer menus show the branch.

## Review a branch

The Branch page shows what the branch would change and where it clashes with the live site.

::: steps
1. Open the Branch page. Changes are grouped under **Pages**, **Menus**, **Terms**, **Redirects**, **Media**, **Theme settings** and **Site settings**, each with its count in brackets, for example **Pages (3)**. A group with nothing in it is left out.

2. Open a change. A table shows each field that differs, with a **Live (now)** column for the value on the live site today and a **Branch** column for your value. Live (now) is read when the page opens, so it includes what other people saved on Live since you started.

3. If the page would also change other pages, for example a changed menu or a page that others point at, a line says **This change also changes 3 pages.** and lists the first few.

4. A change that clashes with the live site carries a badge:

   - **Changed on live since 3 Dec 2026**: someone saved the same thing on Live after your branch took it.
   - **Deleted on live**: the object is gone from the live site.
   - **URL taken on live**: the address of your new or moved page is now used by something else.
   - **Content type changed on live**: the type of the entry changed on Live after you edited it.

5. Settle each clash with one of three buttons:

   - **Keep branch** takes your version. Your values now replace the live ones for the fields you changed, and the clash is gone. It is not offered where it cannot work, for example for an object deleted on live.
   - **Take live** drops your change after you confirm. Live stays as it is. If the change was a new page, the page is gone from the branch.
   - **Edit** opens the editor on the branch. A **Live (now)** card shows the live values of the fields you changed, so you can write the version you want and save it.

6. Press **Branches** in the admin to see every branch. The **Conflicts** column counts the clashes of each open branch. A **?** means the count could not be worked out in time. Open the branch to see them.
:::

Nothing is stored about a clash. It is worked out each time you open the page, so it follows the live site. Keep branch and Take live need the permission that saves that kind of object, so an editor cannot settle a settings change. Taking live on a new parent page leaves its new child pages on the branch, and they need fixing before the branch can be merged.

**Merge into live** stays off until the next release.

## Check it worked

Press **View site** in the strip and the changed page shows the new title. Open the changed page in a private window. It shows the old title, and the menu on the site is the old menu. In the admin, switch back to the branch: the editor shows the new title and the **Branch page** lists both changes.

A site can have 20 open branches at most. At the limit, **New branch** shows "You have 20 open branches, the most a site can have." and creates nothing.

If you see **Someone saved first** when you save, another person saved the same object on the branch after you opened it. Reload to see their version, then make your change again. If the switcher says "That branch is not open", the branch was closed while you were away, and you are back on Live.

Every editor sees every open branch and can work on it. Editors and owners can create and switch branches. See [Roles and permissions](roles-and-permissions.md) for the full list of who can do what.
