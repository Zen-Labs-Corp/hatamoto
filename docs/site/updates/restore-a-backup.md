---
title: Restore a backup from the admin
nav_title: Restore a backup
description: Put the site back to an earlier backup from Settings > Backups, with a fresh backup first and an automatic return if the restored site does not start.
next: backups-and-rollback.md, ../operate/backups.md
---

A restore puts the database and the media back to the state of an earlier backup. In this guide you start one from the admin and check the result. The server takes a fresh backup first and goes back by itself if the restored site does not pass its health checks.

## Before you start

- The site runs under the **supervisor**, the process that starts the server and switches versions. The shipped systemd unit and the image both do.
- `HATAMOTO_RESTORE_ADMIN_URL` is set in the supervisor's environment only. It is the connection string of a database user that can create roles and databases. See [Configuration reference](../operate/configuration-reference.md).
- Media is on local disk. With `MEDIA_STORAGE=s3` the restore is refused; use the command line instead, as in [Backups](../operate/backups.md).
- The backup was taken by the version the site runs now. A backup from another version is refused.
- You are an owner.

## Steps

1. Open **Settings > Backups**.
2. Open the row menu of the backup you want and choose **Restore...**.
3. Sign in again if the page asks for it.
4. Read the notes, type the site name and choose **Restore**.

The page shows progress while the restore runs. The site is unavailable for a short time and the page may need a reload.

## What happens

1. The server takes a fresh backup, marked `pre_restore`. It is kept like the backups taken before an update.
2. The supervisor stops the site and sets the current database and media aside.
3. It restores the chosen backup and starts the site again.
4. The site must pass its health checks. When it does, the set-aside copy is deleted.

## If it rolls back

If the restored site does not start or does not pass its health checks, the supervisor puts the set-aside copy back and starts the site as it was. The Backups page then shows a warning that names the reason. If the restore fails before anything changed, the page says the site was not changed.

## Check it worked

The Backups page shows a notice for a day after the restore: **Restored** with the backup time. Open the **Audit log**: it lists **Restored a backup**, **A restore was rolled back** or **A restore failed**, with who asked for it and when. **Started a restore** is listed only when the site kept its old data, because a successful restore replaces the log that held it.

If the page says the restore could not start, read the reason it gives. A backup or another restore that is still running must finish first.

## Notes

- Off-site copies are paused after a restore. Switch them on again under **Off-site**.
- Changes made after the fresh backup starts are lost. That includes content, comments and uploads.
- Settings kept at database level, outside the site's own database, are not copied.
- To undo a restore, restore the `pre_restore` backup it made.

Backup basics are in [Backups and rollback](backups-and-rollback.md).
