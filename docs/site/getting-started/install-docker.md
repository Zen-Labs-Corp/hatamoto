---
title: Install with Docker
nav_title: Install with Docker
description: Run Hatamoto and its database together with Docker Compose, using the published release image pinned to one version.
next: first-run.md, ../operate/deploy-docker.md
---

In this guide you write one compose file and start Hatamoto and its database with one Docker command, using the signed image published for each release. When you finish, your site answers on port 8090 and the server prints a setup code, which you use in the next guide to create your owner account. This setup suits a server you keep and update; to see Hatamoto work for the first time, the [Quickstart](../start-here/quickstart.md) is shorter.

## Before you start

- Docker with Compose version 2. Check with `docker compose version`, which prints `Docker Compose version v2` followed by more numbers.
- A 64-bit computer (x86 or ARM) and an internet connection.
- Port 8090 free on your computer. See [Before you install](before-you-install.md).

## Steps

### Create the compose file

1. Find the newest release. Open [github.com/Zen-Labs-Corp/hatamoto/releases/latest](https://github.com/Zen-Labs-Corp/hatamoto/releases/latest) and note its tag, such as `v1.5.2`. Use the tag as it is written there, with the leading `v`.

   The image is published after the release, so if Docker later says the tag was not found, use the release before it.

2. Make an empty folder and go into it:

   ```bash
   mkdir hatamoto-demo
   cd hatamoto-demo
   ```

3. Create a file named `docker-compose.yml`. A **compose file** tells Docker which containers to start together: here, the Postgres database (`db`) and Hatamoto (`hatamoto`). **Postgres** is the database Hatamoto stores everything in. The `volumes` lines create **Docker volumes**, storage that survives when a container is replaced, so your data is kept. Replace `v1.5.2` with the tag you found:

   ```yaml
   services:
     db:
       image: postgres:16
       environment:
         POSTGRES_USER: hatamoto
         POSTGRES_PASSWORD: hatamoto
         POSTGRES_DB: hatamoto
       volumes:
         - pgdata:/var/lib/postgresql/data
       healthcheck:
         test: ["CMD-SHELL", "pg_isready -U hatamoto"]
         interval: 5s
         timeout: 5s
         retries: 10

     hatamoto:
       image: ghcr.io/zen-labs-corp/hatamoto:v1.5.2
       depends_on:
         db:
           condition: service_healthy
       environment:
         ENVIRONMENT: development
         DATABASE_URL: postgres://hatamoto:hatamoto@db:5432/hatamoto?sslmode=disable
         API_HOST: 0.0.0.0
         API_PORT: 8090
         CSP_ENFORCE: "${CSP_ENFORCE:-}"
         SECURITY_HEADERS_DISABLED: "false"
       restart: unless-stopped
       stop_grace_period: 45s
       volumes:
         - data:/data
         - secrets:/data/secrets
         - uploads:/app/uploads
       ports:
         - "8090:8090"

   volumes:
     pgdata:
     secrets:
     uploads:
     data:
   ```

   Use a version such as `v1.5.2` rather than `latest`. The tag sets the release the container starts from. With the default `HATAMOTO_UPDATES`, the server still installs new patch and minor releases itself into the `data` volume. To hold one version, also set `HATAMOTO_UPDATES` to `notify` or `off`: see [Pin or turn off updates](../updates/pin-or-turn-off-updates.md). The image carries `pg_dump` 16 for the backup before an update, so keep `postgres:16`.

   The database publishes no port on your computer, so a Postgres you already run there does not get in the way. Only Hatamoto reaches it, inside Docker; to open it yourself, run `docker compose exec db psql -U hatamoto`. `restart` brings Hatamoto back if it stops, and the 45 second grace period lets it shut down cleanly. Keep the `secrets` volume: it holds the server secret, which must stay the same across restarts.

   The empty `CSP_ENFORCE` leaves the default alone: a new install blocks scripts from other sites. [Hardening](../operate/hardening.md) explains what changes.

### Start Hatamoto

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`.

1. Download the image and start both containers:

   ```bash
   docker compose up -d
   ```

   The first run downloads the image. Hatamoto waits until the database is ready, then starts on port 8090.

2. Find the setup code. The **setup code** is a one-time code the server prints to its log so only someone with access to the server can create the first owner. Read it from the log:

   ```bash
   docker compose logs hatamoto | grep -i setup
   ```

   You see a line that ends like this:

   ```text
   msg="Setup: open /k7qm-x2rf-9tdc/setup and enter code K7M2-RT9P" setup_code=K7M2-RT9P
   ```

   To choose the code yourself, add `HATAMOTO_SETUP_CODE` (at least 12 characters) under `environment:` and run `docker compose up -d` again.

### Stop, restart and move to a newer release

1. Run these from the same folder:

   ```bash
   # follow the log, Ctrl+C to stop following
   docker compose logs -f hatamoto
   # restart Hatamoto; data, secret and sign-ins are kept
   docker compose restart hatamoto
   # stop everything and keep all data
   docker compose down
   # stop everything and DELETE all data, the database too
   docker compose down -v
   ```

   To move to a newer release, first run `docker compose exec hatamoto hatamoto update status` and never set a tag older than the release on its `version` line, because an older image is started in place of a newer installed release. Then change the tag on the `image:` line of the `hatamoto` service, then run `docker compose up -d` again: Docker downloads the new image and replaces the container, and your volumes stay.

   To run any other Hatamoto command, put it after `docker compose exec hatamoto`, for example `docker compose exec hatamoto hatamoto version`.

## Check it worked

1. `docker compose ps` shows the `hatamoto` container as `healthy` within about a minute of starting.

2. `docker compose logs hatamoto | grep -i setup` shows a line with `msg="Setup: open ..."` and your setup address, as in step 2 of Start Hatamoto.

3. Open `http://localhost:8090/` in a browser to see the starter home page, and open the setup address from that line to reach the setup wizard. Continue with [First run](first-run.md).

Open the admin on the computer that runs Docker, through `localhost`. From another device on your network, for example at `http://192.168.1.20:8090`, the public pages load but every admin page, the setup wizard included, answers with the site's not-found page. Browsers send the headers the admin checks only over HTTPS or to `localhost`. To use the admin from another device, serve it over HTTPS, as in [Without a domain](../operate/reverse-proxy-tls.md#without-a-domain).

If `docker compose up` says `manifest unknown` or `not found` for the image, the tag does not exist: check that it matches a release exactly and starts with `v`.

This setup runs in development mode, uses a well-known database password and serves plain HTTP. Before you put a site on the internet, follow [Deploy with Docker](../operate/deploy-docker.md), which covers the volumes and what to change for production.

> [!NOTE]
> To build the image yourself from a checkout of the source instead, use the repository's `docker-compose.build.yml` on top of `docker-compose.yml`: `docker compose -f docker-compose.yml -f docker-compose.build.yml up --build`.
