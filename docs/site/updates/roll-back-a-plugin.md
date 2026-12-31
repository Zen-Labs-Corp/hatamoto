---
title: Roll back a plugin
nav_title: Roll back a plugin
description: Go back to an earlier version of an installed plugin from the admin, with its data, and see what Hatamoto rolls back on its own.
next: backups-and-rollback.md, roll-back-a-theme.md
---

When an update of a plugin breaks something, you can go back to the version you ran before without touching the server. In this guide you open the kept versions of a plugin, roll back to one, and go forward again if you change your mind.

A plugin rollback changes the plugin package and the plugin's own data. It never changes the program, and it never changes your pages, posts, media or other site content. For going back to an earlier program version, see [Back up and roll back an update](backups-and-rollback.md).

## Before you start

- You are signed in as an owner. Only owners can roll a plugin back.
- The plugin has at least two kept versions. Hatamoto keeps the last 3 versions of every installed plugin, so after one update there are two. A plugin with a single version shows no **Versions** list, because there is nothing to go back to.

## Steps

1. Open **Plugins**. Find the row of the plugin and open **Versions**. If the plugin came from the registry, you can also open it from **Browse**, choose **About**, and find the same **Versions** list there.

2. Read the list. Each row shows the version, the date it was first kept, who signed it, whether a copy of the plugin's data was saved with it, and its status:

   - **Current** marks the version the site runs now. It has no button.
   - **Roll back…** opens a confirmation page for that version.
   - **Refused** with a reason means the version cannot be used, for example because the developer revoked it or its signer is no longer trusted. Nothing changes, and the reason stays on the row.

3. Choose **Roll back…** on the version you want. The confirmation page names the plugin and the version, and lists any permissions the plugin holds after the rollback when they differ from today.

4. If the version has no saved data, the page says so and asks for a separate confirmation. Tick it to continue. See the section on versions without data below.

5. Confirm. The older version becomes the live plugin and the plugin's data goes back to what it was when that version was last live. The version you left stays kept.

6. To go forward again, open **Versions** once more and roll back to the newer version. It works the same way.

## What a rollback restores

Hatamoto saves a copy of the plugin's data just before an update replaces a version. A rollback to that version puts back:

- the plugin package itself,
- the plugin's own database tables,
- the plugin's stored keys,
- the plugin's settings,
- the permissions the owner granted.

It does not undo everything the update did outside the plugin:

- content types the update added stay in place,
- approvals that the update ended stay ended, and you approve them again if you want them,
- widgets and tags the update created stay as they are.

Data the plugin wrote after the update is dropped by the rollback. Hatamoto keeps a copy of it, so the rollback can be undone: open **Versions** and roll forward to the newer version, and the data comes back with it.

## Versions without saved data

Some versions have no copy of the plugin's data, shown as **None** in the data column:

- the version was kept before plugin rollback existed,
- the plugin's data was larger than 256 MiB, so no copy was made,
- copying the plugin's database tables failed or timed out during the update.

A plugin with no database tables of its own is not in this list: its saved copy holds everything the plugin stores, so it shows a date like any other.

Rolling back to a version without saved data replaces the package and leaves the plugin's current data, its stored keys, settings and permissions as they are. The confirmation page asks you to confirm this separately and, when a copy failed, says why. An older version may not understand data a newer one wrote.

## Automatic rollback

Hatamoto rolls an update back on its own when the new version:

- fails to load, or
- fails its database migration.

The plugin returns to the version it ran before, with its data from before the update when a copy exists. The **Plugins** page shows a notice on the row for 7 days, naming the plugin, the version that failed and the version it went back to. If the earlier version cannot be used, for example because it was revoked, the notice says that instead and the plugin stays as it is.

### Failing calls

A plugin that loads can still fail when it runs. Visitors can cause failed calls too, so Hatamoto never rolls back for them on its own. When the new version fails 5 calls in a row within 10 minutes after the update, with no successful call of the plugin in between, the **Plugins** page shows a notice on the row, for example "Forms v2.1 is failing calls. You can roll back to v2.0." The notice has a **Roll back…** button that opens the confirmation page for the previous version. Nothing changes until you confirm. The notice stays until the plugin is updated or rolled back, and a restart clears it.

## Check it worked

Open the plugin and use it once. Back on **Plugins**, the **Versions** list marks the version you chose as **Current**.

Every rollback is written to the audit log as `package.rollback`, with the plugin name, the version and checksum you went to, the version and checksum you left, and whether the data was restored.

## Limits

- Hatamoto keeps the last 3 versions of each plugin. Older versions are removed when a newer one is installed.
- The saved copies of plugin data are not part of [backups](../operate/backups.md). They stay on the server. Take your own database backup before an update, as you would for any other.
- The saved copies are the reason this release is a rollback floor for the program itself. A program version older than this release fails its backups while a copy exists. Before you go back to such a version, drop the copies as described in [Back up and roll back an update](backups-and-rollback.md#roll-back-past-the-plugin-data-snapshots).
