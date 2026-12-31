---
title: Restore an earlier state of your settings
nav_title: Restore earlier settings
description: Put a menu, term, redirect, content type, media file's details or a site or theme setting back to how it was at an earlier time, check what would change first, and undo the restore if you change your mind.
next: branches.md, media-menus-redirects.md, roles-and-permissions.md
---

In this guide you open an earlier state of a menu, term, redirect, content type, media file's details or setting from **History** and put it back. At the end the object matches how it was at that time, and the restore sits in History as a change you can undo.

## Before you start

- An owner account. **History** is for owners, and you also need the permission for the thing you restore, such as managing menus or content types.
- A change to look back at. History lists what changed from the day it began to be kept. It shows that day at the bottom of the list.

## What you can restore

| Kind | What comes back |
|---|---|
| Menu | The menu and its items. |
| Term | The term's saved values, including its parent if that parent still exists. |
| Redirect | The addresses and the type of redirect. |
| Content type | The field definitions. |
| Media file | The alt text, caption and credit saved with the file. |
| Site settings | The settings a branch can hold: site title, tagline, logo, favicon and the like. |
| Theme settings | The settings of the active theme. |

Settings of a theme that is not active, and the published state of a page or post, have no restore button. Use **Themes** to switch themes and the **Versions** list of the entry to bring back a page.

## Steps

::: steps
1. Open **Site > History**. To see one object only, press **History** in the header of its menu, redirect, term, content type or theme settings page. The list then shows just that object.

2. Find the change whose state you want. Press **Restore this state** on its row. The row shows the state as it was after that change.

3. Read the confirm page. A table lists each field with its value **Now** and the value it would get when **Restored**. A content type shows its field changes as lists. Fields with no difference are not listed.

4. If someone edited the same thing after that time, a line says **Edited since by** a name and a date, and a switch **Overwrite their edit** sits next to it. Turn it on for each part you want to overwrite. Leave it off to keep their edit.

5. Look for **Fields that would disappear from the form**. A content type restore lists the fields that existed now but not then. Entries keep their stored values, but the editor stops showing those fields.

6. Press **Restore this state**. History opens on the object with the message **Earlier state restored.**
:::

## When a restore is refused

The confirm page says why and nothing is changed:

- **This no longer exists.** The object was deleted. There is nothing to put the state back onto.
- **This state is older than the history that is kept.**
- **These settings belong to a theme that is not the active one.**
- **This state no longer passes the current rules.** For theme settings or a content type. The page lists the reasons.
- **This content type is built in.**
- **A restored setting does not pass the theme's current rules.** Nothing was restored, and a retry gives the same result.
- **It already matches that state.**
- **Something changed while you were looking at this page.** Check the changes again and confirm again.
- **Someone else edited a part since.** Turn on **Overwrite their edit** for each part and confirm again.

## What a restore does not bring back

The confirm page lists these under **Left out** and **Not restored**:

- The on or off state of a redirect.
- The order of terms.
- The file of a media file, such as its name, address and sizes, and the folder it is in. Only its alt text, caption and credit come back.
- Site settings outside the list in the table above, such as email, sign-in and locales.
- A part that points at something that is gone, such as a term whose parent was deleted.

## Check it worked

Open **Site > History** on the object. The restore is a new change at the top of the list, and nothing before it was removed. Menus, terms, redirects and site and theme settings are restored through an edit changeset, as described in [Branches](branches.md), and it can be reverted there. Press **Restore this state** on the row from before the restore to undo it.
