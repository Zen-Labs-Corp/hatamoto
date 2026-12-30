# Importing from other platforms

`<admin>` stands for the install's private admin address, the path that `hatamoto admin-url` prints.

Three kinds of file come in, from the admin wizard (Settings, Import, **Import from another platform**, owners only) or from `hatamoto import substack|ghost|feed`. Both run the same engine. A scan comes first and writes nothing; the import keeps every old address working with redirects and checks them at the end.

For a WordPress site see [IMPORT-WORDPRESS.md](IMPORT-WORDPRESS.md). For a plain CSV of entries use Settings, Import, CSV.

## Sources and accepted files

| Source | File | Notes |
|---|---|---|
| `substack` | The export zip: `posts.csv` plus one `posts/<id>.<slug>.html` per post | One wrapper directory is allowed. Other CSV files are counted, never read (see Not imported). |
| `ghost` | The JSON content export (a file with a top-level `db`), or a zip holding it | A zip may also hold `redirects.json` (see Redirects). Only one content JSON per zip. |
| `feed` | An RSS 2.0 or Atom feed with full content (a file, or an `http(s)` address in the wizard and the CLI) | A feed lists only recent items; take the full archive from an export where you can. |

The wizard detects the source from the file's content, not its name, and sends you to `<admin>/settings/import/<source>/<run id>`. The CLI takes the source from the command. A member list (a CSV with an `email` column and subscription columns) is refused with "Member lists are imported in Plugins > members > Import." when a plugin named `members` is installed, otherwise "Member lists are imported by your membership plugin.". The importer never reads member rows and stores no email address from any export.

## What becomes what

| In the export | In Hatamoto |
|---|---|
| Post | Entry of the `post` schema; the body goes through the rich-text sanitizer. Slug, publish date, created and updated dates are kept. |
| Page (content JSON `type: page`) | Entry of the `page` schema; its excerpt becomes the description. |
| Feed item | Entry of any content type you choose (the wizard defaults to `post`). The item's GUID, enclosure (address, size, type) and the iTunes fields (duration, season, episode, episode type, explicit) can each be mapped to an attribute of that type, for example an "Episodes" type with `audio_url`, `guid` and `season`. A field you map to "Do not import" is skipped and listed in the report. Values are converted to the attribute's type: a duration written HH:MM:SS becomes seconds for a number attribute, and explicit yes/no becomes true/false. |
| Subtitle (export zip), excerpt (content JSON), summary (feed) | The entry's `excerpt` |
| Feature image | `featured_image` (copied to the media library) |
| Author | A person, not public until you make it public. An existing person with the same slug is used as is, never changed; do not change the slug of an imported person before the last run (see Re-running). Posts get the person as byline. |
| Tag or category | A tag term; the post gets it |
| Published | Published, with its publish date |
| Scheduled in the future (content JSON) | Scheduled |
| Draft | Imported as a draft by default; the scan page has a switch (and the CLI `--no-drafts`) to leave drafts behind |

The export zip and most feeds name no author for the posts: the wizard shows an author picker (the CLI has `--author NAME|ID` for `substack`) and credits the person you pick on every post. With no pick the posts get no byline.

### Access

Each published post keeps its audience, stored in the entry attribute `access` (the shape of the publisher contract):

| Audience in the export | Stored value |
|---|---|
| zip `everyone`; content JSON `public`; empty; feed items | none (public) |
| any other value | `{"level":"paid"}`, with a warning |
| zip `only_free`; content JSON `members` | `{"level":"members"}` |
| zip `only_paid` and `founding`; content JSON `paid` | `{"level":"paid"}` |
| content JSON `tiers` | `{"level":"tiers","tiers":["slug", ...]}` |

Tier names become slugs (lower case, hyphens), cut at 40 characters, sorted and de-duplicated; a slug matches `^[a-z]([a-z0-9]|-[a-z0-9]){0,39}$`, at most 32 tiers. An empty value, `public` and `everyone` stay public. Any other visibility or audience value (in either file type) is imported as `{"level":"paid"}` and listed under Warnings, so an unknown value is never silently widened. An access value is never silently widened:

- a tier name without a usable slug is dropped, with a warning;
- when no tier is left (or the post says "tiers" but names none) the post is imported as `{"level":"paid"}`, with a warning;
- more than 32 tiers keep the first 32 (sorted), with a warning.

The warnings show on the scan page and in the result. You can change the access of any post in its editor.

The importer stores access whether or not a membership plugin is installed and does not check the tier slugs against one. Without an access provider a gated post shows its teaser to every reader. Enable the provider and make its tier slugs match, or edit the posts; gated posts you are not ready to protect are best imported with drafts off and fixed first.

### Images

Every absolute `http(s)` image in a post body, every feature image and every author photo is copied to the media library once (identical files are stored once, and a re-run reuses them). Placeholder addresses in a content JSON are resolved against the site address in the file. An image that cannot be fetched (gone, too large, a private address, not an image) keeps its original address in the text and is listed on the report under "Images that could not be copied". The size limit is the media settings' upload size. Private and loopback hosts are refused; the CLI flag `--allow-private-hosts` lifts that for your own network.

### Audio

By default the entries keep the original addresses of their audio files. Choose **Copy into the media library** and each file is fetched once through the same safe fetcher as images, and identical files are stored once. Audio is copied under the audio and video limit (Settings > Media; at most `MEDIA_MAX_AV_MB`). A file over the limit, a failed download, and a file the library does not recognise (for example an MP3 without an ID3 tag) keep their address and are listed on the report, with the file size, the limit and where to change it (Settings > Media), under "Audio kept at its address". The scan page shows how many items have audio and the total size the feed declares; those are the feed's numbers and are not checked.

## Redirects

For every published post the old address is redirected (301) to the new one, unless it is the same address:

| Source | Old addresses |
|---|---|
| `substack` | `/p/<slug>` |
| `ghost` | `/<slug>`, tag pages `/tag/<slug>`, author pages `/author/<slug>`, and every literal entry of `redirects.json` |
| `feed` | the path of each item's link on its own site |

Redirects are stored without a trailing slash. `/p/<slug>` works although `/p/` is also where plugins mount: a one-segment `/p/<slug>` that is not an installed plugin answers its stored redirect, or a normal not-found page. Rules:

- An old address containing any of `* ^ $ + ? ( ) [ ] { } | \` gets no redirect (it would be read as a pattern); it is listed as a warning in the report.

- A page that answers at the old address wins: no redirect is made and the clash is listed under the URL check.
- A redirect you made yourself is never overwritten; the address is listed instead.
- Redirects of an earlier run that are no longer wanted are removed.
- `redirects.json` is a JSON list of `{"from","to","permanent"}`. A target must be a same-site path that passes the safe-location check: a backslash, a leading `//` and encoded variants are skipped and counted as "redirect to another site". An entry whose `from` is a pattern (regular expression characters), a redirect to another site and a YAML redirects file are not imported and are listed under Not imported. A redirect whose target is the old address of an imported post goes straight to the post's new address.
- Author pages answer "not found" until the person is public, so they are redirected but left out of the URL check; make the person public, then run again.

The URL check requests every old address on the new site and expects 200, or one 301 to a page that answers 200. In the wizard it is the last step; the CLI runs it with `--audit-url https://your-new-site`.

### Edge cases

- **Plugin names.** `/p/<name>/...` belongs to an installed plugin of that name. If an old slug equals an installed plugin's name, the bare `/p/<name>` (no trailing slash) answers the plugin's 307 to `/p/<name>/` instead of the stored redirect. Rename or remove the plugin, or accept that this one address does not redirect.
- **Site lock.** `/p/` addresses that no installed plugin owns are pages, so they follow the site access mode (coming soon, maintenance or password): a visitor sees the lock screen there like on any other page. Only an installed plugin's own `/p/<name>/...` routes bypass the lock.
- **Static hosting.** The stored redirects are served by the running Hatamoto server. A static export of the site does not contain them, so old addresses do not redirect on a static host; add them to that host's own redirect rules. The URL check requests the live handler, so it can pass while a static copy of the site still lacks the redirects.

## Limits

- File size: 256 MB (wizard and CLI). A bigger file is refused with "The file is larger than 256 MB." A plain JSON or feed file, which is read into memory whole, is capped at 64 MB, the same as one file inside a zip.
- Zip: at most 20,000 entries (a zip that declares more is refused before anything is read), 64 MB per unpacked file, 512 MB unpacked in total, compression ratio at most 200:1 (checked on the bytes actually read), entry names up to 255 bytes. Absolute or `..` names, backslashes, links, special files, encrypted entries and duplicate names (any case) are refused. Hidden files and `__MACOSX` are skipped. Nothing is unpacked to disk.
- XML (feeds): nesting depth 64, 5,000,000 elements; entity declarations are refused.
- At most 50,000 posts, tags or authors per file.
- Images and feed addresses go through the safe fetcher (no private hosts, no redirects into them). A feed fetched from an address (wizard and CLI) is capped at 64 MB and 60 seconds, the same as a feed file.

## Not imported

Comments, notes, subscriber or member lists (use your membership plugin), email statistics, patterns of the source's redirects file, YAML redirects, theme and settings. A feed item that has only a summary is imported as a draft and listed under Warnings; an item with audio and only a description is imported as a full item, not a draft. The report lists what a file holds of these, with counts.

## Re-running

Items are keyed by source, kind and id (`<source>:<kind>:<id>`), and the run reference comes from the file (the site address in a JSON export, the feed link, or the zip's file name without `.zip`). Mapping the GUID also stores it on the entry. Importing a feed again into a different content type fails those items (delete the earlier entries first). A feed imported into a chosen type is re-run from the admin, which remembers the type; the CLI imports into posts and refuses items stored as another type. Run the same export again to update what was imported: nothing is duplicated, finished images are not fetched again. A slug that another page already uses is imported as `slug-2`, `slug-3`, and so on; the page that is there is never changed.

**Keep the file name** of an export zip. Renaming it makes a new reference: the images are copied again and the old addresses of the first import show up as conflicts. This is a known limitation. Your edits to posts and pages and their access are kept under a new name too: they are found by the post's own key, not by the file.

What a re-run does to things you changed in Hatamoto:

- A post or page edited in Hatamoto after its last import is left alone and reported as kept (`kept_edits` in the JSON report, plus a warning).
- Tags are not protected the same way: a run updates the tags it imported (name, slug, description, parent). A person is looked up by slug: if you changed an imported person's slug, the next run writes that person again from the file, with the original slug and not public. Edit tags and people only after the last import.
- A stored access is never loosened by an update: when the export and the stored access differ, the stricter one (public, then members, then paid) is used and the report carries a warning. A stored tier list is kept against an export that says paid.
- The engine has an option that replaces edited items. It still keeps their access. Neither the CLI nor the wizard exposes it.
- A site tag with the same slug as an exported tag is adopted once and never modified by later runs.

## Admin wizard

1. **Source**: upload the file (up to 256 MB). For a feed you can type its address in **Feed address** instead; give a file or an address, not both. The address is fetched once, up to 64 MB, with the same safe fetcher as images, so a private network host is refused (only the CLI has `--allow-private-hosts`). Nothing is written.
2. **Scan report**: rows for Posts (with paid, members-only, drafts), Authors, Tags, Images, Old addresses, Kept as is and Not imported, plus Warnings. For a feed, choose the content type (press **Show the fields of this type** after changing it), map each feed field to an attribute (the screen preselects an attribute whose name matches the field, such as `audio_url`, `enclosure_url`, `guid`, `season` or `number`, when its type can hold the value), and choose to keep or copy the audio. Pick the author when the file names none, choose whether to import drafts (on by default), then **Import posts**. "Download report" gives the JSON.
3. **Import**: runs in the background with progress; you can leave and come back. **Stop the import** keeps what was imported.
4. **URL check**: the result, failed items and images, the redirects created, and old addresses that do not resolve.

One import runs at a time, across the wizard and the CLI. An interrupted or stopped run offers **Resume the import**; the uploaded file is kept for 7 days, after which you upload the same file again.

## Command line

```sh
hatamoto import substack <export.zip> [--author NAME|ID] [--no-drafts] [--scan-only] [--resume RUN] [--audit-url URL] [--json] [--allow-private-hosts]
hatamoto import ghost <export.json|export.zip> [--no-drafts] [--scan-only] [--resume RUN] [--audit-url URL] [--json] [--allow-private-hosts]
hatamoto import feed <feed.xml|https://...> [--no-drafts] [--scan-only] [--resume RUN] [--audit-url URL] [--json] [--allow-private-hosts]
```

`--help` prints the usage without opening the database. `--no-drafts` leaves drafts behind (they are imported as drafts by default, like the wizard). `--scan-only` prints the scan report and writes only a run record. `--json` prints the report as JSON. `--media-concurrency N` sets parallel image downloads (default 4). Member files are refused. The field mapping and the audio copy are wizard-only for now.

```sh
# Look first
hatamoto import substack example-export.zip --scan-only

# Import and check every old address against the new site
hatamoto import substack example-export.zip --author "Mara Okafor" --audit-url https://new.example.test

# A JSON content export, then a public feed
hatamoto import ghost example-content.json --audit-url https://new.example.test
hatamoto import feed https://old.example.test/feed.xml
```

Like the other CLI writes, the import fires no plugin events; a running server picks the content up within seconds.
