---
title: Back up and roll back an update
nav_title: Backups and rollback
description: Take your own backup before an update, go back to the previous version by hand, and get a site running again when it will not start.
next: upgrading-self-hosted.md, ../operate/backups.md
---

Hatamoto undoes a failed update on its own, but you stay in charge of your data. In this guide you take a backup before an update, go back to the previous version by hand when a release misbehaves after it passed its checks, and recover a server that will not start at all.

A **rollback**, going back to the previous version, swaps program files only and never changes the database. That is safe because a patch or minor release may only add to the database structure, never remove or rename, so the previous version still works on it. [Upgrade rules and support](upgrade-rules-and-support.md) explains the rules, including the oldest version you can roll back to.

A **theme rollback** is separate: it changes only one theme package and, if you choose, its settings, never the program or the database structure. To go back to an earlier version of a theme from the admin, see [Roll back a theme](roll-back-a-theme.md).

A **plugin rollback** is separate too: it changes one plugin package and the plugin's own data, never the program or the rest of the database. Hatamoto also does it on its own when an updated plugin fails to load or fails its database migration. When an updated plugin keeps failing calls, it shows a notice with a **Roll back…** button instead. To go back to an earlier version of a plugin, see [Roll back a plugin](roll-back-a-plugin.md).

## Restore deleted content

Deleted entries and media files wait in Trash for the retention period, 30 days by default, and an owner or editor restores them there without touching a backup. After that time, or for anything else you lost, a restore from a backup is the way back. See [Restore deleted content from Trash](../admin/trash.md) for what Trash covers.

## Before you start

- A shell on the server as the service user, with the service's settings loaded. With systemd:

  ```bash
  sudo -u hatamoto bash
  set -a; . /opt/hatamoto/config/hatamoto.env; set +a
  cd /opt/hatamoto && export HATAMOTO_DATA=/opt/hatamoto/data
  ```

  With Docker, run each `hatamoto` command as `docker compose exec hatamoto hatamoto <command>`.

- `pg_dump`, from a `postgresql-client` package whose major version matches your Postgres server.
- Somewhere off the server to keep copies.

## Steps

### Back up before an update

1. Dump the database:

   ```bash
   mkdir -p -m 0700 /opt/hatamoto/data/backups
   pg_dump --format=custom --file "/opt/hatamoto/data/backups/manual-$(date +%F).dump" "$DATABASE_URL"
   ```

   Before each automatic install the **update agent**, the part of the server that checks for and downloads new releases, also takes a full backup, `$HATAMOTO_DATA/backups/<time>-pre_update.tar`. That copy covers only the moment before its own update and lives next to the data it protects, so it does not replace yours. If it cannot be taken, for example because `pg_dump` is missing, the update is not installed; see [The update agent](update-agent.md#the-pre-update-backup).

2. Copy three things off the server: the dump, the server secret directory (`HATAMOTO_SECRETS_DIR`, by default `/opt/hatamoto/data/secrets` with the shipped unit and `/data/secrets` in the image) and the uploads directory (`MEDIA_UPLOAD_DIR`; if `MEDIA_STORAGE=s3` the media is in your bucket instead, see [Keep media in object storage](../operate/media-object-storage.md), by default `/opt/hatamoto/uploads` with the shipped unit and `/app/uploads` in the image). Without the secret, a new one is generated and some links and stored credentials stop working. For a regular schedule, and for an automatic checked copy in an S3-compatible bucket, see [Backups](../operate/backups.md).

### Roll back by hand

1. Go back to the previous release:

   ```bash
   bin/hatamoto update rollback
   ```

   ```text
   staged v1.4.1; supervisor notified (health-gated switch in progress; see logs)
   releases dir: /opt/hatamoto/data/releases
   ```

   The **supervisor**, the process that starts the server and switches versions, makes the switch with the same start-up check as an update. That is what "health-gated" means: the switch only sticks once the release you go back to starts and answers its health check. The release you left is marked as failed on this server, so the agent never installs it again. The command refuses when there is no previous release, or when the previous one is older than the oldest version the running release allows. Add `--force` only to go back to a release that failed before or never ran; it does not lower that limit.

2. Stay on the previous release while you investigate. Pin its line or set the mode to notify only, as in [Pin or turn off updates](pin-or-turn-off-updates.md):

   ```bash
   bin/hatamoto update pin v1.4
   ```

### Restore a backup from the admin

To put the site back to an earlier backup, use **Settings > Backups**. Open the row menu of a backup, choose **Restore...** and sign in again if asked. You need to be an owner. Type the site name to confirm.

The server takes a fresh backup first, so the state you leave is kept. The site is then unavailable for a short time. It comes back only when its health checks pass; otherwise it returns to the state before the restore.

The restore is refused when the site does not run under the supervisor, when the supervisor has no `HATAMOTO_RESTORE_ADMIN_URL`, when the backup comes from another version, and when media lives in object storage. The page names the reason. See [Restore a backup](restore-a-backup.md) for the steps and what to check afterwards.

### If the site will not start at all

1. This is rare: the supervisor itself is broken, or the disk is full. Point the `current` link back at the previous release and restart. As the service user:

   ```bash
   cd /opt/hatamoto/data/releases
   ln -sfn "$(readlink previous)" current.new && mv -T current.new current
   ```

   Then, as an administrator:

   ```bash
   sudo systemctl restart hatamoto-api
   ```

   The `mv -T` makes the swap atomic, as the supervisor does. A `current` link you move by hand is used at the next start. With Docker, run `docker compose restart hatamoto` after the swap.

2. If that fails too, reinstall the program file or the image of the version you had before. A program file or image that changed since the last start always runs first, and your data is untouched.

### Roll back past the plugin data snapshots

The release that added [plugin rollback](roll-back-a-plugin.md) is a **rollback floor** for plugins. Once a plugin has been updated, Hatamoto keeps a copy of its data in a schema named `hm_psnap_<number>`, owned by that plugin's database role. A program version older than this release does not know those schemas: its backups fail with `permission denied for schema hm_psnap_...`, so it also refuses to install updates, and "delete its data too" on a plugin cannot finish.

Before you run `bin/hatamoto update rollback` to a release older than the one that introduced plugin rollback, drop the snapshot schemas. This also removes the saved copies, so you can no longer roll those plugins back to a kept version with data.

1. List them as the database owner:

   ```bash
   psql "$DATABASE_URL" -Atc "SELECT nspname, pg_get_userbyid(nspowner) FROM pg_namespace WHERE nspname LIKE 'hm\_psnap\_%'"
   ```

2. For each line, drop the schema as the role that owns it:

   ```bash
   psql "$DATABASE_URL" -c 'SET ROLE "<owner>"; DROP SCHEMA hm_psnap_<number> CASCADE;'
   ```

If you reverse the database migration `202612311200_plugin_versions` instead, its Down section drops every `hm_psnap_*` schema it finds the same way.

## Undo a settings change

A rollback and a backup are for the whole site. For a smaller mistake pick a smaller tool:

- **History restore** puts back a menu, term, redirect, site or theme setting, the fields of a content type or the details of a media file. Open **Site > History** and press **Restore this state**.
- **Versions** of an entry bring back the content of a page or post.
- **Backups** bring back the whole site, and are the last resort.

[Restore an earlier state of your settings](../admin/restore-earlier-settings.md) shows the steps.

## Undo a WordPress import

An import made with this release can be taken back from its job page. Open **Settings > Tools > WordPress import**, open the job and select **Undo this import**.

- Undo deletes the pages, posts, media, terms, menus and redirects the import created.
- Undo puts back the entries, redirects, menus, terms and site settings the import changed, and the theme and theme settings from **Pick your look**.
- Undo asks about anything edited since the import. Each of those items is kept unless you choose to undo it.
- Undo never touches comments, forms, content type fields, people, media files the site already had, or an installed theme.

Imports made before this release show a disabled **Undo this import**. Deleted items are removed for good, so take a backup first if you are unsure. [Undo a WordPress import](../migrate-contribute/undo-wordpress-import.md) shows the steps.

## Check it worked

Run `bin/hatamoto update status`. The `version` line shows the release you went back to, and **Settings > Updates** lists the switch as **Rolled back by hand** under **History**.

When the supervisor rolled back on its own, the status reads `rolled back v1.4.2: <reason>` and owners see a banner in the admin. Your site already runs the previous version, and the fix release installs automatically when it is published. Please open an issue with the `update status` output.

If `rollback` says `is below the rollback floor`, the previous release cannot run on the current database. Restore your database dump together with the program version it was taken with instead. The full list of refusals is in [The update CLI](manual-update-cli.md), and the dump details and restore commands are in [The update agent](update-agent.md).
