# Demo mode (`HATAMOTO_DEMO=1`)

`<admin>` stands for the install's private admin address, the path that `hatamoto admin-url` prints. Tests and the QA harness pin `HATAMOTO_ADMIN_PATH=/admin`; real installs get a random address.

Demo mode turns an instance into a showcase that anyone can sign in to and reset. It is for a
site you run yourself so visitors can try the admin. Unset, nothing changes.

```sh
HATAMOTO_DEMO=1
HATAMOTO_DEMO_LOGIN_EMAIL=demo@example.com         # shown on the sign-in page, demo mode only
HATAMOTO_DEMO_LOGIN_PASSWORD=<at least 12 chars>   # taken from the environment; never built in
```

`HATAMOTO_DEMO` is on for `1`, `true`, `yes` or `on`, and off for `0`, `false`, `no`, `off` or
unset/empty (any case). Any other value (`enabled`, `2`, a typo) stops the server at start with
an error, so a mistake cannot start an instance in a mode you did not mean.

## What it refuses

Every refusal answers `403` with a message (an error page, or a toast for an htmx request), never a 500.

| Action | Refused because |
|---|---|
| Upload a plugin or theme (`<admin>/plugins/upload`), allow unsigned packages | uploads run code of unknown origin |
| Install, update, enable, disable, grant or remove a plugin or theme, allow developer packages, apply a kit (`<admin>/plugins/...`, `<admin>/theme/themes/...`, `<admin>/settings/kits/...`, `<admin>/setup/kit`) | the demo's packages are part of what it shows; visitors can still open and configure them and switch the active theme |
| Install anything that is not signed by the first-party key (any source, any API) | only first-party packages |
| Create, invite, edit, delete or reset users (admin and `/api/v1/users`) | the next visitor must not be locked out |
| Change a password or an email address (`<admin>/profile/password`, forgot, reset, accept, `PATCH /api/v1/me`) | same |
| Create or regenerate API keys | |
| Webhooks, email (SMTP) and captcha (spam) settings, WordPress import | they point at other servers |
| Redirects to another site (the redirect target must be a path on the site) | otherwise the demo is an open redirector on your domain |
| Backups (create, delete, download) | they copy the whole site to disk |
| Updates: no check, no apply, the Updates page says so | the demo is replaced by deployment, not by itself |

Also off: plugins' `http.fetch` (the host function answers "unavailable"), webhook delivery, and all
outbound mail (it sets the existing `EMAIL_DISABLED=true` switch). The unauthenticated admin screens
get a 1 request per second limit (burst 5) instead of 5.

## Disk limits

A visitor must not be able to fill the disk the demo shares with other things. The hard bound is
infrastructure: the demo has its **own Postgres cluster whose data dir is on a size-capped
filesystem**, together with its uploads (`docs/deploy/public-demo.md`, steps 2 and 3). The settings
below keep one visitor from using all of it, and the hourly reset empties it.

| Setting | Default | Effect |
|---|---|---|
| `HATAMOTO_DEMO_MEDIA_QUOTA_MB` | 200 | total size of the media directory (originals and image variants); an upload that would pass it is refused (`507` on the API) |
| `HATAMOTO_DEMO_WRITE_BUDGET_MB` | 150 | bytes a signed-in session may write until the next restart (and, separately, a client address: IPv6 counts as its /64); that key's next write answers `429` with a message |
| `HATAMOTO_DEMO_WRITES_PER_SECOND` | 2 | write requests (anything but GET/HEAD/OPTIONS) per second and address (IPv6: per /64), burst 20; then `429` |

How the write budget works: it charges only requests of a valid session, by the bytes the server
actually reads from the body (not the declared `Content-Length`), to that session and to the client
address. A key whose budget is spent is refused its own writes and nobody else's. Sign-in, sign-out and
every read are never refused for budget, and an anonymous request (the contact form, a flood of
fake POSTs) spends nothing, so anonymous traffic cannot use up the budget of a signed-in visitor or
lock anyone out; anonymous writes only meet the public per-address rate limits. Restoring an entity
version writes a whole snapshot for a request of a few bytes, so it has its own limit: 3, then one
every 5 seconds per session. The entity-version prune runs every 10 minutes (instead of daily), so
old versions cannot pile up between two resets.

The limits are per process, so the hourly restart gives every visitor a fresh budget. The shared
demo login is never locked out by failed sign-ins (the per-address limit still applies), so nobody
can keep everyone else out.

Registry installs with the first-party restriction refuse a non-first-party entry before downloading it.

The list of refused routes is one table, `demoRules` in `backend/internal/config/demo.go`. A route
that is not in it is allowed, so a new route that sends data out must be added there. Rules match the
decoded request path with regular expressions, not the route pattern the router picked; ids are
matched with `.+` (not `[^/]+`) so an encoded slash inside an id cannot slip past a rule. Rules only
over-match (they deny more), never under-match.

## What it shows

A fixed notice, "Public demo, resets every hour", in the admin (a warning callout above the page)
and as a small strip at the foot of every public page, and the demo login on the sign-in page.

## Notes per admin section (optional)

`HATAMOTO_DEMO_PITCH_FILE` names a JSON file of short notes the admin shows above each section, under
the demo notice: what that part of the product does well, for someone trying it. Each note is an info
box with a title, the text and the fixed line "Demo only: this note is not shown on real installs."
Visitors can dismiss a note in their browser.

```json
{
  "home":               {"title": "One program and PostgreSQL", "body": "Nothing else to install or keep patched."},
  "analytics":          {"title": "AI analytics, built in", "body": "See which AI crawlers read your pages."},
  "analytics/crawlers": {"title": "Real or fake?", "body": "Each fetch is checked against the operator's published address ranges."}
}
```

A key is the first part of the path after `<admin>` (`analytics`, `plugins`, `entities`), or the first
two parts for one page (`analytics/crawlers`, which wins over `analytics`); `home` is the dashboard.
Values are plain text (never HTML): `body` is required, up to 400 characters, `title` up to 80; at most
100 entries in a file of at most 64 KB. Without demo mode the variable is ignored and the file is never
read. In demo mode a missing or invalid file stops the server at start with the reason, like an invalid
`HATAMOTO_DEMO`. The file is read once at start: restart the service after editing it.

## Resetting

`deploy/demo/reset.sh` puts a demo back to its seeded state (database copied from a template
database, data directory refilled from a template copy); `scripts/demo-seed.sh` builds that seed.
`deploy/demo/` holds a systemd unit and an hourly timer, a Caddy block and the database setup.
Run them only on a machine and database that exist for the demo.

## Several demos on one machine

One machine can run several demos side by side, for example a blog, a kit-built community (`hn`), a
hotel (`hotel`), a publication (`publisher`), a small shop (`retail`) and a yoga and pilates studio (`studio`) a restaurant (`restaurant`), an estate agent (`realty`) and a small charity (`charity`) and a local directory (`directory`), each at its own address and all reset every hour. They share the demo's Postgres
cluster and the binary; everything else is per demo. The first demo keeps `hatamoto-demo.service`; a
further one is an instance of the template units.

| Per demo | Where |
|---|---|
| unit | `hatamoto-demo@<name>.service`, port 8092 (`hn`), 8093 (`hotel`), 8094 (`publisher`), 8095 (`retail`), 8096 (`studio`), 8097 (`restaurant`), 8098 (`realty`), 8099 (`charity`), 8100 (`directory`); the blog stays on 8091 |
| OS user | `hatamoto-demo-<name>`; its directory `/etc/hatamoto-demo/<name>` is `root:hatamoto-demo-<name>` 0750, so one demo cannot read another's secrets or data; the parents `/etc/hatamoto-demo` and `/var/lib/hatamoto-demo` must be traversable (`o+x`) by every demo user |
| config | `/etc/hatamoto-demo/<name>/{demo.env,reset.env,pgpass,pitch.json}`; examples in `deploy/demo/<name>/`, with the pitch file in the format above |
| data | `/var/lib/hatamoto-demo/<name>/{data,template-data}`; the directory and `template-data` are `root:hatamoto-demo-<name>` 0750, only `data` belongs to `hatamoto-demo-<name>`, ballast `.ballast-<name>`, reset lock `/run/hatamoto-demo-reset-<name>.lock` |
| database | `hatamoto_demo_<name>`, copied from `hatamoto_demo_<name>_template` |
| roles | `hatamoto_demo_<name>` and `hatamoto_demo_<name>_reset`, made by `setup.sql -v demo=<name>`; the reset role is a member of its own demo's login only |
| connect rights | `CONNECT` is revoked from `PUBLIC` on the demo's database and template (see below) |
| reset | `hatamoto-demo-reset@<name>.timer`; a drop-in (`deploy/demo/<name>/reset-timer.conf`) puts `publisher` at :10, `hn` at :20, `retail` at :30, `hotel` at :40, `studio` at :50, `restaurant` at :05 `realty` at :15 and `charity` at :25 and `directory` at :35, the blog at :00 |
| rebuild | `hatamoto-demo-rebuild@<name>.timer`, Sundays 04:00 UTC (`hn`), 04:30 (`hotel`, drop-in `deploy/demo/hotel/rebuild-timer.conf`), 05:00 (blog: drop-ins `deploy/demo/rebuild-timer-blog.conf` and `deploy/demo/rebuild-blog.conf`), 05:30 (`publisher`, drop-in `deploy/demo/publisher/rebuild-timer.conf`), 06:00 (`retail`, drop-in `deploy/demo/retail/rebuild-timer.conf`) and 06:30 (`studio`, drop-in `deploy/demo/studio/rebuild-timer.conf`) and 07:00 (`restaurant`, drop-in `deploy/demo/restaurant/rebuild-timer.conf`) and 07:30 (`realty`, drop-in `deploy/demo/realty/rebuild-timer.conf`) and 08:00 (`charity`, drop-in `deploy/demo/charity/rebuild-timer.conf`) and 08:30 (`directory`, drop-in `deploy/demo/directory/rebuild-timer.conf`); the seed server's port is `DEMO_SEED_PORT` in `reset.env` (8191 blog, 8192 `hn`, 8193 `hotel`, 8194 `publisher`, 8195 `retail`, 8196 `studio`, 8197 `restaurant`, 8198 `realty`, 8199 `charity`, 8200 `directory`) |
| address | one Caddy file per host, `deploy/demo/<name>.demo.hatamoto.dev.caddy` |

Database access: `pg_hba.conf` lets every demo's plugin roles (`hm_p_<id>_*`) in by a per-name pattern, so
the file alone does not keep one demo's plugin roles out of another's database. `CONNECT` does. Every demo
database and template has it revoked from `PUBLIC`: `setup.sql` does it for a new template, and `reset.sh`
does it for the template on every run (idempotent, so a template made before this rule is fixed by its next
reset) and for the database after each copy of the template, because `CREATE DATABASE ... TEMPLATE` does not
copy grants. The
login (`DEMO_OWNER_ROLE`) and the plugin roles of that demo's own instance get `CONNECT` back, read from the
new database's instance id. The app grants `CONNECT` to the roles it creates at install time itself, so
installing a plugin keeps working.

To add a demo (`<name>` is 1 to 16 lowercase letters and digits; `reset`, `template`, `pg` and `data` are
refused):

1. Create the user `hatamoto-demo-<name>`. Create `/etc/hatamoto-demo/<name>` as
   `root:hatamoto-demo-<name>` 0750, and `/var/lib/hatamoto-demo/<name>` and `.../template-data` the same.
   Only `.../data` is owned by `hatamoto-demo-<name>` (0750). The reset runs as root and reads the
   template, so the demo user must not be able to rename it or its parent into a symlink. `reset.sh`
   copies the template directory's mode onto `data` and its `chown -R` hands the copy to the demo user.
   Put the
   config files listed above in `/etc/hatamoto-demo/<name>`.
2. In each `reset.env`, `DEMO_USER` and `DEMO_UNIT` must be this demo's own `hatamoto-demo-<name>` and
   `hatamoto-demo@<name>.service` (`hatamoto-demo` and `hatamoto-demo.service` for the blog), and so must
   `DEMO_OWNER_ROLE` (`hatamoto_demo_<name>`), `DEMO_TEMPLATE_DB` (`<DEMO_DB>_template`),
   `DEMO_DATA_TEMPLATE` (`<root>/<name>/template-data`) and `DEMO_APP_ENV` (in `/etc/hatamoto-demo/<name>/`;
   the blog's directly in `/etc/hatamoto-demo/`). `reset.sh` refuses (exit 2, before any change) a file with
   other values: a copied file with the wrong ones would chown this demo's data to another user, restart
   another demo's unit, or reset (and `rebuild.sh` swap) another demo's template. The tests relax only
   the user, with `DEMO_ALLOW_USER_MISMATCH=1` from the environment, and only together with `SYSTEMCTL`
   (test mode); a setting in the config file has no effect.
3. Run `setup.sql -v demo=<name>` as the cluster's superuser, add the demo's `pg_hba.demo.conf` lines and
   reload.
4. Create the marker the reset requires: `touch /var/lib/hatamoto-demo/<name>/data/.hatamoto-demo`.
5. Build the template (a weekly `rebuild.sh` does all of this for you; by hand:). The demo's login may not
   connect to the template database, so add one line at the very top of `pg_hba.conf` and reload:
   `host  hatamoto_demo_<name>_template  hatamoto_demo_<name>  127.0.0.1/32  scram-sha-256`.
   Run `deploy/sql/role-admin-bootstrap.sql` on the template as the superuser
   (`-v app_role=hatamoto_demo_<name> -d hatamoto_demo_<name>_template`). Start a server on the template
   with `DATABASE_URL` pointing at `hatamoto_demo_<name>_template`, `HATAMOTO_DATA` and `MEDIA_UPLOAD_DIR`
   inside `/var/lib/hatamoto-demo/<name>/template-data` (not the live `data`), demo mode off,
   `HATAMOTO_ADMIN_PATH=/admin` and the registry reachable, and run
   `BASE=http://127.0.0.1:<port> scripts/demo-seed-kit.sh <kit>` against it, where `<port>` is the port
   the seed server listens on (its `API_PORT`, for example 8092 for `hn`; the default 8090 is another
   site's). The script header lists the rest of its environment (`DATABASE_URL`,
   `HATAMOTO_DEMO_LOGIN_EMAIL`, `HATAMOTO_DEMO_LOGIN_PASSWORD`, `PUBLIC_BASE_URL`). Run the seed server as
   the demo user, not root: `chown -R` `template-data` to the demo user for the seed only; afterwards `chown -R root:hatamoto-demo-<name>` and
   `chmod -R o-rwx` `template-data` (its top directory stays 0750), which is the ownership `reset.sh`
   reads. `DATABASE_URL` must have the form
   `postgresql://USER:PASSWORD@127.0.0.1:<pgport>/hatamoto_demo_<name>_template?sslmode=disable`; the seed
   refuses anything else, so keep `@ / ? #` out of the password. The kit's sample content comes from `deploy/demo/<kit>/seed.sh`; the script prints a
   `note:` on stderr for what it skipped. The hotel seed also reads `deploy/demo/hotel/pages.json` and uploads
   `deploy/demo/hotel/media/*.jpg`, so the source copy on the machine must include that folder and the seed
   needs python3. The publisher seed reads `deploy/demo/publisher/site/` (`seed.json` and `site/media/`, 15 photos, each under 512 KB) and needs python3 and `psql` (the PostgreSQL client). The retail seed reads `deploy/demo/retail/content.json` and draws its images with `deploy/demo/retail/seed.py` the same way (21 images, each under 200 KB). The studio seed reads `deploy/demo/studio/content.json` and draws its images with `deploy/demo/studio/seed.py` the same way. The realty seed reads `deploy/demo/realty/site/` (`seed.json` and `site/media/`, 26 drawn images, each under 200 KB) and `deploy/demo/realty/content.json`, and needs python3 and `psql`; the listings plugin indexes the homes about a minute after they are made, and the seed waits for that. `MEDIA_MAX_SIZE_MB` must be at least the largest image (the publisher photos are each under 512 KB, the other images under 200 KB; the example env sets 2). Stop the server.
6. Remove the temporary `pg_hba.conf` line and reload.
7. Run the first reset by hand, then enable the timer and its drop-in, and the weekly rebuild timer
   (below).

Sizing: the cluster allows 120 connections (the blog pool is 10, each further demo's 6, the reset roles 2
each, plugin roles the rest) and each may spill 32 MB, so spill is bounded by 120 x 32 MB = 3840 MB (about 3.8 GB). With ten demos
the capped filesystem for `/var/lib/hatamoto-demo` is 11 GiB, not the 2 GiB one demo needs.

## Weekly rebuild

`deploy/demo/rebuild.sh --config <reset.env> (--kit <kit> | --blog)` builds a demo's template again from
scratch, so the template follows the release, and replaces the old one only when the new one is good. Run
it as root; `--kit` seeds with `scripts/demo-seed-kit.sh <kit>` (`hn`, `hotel`, `publisher`, `retail`, `studio`, `restaurant`, `realty`, `charity`, `directory`), `--blog` with
`scripts/demo-seed.sh`. In order:

1. It runs `reset.sh --dry-run --config <reset.env>`, so every refusal of the reset (the config, the names,
   the paths, the cross-check of the demo's user, unit, login role, template, template data dir and service
   env, the demo's own cluster) applies, and it creates nothing when one fires (exit 2). It also refuses
   (exit 2) a `--kit` that is not the config's demo (the kit is the name in `DEMO_DB`, `hn` for
   `hatamoto_demo_hn`) and `--blog` for any config but the blog's. It also refuses when a `<template>_prev` database or a `template-data.prev` directory
   is left over (see Recovery). It connects to the cluster as `postgres` through the socket
   (`DEMO_PG_SOCKET`, default `/run/hatamoto-demo-pg`) and checks that this is the cluster named
   `hatamoto-demo`.
2. It creates `<template>_new` (owner: the demo's login, `CONNECT` revoked from `PUBLIC`) with a new data
   directory `template-data.new`, adds two temporary lines to `pg_hba.conf` (each ends in the marker
   `# demo-rebuild:<template>_new`): one for the login, one for the plugin roles (`hm_p_<id8>_*`), both for
   `<template>_new` only. The kit's plugins connect as their own roles, and the app grants those `CONNECT` at
   install, so nothing else is let in. It then starts the release's `hatamoto serve` on `DEMO_SEED_PORT`
   with the demo's `demo.env` pointed at the new database and directory (demo mode off), as the demo's OS
   user (`setpriv`), and so does the seed. The live demo keeps serving; an hourly reset in between only
   reads the old template.
3. The seed runs against that server. If it fails, the temporary line, the server, `<template>_new` and
   `template-data.new` are removed, the unit shows failed, and the old template keeps serving.
4. After a good seed, and only if the new database's instance id differs from the old one: it stops the
   server, removes the temporary line, and under the reset lock renames `<template>` to `<template>_prev`
   and `<template>_new` to `<template>`, and swaps the data directories the same way. A failure in a step
   of the swap puts the earlier steps back.
5. It runs one `reset.sh`, so the live demo comes from the new template; if an hourly reset holds the lock
   it waits and tries again, up to five times.
6. It drops `<template>_prev` and `template-data.prev`, and runs `drop-stale-roles.sql` for the old
   instance's id, so its plugin roles go too.

Any temporary `pg_hba.conf` line a killed run (SIGKILL, power loss) left behind is removed by its marker at
the start of the next run. For the length of the seed, the seed server listens on loopback (`API_PORT` + 100, or `DEMO_SEED_PORT`)
with the demo's published owner login, as the demo user (not root, no new privileges), and not in demo
mode. The template's owner password has to be the published one, because the seed and the live demo's login
use the same credentials, so the window cannot be closed with a per-run password. This is an accepted
risk: a process on the box that is already compromised could sign in during the window and change
`<template>_new`, and every hourly reset then restores that change for a week; it cannot do more than the demo
user can. The `psql` call of the hn seed hook
takes the password from `PGPASSWORD`, never from the command line, and a seed server that fails to start has
its log tail printed with connection-string passwords and secrets masked.

What stays root: the rebuild unit (`hatamoto-demo-rebuild@.service`) has the sandbox of the live unit
(kernel, clock, namespaces, devices, address families, system-call filter, no new privileges) but no
`CapabilityBoundingSet`, because the run is root for the cluster's superuser socket (a 0700 directory of the
cluster's user), the hba file, `chown`, the moves of the data directories, and the reset it ends with, which
calls `systemctl`. Bounding the capabilities (`CAP_CHOWN`, `CAP_DAC_OVERRIDE`, `CAP_FOWNER`, `CAP_SETUID`,
`CAP_SETGID` and what `systemctl` needs) is left for a try on the box. The demo user must be able to read
the binary and `scripts/` and `deploy/` of the source tree.

The publisher seed needs `psql` on the box, as `reset.sh` and `rebuild.sh` already do. It runs one transaction for the
publication dates, menus, theme settings and the header button. A change to a demo's seed content needs only `deploy/`
and `scripts/` of `/opt/hatamoto-demo/src` refreshed from a commit that has it, and no new binary. That is the one
exception to the rule below: for a binary upgrade, copy the `deploy/` and `scripts/` of the release that matches the binary.

It needs the source tree at `/opt/hatamoto-demo/src` (the units run `deploy/demo/rebuild.sh` from there; copy
`deploy/` and `scripts/` of the release that matches `/opt/hatamoto-demo/bin/hatamoto` at each upgrade), the
binary, and the registry reachable from the box, because the kit installs its plugins from it. The hn seed
takes about ten minutes (it posts every story at a gentle pace) and the unit allows an hour.

Install: copy `hatamoto-demo-rebuild@.service` and `hatamoto-demo-rebuild@.timer` to
`/etc/systemd/system`; copy `deploy/demo/hotel/rebuild-timer.conf` to
`/etc/systemd/system/hatamoto-demo-rebuild@hotel.timer.d/stagger.conf`, `deploy/demo/publisher/rebuild-timer.conf` to
`/etc/systemd/system/hatamoto-demo-rebuild@publisher.timer.d/stagger.conf`, `deploy/demo/retail/rebuild-timer.conf` to
`/etc/systemd/system/hatamoto-demo-rebuild@retail.timer.d/stagger.conf`, `deploy/demo/studio/rebuild-timer.conf` to
`/etc/systemd/system/hatamoto-demo-rebuild@studio.timer.d/stagger.conf`, `deploy/demo/restaurant/rebuild-timer.conf` to
`/etc/systemd/system/hatamoto-demo-rebuild@restaurant.timer.d/stagger.conf`, `deploy/demo/realty/rebuild-timer.conf` to
`/etc/systemd/system/hatamoto-demo-rebuild@realty.timer.d/stagger.conf`, `deploy/demo/charity/rebuild-timer.conf` to
`/etc/systemd/system/hatamoto-demo-rebuild@charity.timer.d/stagger.conf`, `deploy/demo/directory/rebuild-timer.conf` to
`/etc/systemd/system/hatamoto-demo-rebuild@directory.timer.d/stagger.conf` and, for the blog,
`deploy/demo/rebuild-timer-blog.conf` to `/etc/systemd/system/hatamoto-demo-rebuild@blog.timer.d/stagger.conf`
and `deploy/demo/rebuild-blog.conf` to `/etc/systemd/system/hatamoto-demo-rebuild@blog.service.d/blog.conf`
(the first line of each file names its path). On an existing box, also run once
`REVOKE CONNECT ON DATABASE <template> FROM PUBLIC` for each template made before this rule (the next hourly
reset does it too). Add `DEMO_SEED_PORT` to each `reset.env` (the examples have it),
run `systemctl daemon-reload` and enable `hatamoto-demo-rebuild@<name>.timer` for each demo. The timers do
not catch up: a missed run waits a week. To run one by hand: `rebuild.sh --config <reset.env> --kit <name>`.

Recovery: if a run stops after the swap (the reset or the clean-up failed), `<template>_prev` is left and
the next run refuses. Check that the live demo works, read the old instance's id from `<template>_prev`
(`select left(id, 8) from hatamoto_instance`), drop that database, run
`drop-stale-roles.sql -v ids=<id8>` as the superuser, and remove `template-data.prev`. A leftover
`<template>_new` (commented `hatamoto-demo-template-new`) or `template-data.new` from a run that died
before the swap is removed by the next run. If the run died while it set the comments after the swap,
`<template>` carries `hatamoto-demo-template-new` (or none) and every reset refuses: run
`COMMENT ON DATABASE <template> IS 'hatamoto-demo-template'` as the superuser, then one reset.

After an upgrade, run `rebuild.sh` for each demo (or wait for Sunday). By hand, read each demo's instance
id (`select left(id, 8) from hatamoto_instance`) in its template before dropping its databases, then run
`drop-stale-roles.sql -v ids=<id8>[,<id8>]` as the superuser. Without `ids` it only lists the ids it finds,
`live` or `stale`, and drops nothing; it refuses an id a database still uses, so another demo's roles are
never dropped.

## What the hn demo shows

The hn template carries the stories of `deploy/demo/hn/stories.json` with their original item numbers: a
number the source does not have was a deleted story, and `/item/<n>` of it answers 404 here too (the seed
submits a placeholder and deletes it, so the numbers line up). It has three demo accounts, `ada`, `grace`
and `linus`, because the plugin allows three sign-ups an hour per address. The seed lifts `submit_per_hour`
while it posts and puts the old value back on every way out, and it pins item 1, the welcome item. A
refused or misnumbered story ends the seed with an error, so a weekly rebuild then keeps the old template.
The pace between writes is `HN_SEED_PAUSE` seconds (default 2).

## What the hotel demo shows

The hotel template is Kumo Ryokan, a fictional Japanese inn: its name, address, phone number and email are made
up (the email uses the reserved `.example` domain). It has three room types of six rooms each, 18 in all, so a few
abandoned holds never empty it, one flexible rate paid at the inn, and five bookings made on the public pages at
dates counted from the build day. The weekly rebuild keeps them in the future. One guest has completed online
check-in from the link on the confirmation page.

The page copy is `deploy/demo/hotel/pages.json`. The photos are in `deploy/demo/hotel/media/`; each keeps its own
licence, listed with its author and source in `media/NOTICE.md`, and none is covered by the repository's licence.
The seed uploads them through the admin, writes the pages through the REST API with a short-lived key and revokes
that key before it ends. It stops with an error when a photo does not show, so a rebuild then keeps the old template.

## What the publisher demo shows

The publisher template is The Roast Ledger, an invented coffee newsletter on the publisher kit. The articles and the
names are made up. The content is the publisher site type of the themes repository, vendored in
`deploy/demo/publisher/site/` at the commit named in `deploy/demo/publisher/site.pin`. To bump it, replace `site/` from
the new commit, update `site.pin` and run
`HATAMOTO_THEMES_DIR=<checkout> deploy/demo/publisher/check-site-sync.sh`, which compares the copy with the pinned
commit (without a checkout it prints `skip:` and exits 0).

The photos keep their own licences (CC0, CC BY and CC BY-SA), listed with creator and source in
`deploy/demo/publisher/site/media/CREDITS.md`; none is covered by the repository's licence. The seed lists the credits
on the About page. `test-demo.sh` fails when a committed publisher image has no `CREDITS.md` row with a licence, or is
over 512 KB.

It has 12 posts dated over about four months (free, members-only and paid; each gated post has its cut), 3 podcast
episodes at `/podcast`, three authors on the team, the kit's pages filled in place (its plugin blocks stay), the
header, footer and start menus, the kazahana theme settings, the Subscribe button in the header and one paid tier next
to the free one.

The seed makes the people, posts and episodes with the command line, writes the bylines and pages through the REST
API with a short-lived key and revokes that key before it ends, uses the admin forms for the site name, the
categories and the tier, and writes what no route offers (dates, menus, theme settings, the header button) in one
`psql` transaction. It stops with an error when a gated post shows what follows its cut to a visitor, when
`/subscribe` does not answer with the "not set up" notice, or when an upload or the SQL fails, so a rebuild then keeps
the old template.

The kit needs core v1.5.1 or newer, so the shared binary must be at least that before this demo is built.

What the `hn`, `hotel`, `publisher`, `retail`, `studio`, `restaurant`, `realty`, `charity` and `directory` demos cannot show: paid checkout (the hotel's rate plan is pay at the
hotel, and a demo makes no outbound request, so no payment keys are set). On the publisher demo payments are not set
up: checkout is off and the pricing page shows the notice. No sign-in email and no newsletter leaves the demo. On the studio demo card payment is not set up (no Stripe keys, and the demo makes no outbound request), so the pricing page says "Buy at the studio desk." and desk sales are the payment path; sign-in links and booking emails do not leave the demo, so a visitor cannot book online or open an account, and a membership can only be bought online. The front desk in the admin is what shows the booking.

## What the retail demo shows

The retail template is Harrow Lane Goods, an invented homeware and larder shop on the retail kit. Everything in it
is made up: the products and the page copy are in `deploy/demo/retail/content.json`, and the images are drawn by
`deploy/demo/retail/seed.py` at seed time, so no third-party licence applies and no image file is committed. It has 16
products in four categories at `/shop` (with variants, a collection-only product, one that needs a confirmation and
one without a right of withdrawal), the kit's 13 pages with the shop's copy, stock counted for every variant (a few
low, so the product page says "Only N left", and one sold out), two delivery zones (the United Kingdom, free over
50 pounds, and Europe) and one collection point, the shop's own address.

The cart sells nothing until a variant is counted, so the seed sets every count through the plugin's own admin routes,
and the zones, the collection point and the shop settings the same way (country GB, currency GBP). It makes the
products with the command line, writes the pages through the REST API with a short-lived key and revokes that key
before it ends, and uses the admin forms for the categories. It stops with an error when a product page has no buy box,
when `/shop` lists fewer than 16 products, when a page keeps placeholder text, or when the checkout offers no delivery
or collection, so a rebuild then keeps the old template. Products are dated the day of the build.

Stripe stays in test mode. The seed fills the plugin's two Stripe settings with placeholder values in test format
(`sk_test_` and `whsec_` followed by random letters and digits, made when the seed runs and never written to a file),
so the pages show "Test mode: no real payments." and the checkout works up to the payment. The demo mode turns
plugins' outbound requests off, so "Continue to payment" ends in the plugin's own message "Payment is not available
right now. Nothing was charged." and nothing reaches Stripe. Order emails, reviews and the social feeds are off too.

## What the studio demo shows

The studio template is Fernhill Studio, an invented reformer pilates and yoga studio on the studio kit (the
class-booking plugin and the kasumi theme). Everything in it is made up: the copy is taken from the studio site
type's sample content and is in `deploy/demo/studio/content.json`, and the images are drawn by
`deploy/demo/studio/seed.py` at seed time, so no third-party licence applies and no image file is committed. It has
7 classes, 4 teachers, 2 rooms (Studio 1 with 12 reformers, Studio 2 with 20 mats), a weekly timetable of 15
classes that the plugin lays out 28 days ahead, four products (drop-in, 10-class pack, intro offer and unlimited
membership), one customer who bought the intro offer at the front desk and one booking made with its credit, so
`/schedule` shows a space taken ("11 left").

The seed makes the teachers and classes with the command line, sets the plugin's settings with `hatamoto plugin
settings set`, writes the text of the kit's pages through the REST API with a short-lived key (revoked before it
ends, and only the placeholder text of each page is replaced, every plugin block stays), and reaches the plugin's
rooms, weekly classes, products, customer, desk sale and booking through the admin's plugin bridge, because the
plugin has no admin forms. It stops with an error unless the customer has two credits left, the booked class counts
one booking, `/schedule` lists every class and the space taken and `/pricing` lists the four products, so a rebuild
then keeps the old template. The timetable is laid out when the template is built, so it is replaced every week by
the rebuild.

The kit needs SDK 0.30 or newer, which is core v1.4.7 or newer; the shared binary on the box (v1.5.3, SDK 0.31)
is enough.

## What the restaurant demo shows

The restaurant template is Sumi Table, an invented charcoal-cooking restaurant on the restaurant kit (the table-booking
plugin and the itadakimasu theme). Everything in it is made up: the copy and the menus are in
`deploy/demo/restaurant/content.json`, and the images are drawn by `deploy/demo/restaurant/seed.py` at seed time, so no
third-party licence applies and no image file is committed. It has three menus of about 25 dishes with diet tags and
allergens (one dish sold out), two experiences (an eight-course evening and a counter menu with price options), two
private rooms, five areas with 14 tables, a lunch and a dinner sitting, a deposit rule for parties of six or more, one
closed date, six phone bookings on the next open days (so the desk's Today tab has an evening to show), and one gift
card. A table for fewer than six guests is free, so visitors can book one end to end on `/reserve`.

The seed makes the menus, experiences and rooms with the command line, sets the plugin's settings with `hatamoto plugin
settings set` (the seed needs `HATAMOTO_SECRETS_DIR` to point at the template's `secrets` directory, as `rebuild.sh` sets
it), writes the text of the kit's pages through the REST API with a short-lived key (revoked before it ends, and only the
placeholder text of each page is replaced, every plugin block stays), and reaches the plugin's areas, tables, sittings,
experiences, rule, closed date, bookings and gift card through the admin's plugin bridge. The two Stripe settings hold
placeholder values in test format, made at run time, so the plugin shows its test mode; the demo makes no outbound
request, so a deposit, an experience or a gift card ends at the plugin's own pay-step message and nothing is charged. No
email leaves the demo. The seed stops with an error unless the menus, experiences, rooms and the booking page show, so a
rebuild then keeps the old template. Bookings are dated from the build day, so the rebuild renews them every week.

## What the realty demo shows

The realty template is Harbour & Vale, an invented estate and letting agency on the realty kit (the listings,
appointments and reviews plugins, four helpers and the hinata theme). The agents, areas, 14 homes and their drawn
photos are the realty site type of the themes repository, vendored in `deploy/demo/realty/site/` (`site.pin` names the
commit; `check-site-sync.sh` compares the copy with the themes checkout named by `HATAMOTO_THEMES_DIR`). The text of
the kit's pages is `deploy/demo/realty/content.json`. The homes cover every status: available, under offer, sold subject
to contract, let agreed, sold and let.

The seed makes the agents, areas and homes with the command line (the homes after the agents and areas they link to),
sets the listings settings with `hatamoto plugin settings set`, adds the enquiry form to every open home's text (the
theme shows it only when the page names the form), dates the entries in one `psql` transaction, and writes the text of
the kit's pages through the REST API with a short-lived key that is revoked before it ends. It waits until the search
page lists the homes, since the plugin indexes command-line entries about a minute later, and stops with an error unless
every page answers, none has placeholder text and the search pages, team, areas and sold list show their entries.

On the realty demo no mail leaves the demo, as everywhere (demo mode switches all mail off). A viewing or valuation
request is stored and shows in the listings plugin's Enquiries tab and under Forms > submissions; its mail is dropped
with a line in the server log. A property alert cannot be confirmed, because the confirmation is a mail. The map
tiles come from a third-party server, which the demo's content policy blocks, so the tiles do not load.

The kit needs SDK 0.32 or newer; the shared binary on the box (v1.5.5, SDK 0.33) is enough.

## What the charity demo shows

The charity template is the charity kit as applied to a fresh install: the donations plugin, four small helpers (form
alerts, subscriber sync, share buttons, popups), the omotenashi theme, the content types for causes, campaigns, impact
reports and volunteer roles, and the kit's pages, forms and menus. No sample campaigns are seeded yet. A gift needs
Stripe, which the demo's outbound block stops, and no mail leaves the demo, so receipts and form alerts are dropped. The
kit needs core v1.5.5 or newer.

## What the directory demo shows

The directory template is Meridian Bay, an invented coastal town, on the directory kit (the listings plugin, three
helpers and the hinata theme): 4 areas, 6 categories and 12 businesses made with the command line. The kit brings its own
pages, menus and forms. The seed waits until the search page lists the businesses, since the plugin indexes
command-line entries about a minute later. No photos, reviews or claims are seeded, a claim or featured spot that takes
payment needs Stripe, and no mail leaves the demo. Map tiles come from a third-party server, which the demo's content
policy blocks. The kit sets theme settings, so it needs core v1.5.6 or newer; the shared binary must be at least that before
this demo is built.
