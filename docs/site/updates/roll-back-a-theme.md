---
title: Roll back a theme
nav_title: Roll back a theme
description: Switch a site back to an earlier version of an installed theme from the admin, and keep or restore the theme settings.
next: backups-and-rollback.md, pin-or-turn-off-updates.md
---

When a new version of a theme breaks a page or changes the look in a way you do not want, you can go back to an earlier version without touching the server. In this guide you open the kept versions of a theme, activate one, choose what happens to the theme settings, and go forward again if you change your mind.

A theme rollback changes the theme package, and optionally its settings. It never changes the program or the database structure. For going back to an earlier program version, see [Back up and roll back an update](backups-and-rollback.md).

## Before you start

- You are signed in as an owner. Only owners can activate a theme version.
- The theme has at least two kept versions. Hatamoto keeps every version of a theme that was installed on the site, so after one update there are two. A theme with a single version shows no **Versions** list, because there is nothing to switch to.

## Steps

1. Open **Theme > Themes**. Find the card of the theme and open **Versions**. If the theme came from the registry, you can also open it from **Browse**, choose **About**, and find the same **Versions** list there.

2. Read the list. Each row shows the version, the date it was first kept, who signed it and its status:

   - **Current** marks the version the site runs now. It has no button.
   - **Activate…** opens a confirmation page for that version.
   - **Refused** with a reason means the version cannot be activated, for example because the developer revoked it, its signer is no longer trusted, or the install rules would refuse it today (unsigned packages switched off, a signer restriction, or developer packages switched off). Nothing changes when a version is refused, and the reason stays on the row.

3. Choose **Activate…** on the version you want. The confirmation page names the theme and the version and offers two choices for the theme settings:

   - **Keep current theme settings** is the default. The settings you use now stay as they are.
   - **Restore the settings that version had** puts back the settings as they were on the date that version was last live. This choice is offered only when Hatamoto recorded settings for that version. If none were recorded, the page says so and your current settings are kept.

   If your content uses section types that the older version does not have, the page lists them. Those sections will not appear on the pages that use them until you switch back or change the content. Choose **Activate anyway** to continue.

4. Confirm. The older version becomes the live theme, and it also becomes the active theme if another theme was active before. The version you left stays kept.

5. To go forward again, open **Versions** once more and activate the newer version. It works the same way, with the same settings choice.

## Check it worked

Open the site and check a page that uses the theme. Back on **Theme > Themes**, the **Versions** list now marks the version you chose as **Current**.

Every rollback is written to the audit log as `package.rollback`, with the theme name, the version and checksum you went to, the version and checksum you left, and whether the settings were kept or restored.

History pruning removes old data after the retention period, but it always leaves the 3 newest versions of every theme. So you can always go back at least two versions from the current one, however old they are.

If a version shows a refusal reason, it was revoked, its signer is no longer trusted, or the install rules refuse it now. A developer version is also refused while the developer registry cannot be read. Pick another version, or install a fixed release of the theme.
