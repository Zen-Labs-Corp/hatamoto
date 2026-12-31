---
title: Undo a WordPress import
nav_title: Undo a WordPress import
description: Take back a WordPress import from its job page, choose what to do with pages you edited since, and check that your site is back as it was.
next: wordpress-import.md, ../updates/backups-and-rollback.md
---

In this guide you take back a WordPress import from its job page. Undo deletes what the import created and puts back what it changed, and it asks you before it touches anything you edited since.

## Before you start

- An import made after this release. Older imports cannot be undone; see the last section.
- Permission to run imports. Only an owner sees the import screens.
- Permission to manage themes, if you also want your theme and theme settings put back after **Pick your look**. Without it, undo skips that part and lists it as blocked.
- Your password. Undo asks for it before it runs.

## Steps

1. Open **Settings > Tools > WordPress import** and open the job you want to undo.
2. Select **Undo this import**. A preview opens and nothing has changed yet.
3. Read the counts. The table shows, for each kind of item, how many are deleted and how many are restored.
4. If the import moved a menu location (for example the header menu) away from a menu you had, **Menu locations given back** lists it. Undo puts the location back on your menu.
5. Look at **Edited since the import**. It lists every item someone changed after the import ran, a later re-sync included. Each one is set to **Keep my edit**. Select **Undo it** for the items you want put back to the way the import left them or deleted.
6. Check **Cannot be undone** for items undo cannot handle, with the reason for each.
7. Select **Undo**, then enter your password when asked.

If your server stops during the undo, open the same job again. The card reads **Finish undo**, and a second run picks up the items that are left.

## What is not undone

- Comments, forms, content type fields and people. The preview lists them under **Not undone**. Comments on a deleted page or post go with it.
- Media files the site already had. If the import found a file it had stored before, it reused that file, and undo leaves it alone.
- Changes to the alt text or caption of an existing media file.
- The installed theme. Undo puts back the previous active theme and its settings, but a theme the import installed stays installed.
- Imports of a CSV file, taxonomy merges and imports from other platforms. They have no undo.

## Check it worked

- The job page shows **Undone on** and the date, and the Undo button is gone.
- **Site > History** shows the restores, so you can see what came back.
- A **Re-sync from the old site** imports the content again. Undo removes the record of what was imported, so the re-sync creates the pages again and does not treat them as deleted by you.

## If Undo is disabled

- **This import ran before undo was available.** The import started before this release and recorded nothing to undo. Restore a backup instead; see [Back up and roll back an update](../updates/backups-and-rollback.md).
- **Undo is not available: this import could not record everything it changed.** The import finished, but recording failed part way, so a partial undo could leave a mix of old and new content. Undo is switched off for that job.
- **Undone on a date.** The import was already undone. Run a new import if you want the content back.
- **Finish undo.** An earlier undo stopped before it finished. Select it to continue where it stopped.
