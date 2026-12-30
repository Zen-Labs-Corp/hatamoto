---
title: Prepare changes on a branch
nav_title: Branches
description: Make a branch, edit pages, menus, redirects, media alt text and some site settings on it while the live site stays as it is, and switch back to Live.
next: content.md, media-menus-redirects.md, roles-and-permissions.md
---

In this guide you make a **branch**, a named set of changes that is kept apart from your live site, and save a few edits to it. At the end you have a branch with a page and a menu changed on it, and visitors still see the site as it was. A branch can also hold some site settings, which step 7 describes.

Behind the scenes a branch is a **changeset**, a list of changes kept apart from the live site that the admin can later publish or throw away. This release lets you prepare changes on a branch. Viewing the whole site as it would look on the branch, handling two people changing the same thing, and merging the branch into the live site come in later releases.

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

## Check it worked

Open the changed page in a private window. It shows the old title, and the menu on the site is the old menu. In the admin, switch back to the branch: the editor shows the new title and the **Branch page** lists both changes.

A site can have 20 open branches at most. At the limit, **New branch** shows "You have 20 open branches, the most a site can have." and creates nothing.

If you see **Someone saved first** when you save, another person saved the same object on the branch after you opened it. Reload to see their version, then make your change again. If the switcher says "That branch is not open", the branch was closed while you were away, and you are back on Live.

Every editor sees every open branch and can work on it. Editors and owners can create and switch branches. See [Roles and permissions](roles-and-permissions.md) for the full list of who can do what.
