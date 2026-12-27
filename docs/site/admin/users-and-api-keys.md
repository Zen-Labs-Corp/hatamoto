---
title: Invite people and create API keys
nav_title: Users and API keys
description: Invite a colleague to the admin with the right role, and give a script or another service its own key to your site.
next: webhooks.md, ../operate/email.md
---

In this guide you invite a colleague to the admin and create a key that lets a program, such as a script or another service, read your content. At the end your colleague can sign in, and the program has a key that you can withdraw at any time.

## Before you start

- An owner account. Only owners can manage users and keys.
- Your colleague's email address.
- For the key test: a terminal with `curl`, on any computer that can reach your site.

## Steps

### Invite a person

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

1. Open **Settings > Users** (`<admin>/settings/users`) and press **Invite user**.

2. Enter your colleague's **Email** and choose a **Role**, which decides what their account may do. Give the owner role only to people who must change settings.

   - **Editor** manages content: pages, posts, media, menus, forms, redirects and analytics.
   - **Owner** can do everything an editor can, plus users, settings, themes, plugins, API keys and content types (the kinds of content, such as pages and posts).
   - **Author** writes and publishes their own content. They can also delete and restore their own entries.
   - **Contributor** writes drafts and edits their own; an editor or reviewer publishes them. They cannot publish, also not by scheduling.
   - **Reviewer** edits and publishes anyone's content, but cannot create or delete entries.
   - Author, Contributor and Reviewer can upload media and change or delete only the media they uploaded. "Their own" means the person who created the entry; entries with no known creator are changed only by owners, editors and reviewers.
   - **Read-only** sees the admin and changes nothing. They keep their own profile, password and two-step sign-in.

   People with the newer roles never see plugin pages. An API key made for a user acts with at most that user's role.

3. Press **Send invitation**. The users list opens with the invitation link in a banner. The link works once and expires after 7 days.

4. Copy the link now, because it is shown only once. If the site can send email, your colleague also receives it by email and the banner says so. If not, send the link yourself through a private channel.

5. Your colleague opens the link, enters their name, chooses their own password (at least 12 characters) and is signed in.

Until they accept, the invitation appears under **Pending invitations**, with **Send a new link** and **Revoke**. To set a password for someone yourself instead, use **Add with a password instead** in the invitation form.

### Access that ends

For a contractor or a guest, set **Access ends on** in the invitation form or on the person's edit page. Their access stops at the end of that day in the site time zone. The date must be today or later.

- From then on sign-in is refused with the usual neutral message, and anyone already signed in is signed out on their next request.
- API keys that person created stop working at once. The hourly job then deletes their sessions, revokes the keys and records the change in the audit log as `user.access_ended`.
- Three days before the end, the other owners get an email, when the site can send email.
- To restore access, choose a later date or tick **Clear date** on the edit page and save. Old sessions and keys do not come back, even when you extend the date before the hourly job has run: saving the new date removes them. The person signs in again and new keys are made.
- An owner with an end date needs another owner without one. The form says so if that is not the case.
- Only an owner without an end date can set, extend or clear end dates. An owner who has an end date cannot change any date, their own included, and can only add, invite or promote someone whose end date is set and no later than their own.
- An end date limits sign-in. It does not contain a malicious owner: any owner can still create a password reset link for another owner, install plugins and change settings while their access lasts. A reset link does not extend anyone's access, and a user whose end date has passed still cannot sign in after a reset. Give an end date to people you would trust with owner access for that long.
- The JSON users endpoints take `access_ends_at` (an RFC 3339 time with a zone; `null` clears it), owners only.

### Change or remove a person

1. Find the person in the users list. Each row has three actions. The last owner can never be deleted or made an editor: make someone else an owner first.

   - **Edit** changes the name, email and role.
   - **Reset password** creates a one-time link that works for one hour. It is emailed when the site can send email, and always shown to you once.
   - **Delete** removes the account after a confirmation. Their content stays on the site.

### Create an API key

1. An **API key** is a secret string that a program sends with each request to act on your site. Its **scope** limits what it may do. Open **Settings > Integrations > API keys** (`<admin>/settings/api-keys`) and press **New API key**.

2. Fill in the form, then press **Create key**:

   - **Name**: what the key is for, such as "Price list script".
   - **Access**: tick only what the program needs. For this guide, tick **Read entities**, which lets the program read your content and nothing else.
   - **Expires**: Never, In 30 days, In 90 days or In a year.

3. Copy the key from the banner. It is shown once and cannot be shown again.

4. Test it from a terminal, with your key in place of `<your-key>` and your own site address. The answer is a list of your content in JSON, a plain text format that programs read.

   ```bash
   curl -H "X-API-Key: <your-key>" https://example.com/api/v1/entities
   ```

5. Store the key where the program can read it, and nowhere else. The key acts with the rights of the person who created it, up to its scopes, so treat it like a password.

6. When a program no longer needs its key, use the key's row in the list: **Revoke** stops it at once, **New secret** replaces it with a fresh one (the old secret stops working), and **Delete** removes it.

### Change SEO settings with a key

A key with **Change SEO settings** can edit the site's search settings. Only the fields you send change, and `null` removes an entry from a list of settings. This example turns the 404 monitor off (stored as `disabled`) and sets the title separator:

```bash
curl -X PATCH -H "X-API-Key: <your-key>" -H "Content-Type: application/json" \
  -d '{"monitor404": {"disabled": true}, "separator": "-"}' \
  https://example.com/api/v1/settings/seo
```

A wrong field answers `422` with a `fields` list that names each one. **Read SEO settings** is enough for `GET` on the same address.

### Routes a key can reach

Of the routes that need sign-in, a key reaches only these; any other answers `403 {"error":"forbidden"}`, whatever its scopes.

| Method and path | Scope |
|---|---|
| `GET /api/v1/entities/` | `read:entities` |
| `GET /api/v1/entities/{id}` | `read:entities` |
| `GET /api/v1/entities/{id}/versions` | `read:entities` |
| `GET /api/v1/entities/{id}/versions/{version}` | `read:entities` |
| `GET /api/v1/history` | `write:settings` (owner-created keys) |
| `GET /api/v1/history/{kind}/{id}` | `write:settings` (owner-created keys) |
| `GET /api/v1/timeline` | `write:settings` (owner-created keys) |
| `GET /api/v1/render/theme` | `read:entities` |
| `POST /api/v1/render/preview` | `read:entities` |
| `POST /api/v1/entities/` | `write:entities` |
| `PUT /api/v1/entities/{id}` | `write:entities` |
| `PATCH /api/v1/entities/{id}` | `write:entities` |
| `PATCH /api/v1/entities/{id}/status` | `write:entities` |
| `POST /api/v1/entities/{id}/restore/{version}` | `write:entities` |
| `POST /api/v1/linking/suggest/{entity_id}` | `read:entities` |
| `POST /api/v1/linking/insert` | `write:entities` |
| `GET /api/v1/settings/seo` | `read:seo` |
| `PATCH /api/v1/settings/seo` | `write:seo` |
| `GET /api/v1/settings/site` | `write:settings` |
| `PATCH /api/v1/settings/site` | `write:settings` |
| `GET /api/v1/settings/site/theme` | `write:settings` |
| `PUT /api/v1/settings/site/theme` | `write:settings` |
| `GET /api/v1/settings/tracking` | `write:settings` |
| `PUT /api/v1/settings/tracking` | `write:settings` |
| `GET /api/v1/settings/site-access` | `write:settings` |
| `PUT /api/v1/settings/site-access` | `write:settings` |
| `GET /api/v1/themes/` | `write:themes` |
| `GET /api/v1/themes/{name}/settings` | `write:themes` |
| `PUT /api/v1/themes/{name}/settings` | `write:themes` |
| `POST /api/v1/themes/upload` | `write:themes` |
| `POST /api/v1/themes/install` | `write:themes` |
| `POST /api/v1/themes/{name}/activate` | `write:themes` |
| `GET /api/v1/media/` | `read:media` |
| `POST /api/v1/media/upload` | `write:media` |
| `GET /api/v1/forms/` | `read:forms` or `write:forms` |
| `GET /api/v1/forms/{id}` | `read:forms` or `write:forms` |
| `GET /api/v1/forms/{id}/submissions` | `read:forms` |
| `POST /api/v1/forms/` | `write:forms` |
| `PUT /api/v1/forms/{id}` | `write:forms` |
| `DELETE /api/v1/forms/{id}` | `write:forms` |
| `GET /api/v1/redirects/` | `read:entities` or `write:redirects` |
| `GET /api/v1/redirects/explain` | `read:entities` or `write:redirects` |
| `POST /api/v1/redirects/` | `write:redirects` |
| `PUT /api/v1/redirects/{id}` | `write:redirects` |
| `DELETE /api/v1/redirects/{id}` | `write:redirects` |
| `GET /api/v1/menus/` | `read:entities` or `write:menus` |
| `GET /api/v1/menus/{id}` | `read:entities` or `write:menus` |
| `POST /api/v1/menus/` | `write:menus` |
| `PUT /api/v1/menus/{id}` | `write:menus` |
| `DELETE /api/v1/menus/{id}` | `write:menus` |
| `POST /api/v1/menus/{id}/items` | `write:menus` |
| `PUT /api/v1/menus/{id}/items` | `write:menus` |
| `PUT /api/v1/menus/{id}/items/{itemId}` | `write:menus` |
| `DELETE /api/v1/menus/{id}/items/{itemId}` | `write:menus` |
| `POST /api/v1/menus/{id}/items/reorder` | `write:menus` |
| `GET /api/v1/terms/` | `read:entities` or `write:terms` |
| `POST /api/v1/terms/` | `write:terms` |
| `PUT /api/v1/terms/{id}` | `write:terms` |
| `DELETE /api/v1/terms/{id}` | `write:terms` |
| `GET /api/v1/schemas/` | `read:entities` |
| `GET /api/v1/schemas/{id}` | `read:entities` |

The three history routes are read-only. `GET /api/v1/history` lists the recorded versions of settings, menus, terms, redirects and other site objects, newest first. Its parameters are `kind`, `object_id` (needs `kind`), `from` and `to` (RFC 3339), `limit` (1 to 200, default 50) and `cursor`. `GET /api/v1/history/{kind}/{id}` returns one object as it was at `as_of` (RFC 3339, or `YYYY-MM-DD[THH:MM]` in the site timezone; the default is now) and answers `404` when it had no state then. `GET /api/v1/timeline` is the feed of the admin History page, with `kind` (repeatable), `from`, `to`, `limit` and `before` (the cursor of the previous page). A list answers `{"data": [...], "meta": {"next_cursor": "..."}}`, and `next_cursor` is `null` on the last page. Only owners, and keys an owner created with `write:settings`, can read history, because the recorded settings are the ones that scope guards. A key with only `read:entities` gets `403`. An editor, and a key an editor created, get `403`. Each kind also needs what its own route needs: `theme_settings` and `theme_active` need `write:themes`; `site_config` needs `write:settings`; `menu`, `menu_item`, `term`, `redirect`, `entity_schema` and `entity_published` need `read:entities` (or `write:menus`, `write:terms`, `write:redirects` for the first four of those); `media_meta` needs `read:media`. A key that cannot read a kind never sees rows of that kind: the kind is left out of an unfiltered list or timeline, a `kind=` filter for it returns no rows (a timeline with several `kind=` values keeps the ones the key can read), and `/history/{kind}/{id}` answers `404`. When the owner caps how long history is kept, `as_of` before the cap answers `410`, the timeline starts at the cap, and the list leaves out states that ended before it.

`write:X` includes `read:X`, except that `write:forms` does not include `read:forms`; `*` includes all (owner-only scopes need an owner creator). `write:settings` also reads the site settings; there is no read-only settings scope. It also reads and changes Tracking and Site access; `PUT` on those merges, so omitted fields keep their stored value. The site access password is write-only: responses say only `has_password`. It does not include Settings > SEO. `write:themes` lists installed themes, installs and activates them, and reads and changes a theme's setting values; `PUT` merges the sent keys and validates them against the theme's settings schema (422 lists the fields), and a `null` value removes the stored value so the default applies again. It does not change the design tokens (`write:settings`). Upload takes the raw `.hmp` with `Content-Type: application/octet-stream` (at most 64 MB) and follows the same signature rules as Admin > Theme > Themes: signed by a trusted key, or unsigned only while the owner's opt-in is on. For example: `curl --data-binary @kumo.hmp -H "Content-Type: application/octet-stream" -H "X-API-Key: <your-key>" https://example.com/api/v1/themes/upload`. Install takes `{"name": "<theme>"}` from the configured registry, never a URL. Both accept themes only; a plugin or kit package is refused. When replacing a theme needs confirmation (a downgrade or another signer), the answer is 409 `confirmation_required` until you send the request again with `?confirm=true`. Activate answers 409 `missing_sections` with the list of section types the theme lacks until you send `{"force":true}`. Uploading a newer version of the active theme goes live at once. Uninstalling, the unsigned opt-in and developer mode stay in the admin. A theme that prints a setting as raw HTML lets a `write:themes` key change the markup of your public pages, so give the scope only to programs you trust. Every change made with a key is recorded in the audit log as that key. Form, redirect, menu, menu item, term and schema ids are UUIDs. Schema writes and `/api/v1/entities/{id}/terms` stay closed to keys. Form submissions stay read-only for keys (`read:forms`); deleting a form also deletes its submissions. This example creates a redirect:

```bash
curl -X POST -H "X-API-Key: <your-key>" -H "Content-Type: application/json" \
  -d '{"source_path":"/old-contact","target_url":"/contact","status_code":301}' \
  https://example.com/api/v1/redirects/
```

This example replaces every item of a menu:

```bash
curl -X PUT -H "X-API-Key: <your-key>" -H "Content-Type: application/json" \
  -d '{"items":[{"key":"a","label":"About","link_type":"custom","url":"/about"},{"parent_key":"a","label":"Team","link_type":"custom","url":"/team"}]}' \
  https://example.com/api/v1/menus/<menu-id>/items
```

The list replaces every item in one transaction, a parent comes before its children, and a bad item changes nothing.

### Edit safely when several programs write

Every entity has a version that counts the versions of its content (its `attributes`). `GET /api/v1/entities/{id}` and every successful update, status change and restore return it as the `ETag` header, a strong tag such as `"9"` (creating an entry sets none). Send it back as `If-Match` and the change is applied only if nobody changed the entry in between:

```bash
curl -i -H "X-API-Key: <your-key>" https://example.com/api/v1/entities/<id>
# ETag: "9"

curl -X PATCH -H "X-API-Key: <your-key>" -H "Content-Type: application/json" \
  -H 'If-Match: "9"' -d '{"attributes": { ...every attribute you read, with your change... }}' \
  https://example.com/api/v1/entities/<id>
```

With `application/json`, `attributes` is replaced as a whole, so send back everything you read with your change. Per-entry SEO fields (such as `meta_title`) are attributes too and advance the version.

If the entry has moved on, nothing is written and the answer is `412` with the current version, also as the `ETag` header:

```json
{"error":"entity changed: current version is 10","current_version":10}
```

Read the entry again, redo the change and retry. The check is atomic with the write: of two writers holding the same tag, exactly one succeeds.

To change only some attributes, send a merge patch instead:

```bash
curl -X PATCH -H "X-API-Key: <your-key>" -H "Content-Type: application/merge-patch+json" \
  -H 'If-Match: "9"' -d '{"attributes": {"room": "B", "notes": null}}' \
  https://example.com/api/v1/entities/<id>
```

- Only `attributes` merge; other fields work as usual.
- Only the keys you send change. `null` removes a key (except `page_doc: null`, which keeps the stored document), nested objects merge and arrays replace whole. `"attributes": null` is refused with `400`.
- `PUT` always replaces `attributes` as a whole.
- The merged result is validated like a full write. A merge that removes a required attribute answers `400` and names it.
- Send `If-Match` with a merge. Without it a merge can overwrite another program's change to a different attribute.

How `If-Match` works:

- `If-Match` works on `PUT` and `PATCH /api/v1/entities/{id}`, `PATCH /api/v1/entities/{id}/status` and `POST /api/v1/entities/{id}/restore/{version}`. On a restore, the `{version}` in the address is the version to restore and `If-Match` is the current version you expect.
- The header is optional. Without it a change is applied as before. `If-Match` on `DELETE` is ignored.
- Send one tag (`"9"`) or `*` (any existing entry). When the response is compressed, the tag may arrive weakened as `W/"9"`; send it back exactly as received, both forms mean version 9. A list of tags or anything else malformed answers `400`.
- The tag follows the attribute (content) version. Changes to the name, slug, locale, the separate `metadata` column, parent, byline and status do not advance it, so two such changes made with the same tag can both succeed. Use the tag to protect content edits.
- A change that only moves the entry (`position`, optionally with `parent_id` or `clear_parent`) does not check the tag.
- A restore never overwrites an edit stored while it ran. Without `If-Match` (or with `*`) it answers `409` with `current_version`; with a stale tag, `412`.
- `If-Match: *` on an entry that does not exist answers `404`.
- The API sends no CORS headers, so a web page on another origin cannot read the `ETag`.

To try a change first, add `?dry_run=1`:

```bash
curl -X PATCH -H "X-API-Key: <your-key>" -H "Content-Type: application/merge-patch+json" \
  -H 'If-Match: "7"' -d '{"attributes": {"venue": "Room 2", "hours": {"open": "10:00"}}}' \
  "https://example.com/api/v1/entities/<id>?dry_run=1"
```

Nothing is stored. The answer is `200` with the current version as `ETag`:

```json
{
  "dry_run": true,
  "version": 7,
  "changes": [
    {"path": "venue", "before": "Main hall", "after": "Room 2"},
    {"path": "hours.open", "before": "09:00", "after": "10:00"}
  ],
  "errors": []
}
```

A change that would not validate is still a `200`, with the reasons in `errors` and no `changes`:

```json
{"dry_run": true, "version": 7, "changes": [], "errors": ["attribute validation failed: doesn't validate with mem:///entity/schema.json#; missing properties: 'title'"]}
```

- Send the `ETag` back as `If-Match` to apply exactly this change. If the entry moved on meanwhile, the real call answers `412` as usual.
- It works with `PUT`, plain `PATCH` and a merge patch (`application/merge-patch+json`). With a merge patch the changes show the merged result.
- `after` is the value as it would be stored, after sanitising. Attributes that stay the same are not listed.
- `position` (a move) is refused with `400` in a dry run; without `dry_run` it is a normal move. A malformed request answers `400` as usual.
- A slug or locale that clashes with another entry is only caught by the real write. A dry run can answer with no errors and the real call then fail with `409`.
- It needs the same update permission as the real change and counts against the rate limit.

For how scopes, review, `If-Match`, restore and the audit log fit together, read [Edit your site with AI safely](../ai-seo/edit-your-site-with-ai-safely.md).

### Entries over the API

- `GET /api/v1/entities` answers 20 entries per page. `?limit=` takes 1 to 100 and clamps a larger number to 100; `?page=` walks the pages. `per_page` is refused, the parameter is `limit`.
- Every other list follows the same rules for its page size: media (`limit`, default 50), entry versions (`limit`, 50), form submissions (`limit`, 50), section templates (`limit`, 20), redirects and the 404 log (`per_page`, 50), link rules (`per_page`) and the public knowledge graph (`per_page`, 50). A size over 100 is clamped to 100, and the answer's `limit` or `per_page` shows the size used. A size or `offset` that is not a whole number in range, a `page` below 1, or the other spelling of the size (`per_page` where the list takes `limit`, or the reverse) is answered with `400` and a message naming the parameter, never replaced by the default.
- An entry's `status` changes only through `PATCH /api/v1/entities/{id}/status`. A `status` member in a create or update body is refused rather than ignored.

### Turn on two-step sign-in

Two-step sign-in asks for a second proof after the password. Each person sets it up under **Profile > Security**, after confirming their password.

1. Open **Profile > Security** and choose **Set up authenticator app**. Scan the QR code with an authenticator app, or type the key, then enter the six digit code the app shows.
2. Save the ten recovery codes that appear. They are shown once, and each works once if you lose the app.
3. Optionally choose **Add a passkey** to sign in with your device. Passkeys belong to the site address (the host of your site, not the admin address), so they stop working if the site address changes.

At sign-in, a person with a second factor enters the password, then a code, a recovery code or a passkey. Wrong codes count toward the same lock as wrong passwords: five in a row lock the account for 15 minutes. Confirming your password for a sensitive action (sudo mode) also asks for the code when you have an authenticator app. A person who has only passkeys confirms with the password alone.

Owners choose who must use it under **Settings > Users > Sign-in**: optional, required for owners, or required for everyone. A person who is required to use it and has not set it up is sent to **Profile > Security** until they do. The users list has a **2-step** column. A script that signs in over the JSON API sends the code in a `code` field. A person the policy requires to use it cannot get a JSON session by password alone until they have set it up. API keys are not affected.

If someone loses their device and their recovery codes, run `hatamoto user reset-2fa --email E` on the server. They can then sign in with the password and set it up again.

## Check it worked

- Your colleague appears in the users list with the role you chose, and their **Last sign-in** shows a date once they have signed in.
- The `curl` command prints a JSON list, and the key's **Last used** column shows when it was used.

If `curl` prints `{"error":"invalid api key"}`, the key was mistyped, revoked or expired, or the person who created it no longer has a role that may use keys. If it prints `{"error":"forbidden"}`, the key does not have the scope that address needs: create a key with the right **Access**.

If your colleague never receives the email, set up outgoing email at **Settings > Email** (see [Set up email](../operate/email.md)) or send them the link yourself. Every scope and the server commands for users and keys are in the [Settings reference](settings-users-email.md).
