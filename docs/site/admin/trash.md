---
title: Restore deleted content from Trash
nav_title: Trash
description: Find an entry or file you deleted, bring it back with its history, or delete it for good, and set how long Trash keeps things.
next: content.md, media-menus-redirects.md, ../updates/backups-and-rollback.md
---

In this guide you find something you deleted by mistake, bring it back, and learn when Trash empties itself. Anyone who may delete an item may restore it. Only an owner can delete things for good.

## Before you start

- An owner or editor account. Editors see and restore only what their role lets them delete.
- Something in Trash. Delete a draft you do not need to try it out.

## Steps

### What goes to Trash

Deleting an entry (a page, a post, a person or any other kind of content) moves it to Trash. So does deleting a file in **Media**. It makes no difference who deletes: the admin, a plugin and the REST API all end in Trash. The item keeps its versions while it waits.

Trash keeps an item for 30 days by default. An owner changes this in **Settings > Backups & recovery > Versions**: set **Keep trashed items for** to a number of days from 1 to 365 and save. A daily job then deletes for good whatever has waited longer than that.

### What visitors see

The old address of a published entry answers **410 Gone**, which tells search engines the page was removed on purpose. If you add a redirect for that address, the redirect wins. An entry that was never published gives the usual "not found". The files of a deleted media item stop being served, even though they are still on the server.

### Restore an item

1. Open **Trash** in the **Site** group of the main menu. The item only appears once something is in Trash. The table shows the type, the title, who deleted it and how many days are left.

2. Press **Restore** on the row. The item comes back as it was: its status, its address, its versions, its menu links and its categories. A restored file is served again at its old address.

3. If a restore is refused, the message says why. Another live item may now use the address, so change that item's address first and restore again. Or the entry's parent page is still in Trash, so restore the parent first.

### Delete for good

Owners see **Delete forever** on each row and **Empty trash** above the table. Both ask you to confirm, and neither can be undone. Deleting a file for good removes its files from the server, unless a kept earlier version of a page still uses them.

Nothing else is needed to keep Trash tidy. The daily job `trash_purge` does the same as **Delete forever** for every item past its time, and it runs on one server at a time when you run several.

### The audit log

Each of these steps is written to the audit log (see [Settings reference](settings-users-email.md)):

| Entry | Meaning |
|---|---|
| `entity.restore` | an entry was restored |
| `entity.purge` | an entry was deleted for good |
| `media.restored` | a file was restored |
| `media.purged` | a file was deleted for good |
| `trash.emptied` | an owner emptied Trash |
| `trash.retention` | an owner changed the number of days |

## Check it worked

1. Delete a draft in **Content**. Open **Trash** and find it in the table with its days left.
2. Press **Restore**. Open **Content** and see the draft again, with its versions.
3. Publish it, delete it and open its old address in a private window. You see a "gone" page, not an ordinary "not found".

Trash is not a backup. After the retention time, or for anything Trash does not cover, see [Back up and roll back an update](../updates/backups-and-rollback.md).
