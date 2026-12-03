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

One machine can run several demos side by side, for example a blog, a kit-built community (`hn`) and a
hotel (`hotel`), each at its own address and all reset every hour. They share the demo's Postgres
cluster and the binary; everything else is per demo. The first demo keeps `hatamoto-demo.service`; a
further one is an instance of the template units.

| Per demo | Where |
|---|---|
| unit | `hatamoto-demo@<name>.service`, port 8092 (`hn`), 8093 (`hotel`); the blog stays on 8091 |
| OS user | `hatamoto-demo-<name>`; its directory `/etc/hatamoto-demo/<name>` is `root:hatamoto-demo-<name>` 0750, so one demo cannot read another's secrets or data; the parents `/etc/hatamoto-demo` and `/var/lib/hatamoto-demo` must be traversable (`o+x`) by every demo user |
| config | `/etc/hatamoto-demo/<name>/{demo.env,reset.env,pgpass,pitch.json}`; examples in `deploy/demo/<name>/`, with the pitch file in the format above |
| data | `/var/lib/hatamoto-demo/<name>/{data,template-data}`; the directory and `template-data` are `root:hatamoto-demo-<name>` 0750, only `data` belongs to `hatamoto-demo-<name>`, ballast `.ballast-<name>`, reset lock `/run/hatamoto-demo-reset-<name>.lock` |
| database | `hatamoto_demo_<name>`, copied from `hatamoto_demo_<name>_template` |
| roles | `hatamoto_demo_<name>` and `hatamoto_demo_<name>_reset`, made by `setup.sql -v demo=<name>`; the reset role is a member of its own demo's login only |
| reset | `hatamoto-demo-reset@<name>.timer`; a drop-in (`deploy/demo/<name>/reset-timer.conf`) puts `hn` at :20 and `hotel` at :40, the blog at :00 |
| address | one Caddy file per host, `deploy/demo/<name>.demo.hatamoto.dev.caddy` |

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
   `hatamoto-demo@<name>.service`. `reset.sh` checks the database names and the data directory against
   the service's environment, but it does not cross-check these two: a copied file with the wrong values
   would chown this demo's data to another user, or restart another demo's unit.
3. Run `setup.sql -v demo=<name>` as the cluster's superuser, add the demo's `pg_hba.demo.conf` lines and
   reload.
4. Create the marker the reset requires: `touch /var/lib/hatamoto-demo/<name>/data/.hatamoto-demo`.
5. Build the template. The demo's login may not connect to the template database, so add one line at
   the very top of `pg_hba.conf` and reload:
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
   root, because `template-data` is root-owned and the demo user cannot write there (or `chown -R` it to
   the demo user for the seed only); afterwards `chown -R root:hatamoto-demo-<name>` and
   `chmod -R o-rwx` `template-data` (its top directory stays 0750), which is the ownership `reset.sh`
   reads. `DATABASE_URL` must have the form
   `postgresql://USER:PASSWORD@127.0.0.1:<pgport>/hatamoto_demo_<name>_template?sslmode=disable`; the seed
   refuses anything else, so keep `@ / ? #` out of the password. The kit's sample content comes from `deploy/demo/<kit>/seed.sh`; the script prints a
   `note:` on stderr for what it skipped. Stop the server.
6. Remove the temporary `pg_hba.conf` line and reload.
7. Run the first reset by hand, then enable the timer and its drop-in.

Sizing: the cluster allows 48 connections (the blog pool is 10, each further demo's 6, the reset roles 2
each) and each may spill 32 MB, so spill is bounded by 48 x 32 MB = 1.5 GB. With three demos the capped
filesystem for `/var/lib/hatamoto-demo` is 4 GiB, not the 2 GiB one demo needs.

After an upgrade, read each demo's instance id (`select left(id, 8) from hatamoto_instance`) in its
template before dropping its databases, then run `drop-stale-roles.sql -v ids=<id8>[,<id8>]` as the
superuser. Without `ids` it only lists the ids it finds, `live` or `stale`, and drops nothing; it refuses
an id a database still uses, so another demo's roles are never dropped.

What the `hn` and `hotel` demos cannot show: the hotel has no online check-in (the guest's link exists
only in the pre-arrival email, and a demo sends none) and no paid checkout (its rate plan is pay at the
hotel; the payment keys are placeholders, as a demo makes no outbound request).
