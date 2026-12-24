---
title: Back up and restore
nav_title: Backups
description: Back up and restore a site with one command or by hand: the database, the server secret and uploaded media, in order, and test the restore before you need it.
next: ../updates/backups-and-rollback.md, hardening.md, configuration-reference.md
---

In this guide you back up the three things a Hatamoto site keeps its state in, restore them in the right order, and prove the backup works with a test restore. The commands are examples: adapt hosts, users, paths, retention and encryption to your environment.

## Back up and restore with the CLI

`hatamoto backup` does the whole job with one command each way. It writes one tar file under `$HATAMOTO_DATA/backups` that holds the database, every plugin's own schema, the media files, `secrets.env` (when the server wrote one) and, if you name it, your environment file.

```bash
hatamoto backup create --config /opt/hatamoto/config/hatamoto.env
hatamoto backup list
```

`create` needs `DATABASE_URL` and a `pg_dump` of the server's major version. Behind a transaction-mode pooler, set `DATABASE_DIRECT_URL` to the database itself: `create`, `restore` and the pre-update backup use it instead of `DATABASE_URL` when it is set. Every URL that the server accepts works: a host list is passed to `pg_dump` as a list, `service` and `servicefile` are ignored in favour of the host, port, user and database the URL resolves to, and parameters the tools cannot take are ignored. Restore is stricter, see below. Run it from the service's working directory, or set `MEDIA_UPLOAD_DIR`. The file holds secrets, so keep it private. Downloads from the admin are encrypted when you set a key (see "Encrypt backups" below); the file `hatamoto backup create` writes on the server is plain. Owners can also use Settings > Backups & recovery > Backups in the admin, and Hatamoto takes one before each update.

To restore onto a clean machine, create an empty database and the application role that owns it, run the **same Hatamoto version** that made the backup, and give it the new database in `DATABASE_URL`. Pass a superuser connection string, or one for a role with `CREATEROLE` and `CREATEDB` that can create objects in the target database, once, for the plugin role setup (see [Run on managed PostgreSQL](managed-postgresql.md)). `--dry-run` runs every check and writes nothing:

```bash
hatamoto backup restore 20261025T101500Z-manual --dry-run --admin-url postgres://postgres@localhost/postgres --config-out /opt/hatamoto/config/hatamoto.env
hatamoto backup restore 20261025T101500Z-manual --admin-url postgres://postgres@localhost/postgres --config-out /opt/hatamoto/config/hatamoto.env
```

Give `--admin-url` without a password and export `PGPASSWORD` (or use a `~/.pgpass` entry) so the admin password stays out of the process list and shell history. `PGPASSWORD` also overrides `~/.pgpass` for the app role, so if `DATABASE_URL` has no password, use `~/.pgpass` entries for both roles instead. The id comes from `hatamoto backup list`; a path to a `.tar` or `.tar.age` works too. For an encrypted `.tar.age` backup, add `--identity key.txt` (the private key file), or `--passphrase-stdin` to read the passphrase from standard input, or type the passphrase at the prompt on a terminal. A wrong key stops the restore before the database is touched. The command refuses, and writes nothing, when `--admin-url` is missing, cannot connect, is neither a superuser nor a role with `CREATEROLE` and `CREATEDB` (with `CREATE` on the target database) or reaches another cluster, when `DATABASE_URL` (`DATABASE_DIRECT_URL` when set) names no role or database or carries a list of hosts, `service`, `servicefile` or a query parameter with no libpq environment variable (such as `search_path` or `sslpassword`; `sslmode`, `sslrootcert`, `sslcert`, `sslkey`, `connect_timeout`, `application_name`, `options`, `target_session_attrs`, `require_auth`, `sslnegotiation`, `min_protocol_version`, `max_protocol_version`, `passfile` and the like are passed on, and the pgx-only `pool_*`, `default_query_exec_mode` and cache settings are dropped; a `user` or `dbname` query parameter wins over the URL's user and path), when `--config-out` is not an absolute path in an existing directory, when `PGSERVICE`, `PGSERVICEFILE` or `PGHOSTADDR` is set in the environment (unset them first), when the version differs, when the PostgreSQL major version of the server or of `psql` and `pg_restore` differs from the backup's, when the update signing keys built into the binary differ, when the target database or the media directory is not empty, or when a different `secrets.env` is already in place. It writes the saved config file only where you say: pass `--config-out <absolute path>` (its directory must exist). Without the flag it prints the path recorded in the backup as a hint and writes nothing, and it never overwrites a file. If a step fails, drop and recreate the empty database and empty the media directory before you run it again. Restore into a cluster that no longer holds the original site's plugin roles.

### Restore with Docker

This moves a site from one Docker setup to another, for example to a new server. It uses the compose file from [Install with Docker](../getting-started/install-docker.md). Use the **same Hatamoto version** on both sides.

> [!WARNING]
> Restore before the new Hatamoto starts for the first time. Once it has started, its database and its secrets are no longer empty and the restore refuses to run.

1. On the old server, make a backup and note the path it prints:

   ```bash
   docker compose exec hatamoto hatamoto backup create
   ```

2. Copy the file out of the container, using the name from that path, and take it to the folder on the new server that holds your `docker-compose.yml`:

   ```bash
   docker compose cp hatamoto:/data/backups/20261025T101500Z-manual.tar backup.tar
   ```

3. On the new server, start only the database, and let the container read the file:

   ```bash
   docker compose up -d db
   chmod 644 backup.tar
   ```

4. Check the backup first. This writes nothing:

   ```bash
   docker compose run --rm -e PGPASSWORD=hatamoto -v ./backup.tar:/backup.tar:ro hatamoto \
     backup restore /backup.tar --admin-url postgres://hatamoto@db:5432/postgres --dry-run
   ```

   `PGPASSWORD` is the `POSTGRES_PASSWORD` of your compose file. The last line reads `dry run: nothing written`.

5. Run the same command without `--dry-run`. It ends with `restore complete`. It also prints a warning that the backup holds no config: that is right here, as your settings are in the compose file.

6. Start Hatamoto with `docker compose up -d`. Sign in at the same admin address and with the same password as before.

7. The backup holds your database and your server secret. Delete `backup.tar`, or move it somewhere private.

If step 5 stops part way, or Hatamoto has already started here, the new setup is not empty any more. If it holds nothing you need, `docker compose down -v` removes its volumes **with everything in them**; then begin again at step 3.

## Copy backups off the server

Settings > Backups & recovery > Backups has an Off-site copy card for owners. Point it at an S3-compatible bucket (Amazon S3, Cloudflare R2, Backblaze, MinIO or similar), choose a daily or weekly time in UTC, and each scheduled backup is uploaded (the provider checks each part's SHA-256 on receipt, and the size and recorded checksum are read back), and the oldest copies beyond the number you keep are removed. "Back up and upload now" does one on demand, and the dashboard health card shows when the last upload failed or is late. The secret key is stored sealed and never shown again. Set a key under Backup encryption first (below): the bucket then only receives `.tar.age` copies. Still use a private bucket and an access key that can only write to it, because the backup holds your database and `secrets.env`.

On a machine with no database, name the bucket in `HATAMOTO_OFFSITE_ENDPOINT`, `HATAMOTO_OFFSITE_REGION`, `HATAMOTO_OFFSITE_BUCKET`, `HATAMOTO_OFFSITE_PREFIX`, `HATAMOTO_OFFSITE_ACCESS_KEY` and `HATAMOTO_OFFSITE_SECRET_KEY`, then run `hatamoto backup list --remote` and `hatamoto backup restore --from-offsite <id> --admin-url <superuser URL>`. Add `--dry-run` first. The full reference is in the repository's `docs/BACKUPS.md`.

### Encrypt backups

The key card on the same page encrypts downloads and off-site copies with **age**, a small file encryption tool, so they leave the server unreadable without your key. Choose one of three ways to set it:

- **Generate a key.** Your browser makes the key pair. The private key is shown once and never sent to the server: copy it somewhere safe before you leave the page.
- **Paste a public key.** Use an age public key (`age1...`) made elsewhere, for example with `age-keygen`.
- **Use a passphrase.** The server stores it sealed with the server secret. This protects a leaked bucket or download, not a compromised server.

Changing the key leaves older copies on the old key, so keep every old private key. Local backups, including the one taken before an update, stay plain `.tar` files on the server, so a rollback needs no key. Turning encryption on, changing it or turning it off asks for your password again. To open a copy by hand: `age -d -i key.txt <id>.tar.age > backup.tar`. The details are in the repository's `docs/BACKUPS.md`.

## Manual procedure (fallback)

The rest of this page is the manual way to back up and restore. Use it when the CLI cannot run, or to understand what the CLI does.

## Before you start

- A shell on the server, as a user that can read the data and upload directories.
- `pg_dump` and `pg_restore` whose major version matches your Postgres server.
- The service's `DATABASE_DIRECT_URL` (or `DATABASE_URL` when you have no separate direct URL) in your shell.
- A place off the machine to copy backups to.

A complete backup has three parts, taken as close together in time as you can:

| What | Where | Why |
|---|---|---|
| The database | the database in `DATABASE_URL` | Content, users, settings, installed themes and plugins, plugin data, redirects, forms, analytics. |
| The server secret | `$HATAMOTO_SECRETS_DIR` (default `./data/secrets`, `/data/secrets` in the image), or your secret manager | Keys flash cookies, theme preview links and stored import credentials, and encrypts the SMTP password saved in Settings > Email. It must stay the same. |
| Uploaded media | `MEDIA_UPLOAD_DIR` (default `./uploads`, `/app/uploads` in the image) | The files behind the media library. The database only stores their records. |

The other files Hatamoto writes, most of which can be rebuilt, are listed in the [configuration reference](configuration-reference.md).

## Steps

### Back up

1. Dump the database in custom format, which is compact and restores selectively. The second command is the Docker Compose version:

   ```bash
   pg_dump --format=custom --no-owner --file hatamoto-$(date +%F).dump "${DATABASE_DIRECT_URL:-$DATABASE_URL}"
   docker compose exec -T db pg_dump -U hatamoto --format=custom hatamoto > hatamoto-$(date +%F).dump
   ```

2. Protect the dumps like the database: tight file permissions and encryption at rest. They hold every user's email, password hashes, form submissions and stored credentials. For large sites, physical backups with point-in-time recovery (your host's tools, or a tool such as pgBackRest) beat logical dumps; Hatamoto only needs the restored database to be complete.

3. Back up the secret. If you set `HATAMOTO_SECRET` (or its old name `JWT_SECRET`), make sure the environment file or secret manager is in your backup. If the server generated it, copy the directory; the file inside, `secrets.env`, has mode 0600, so treat the archive the same way. Under Docker it is the `secrets` volume, and `docker compose cp hatamoto:/data/secrets/secrets.env .` copies it out.

   ```bash
   tar --create --gzip --file hatamoto-secrets-$(date +%F).tar.gz -C /opt/hatamoto/data secrets
   ```

4. Copy the media files, after the database dump: a file with no database row is harmless, but a row whose file is missing shows a broken image. Any file-level tool works: `rsync`, restic, a filesystem snapshot or a volume backup.

   ```bash
   rsync -a --delete /opt/hatamoto/uploads/ backup-host:/backups/hatamoto/uploads/
   ```

5. Run steps 1 to 4 from a scheduler (cron or a systemd timer) as often as you can afford to lose content, copy the files off the machine, and keep several generations.

The dump Hatamoto takes before each update lives on the same disk and only exists around updates, so it does not replace these steps; see [Backups and rollback](../updates/backups-and-rollback.md). Neither does `hatamoto export`: it leaves out password hashes, sessions, API keys, installed packages and plugin data, and is for moving a site ([Export and import](../migrate-contribute/export-import.md)).

### Restore

1. Stop Hatamoto so nothing writes during the restore (`sudo systemctl stop hatamoto-api` or `docker compose stop hatamoto`).
2. Create an empty database and a role for the application, or drop and recreate the existing one.
3. Restore the dump. `--no-owner` with `--role` set to the role in `DATABASE_URL` works when the original owner does not exist on the new server:

   ```bash
   pg_restore --no-owner --role=hatamoto --dbname hatamoto hatamoto-2026-01-15.dump
   ```

4. Put `secrets.env` back in the secrets directory with mode 0600, or set `HATAMOTO_SECRET` to the original value. Without it, stored import credentials and the saved SMTP password cannot be decrypted, and preview links stop working.
5. Restore the media files to `MEDIA_UPLOAD_DIR`, owned by the service user.

   If you use off-site copies, a restored install shares the original's bucket and prefix, and its first scheduled upload would prune the original's copies. `hatamoto backup restore` switches the card off for you; after this manual restore, stop the first scheduled upload by switching the card off in Settings > Backups & recovery > Backups (or changing the prefix) as soon as Hatamoto is up, or run `UPDATE hatamoto_offsite_settings SET enabled = false` before you start it. This matters most when you restore onto a test machine while the original still runs.
6. Start Hatamoto. It applies any **migrations**, the steps that update the database structure to match the program, that the restored database lacks. A database that a newer release migrated further does not stop an older program, which is what makes rolling back one release safe.

Plugins that use their own database role need it created again after a restore into another Postgres cluster: reload or grant the plugin again. Details are under plugin database access in the [configuration reference](configuration-reference.md). For an update that went wrong, rolling back to the previous release is usually faster than a restore.

## Check it worked

After a real restore, run `hatamoto migrate status` and `curl -s http://127.0.0.1:8090/ready`, sign in, open the media library, view a page with an image, and send a test email from **Settings > Email**.

Test the restore before you need it, once a quarter. Restore the latest dump into a scratch database and start a throwaway instance against it with its own settings, so it cannot touch the real site:

```bash
API_PORT=8091 MEDIA_UPLOAD_DIR=/tmp/restore-uploads HATAMOTO_UPDATES=off HATAMOTO_WORKER=off \
HATAMOTO_SECRET=<original-secret> \
DATABASE_URL=postgres://hatamoto:<password>@127.0.0.1:5432/hatamoto_restore?sslmode=disable \
hatamoto serve
```

Run it from an empty directory, because it may create a `./data` directory there. `HATAMOTO_WORKER=off` keeps the copy from running scheduled jobs such as publishing. Sign in on port 8091 and check that your content is there. If `pg_restore` reports a version error, your `pg_restore` is older than the `pg_dump` that wrote the file: use matching client tools.
