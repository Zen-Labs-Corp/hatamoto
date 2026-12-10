---
title: Quickstart
nav_title: Quickstart
description: Run Hatamoto on your own computer, create your owner account and publish a change in about 5 minutes.
next: build-your-first-site.md, ../getting-started/install-binary.md, ../coming-from/wordpress.md
---

Run Hatamoto on your own computer, create your owner account and publish a change. You copy one file and run one command, and it takes about 5 minutes.

::: tabs
@tab On my computer (Docker)
This page. You need Docker, a program that runs software in containers. Nothing else is installed: two containers start, and one command removes everything again. The site runs on your computer and is not public.

@tab On a Linux server
To keep the site, start with [Install the binary](../getting-started/install-binary.md): the program file, a service and HTTPS.

@tab No server at all
Use a host that runs Hatamoto for you: [Deploy on Railway](../getting-started/deploy-railway.md), [Deploy on Render or DigitalOcean](../getting-started/deploy-render-digitalocean.md), or [Deploy on Floo](../getting-started/deploy-floo.md). You get a public address at the end.
:::

## Before you start

Check that Docker can run Compose files. A **compose file** is a short text file that describes the containers to start.

```bash
docker compose version
```

It prints a line that starts with `Docker Compose version`. Port `8090` on your computer must be free: nothing else may already answer at `http://localhost:8090`.

## Run it

::: steps
1. Save this file as `compose.yml` in an empty folder. It starts two containers: **Postgres**, the database where Hatamoto keeps everything, and Hatamoto itself. The `data`, `uploads` and `pgdata` entries are **Docker volumes**, storage that Docker keeps outside the containers so your site survives a restart.

   ```yaml title="compose.yml"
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
       ports:
         - "8090:8090"
       volumes:
         - data:/data
         - uploads:/app/uploads

   volumes:
     pgdata:
     data:
     uploads:
   ```

2. Start it. In that folder, run:

   ```bash
   docker compose up -d
   ```

   The first start downloads both images, which takes about a minute. `v1.5.2` is the Hatamoto release this page was checked with. To run a newer release, change the number.

3. Get your setup code. The **setup code** is a one-time code that Hatamoto prints in its log, so only someone who can read the log can create the first owner account.

   ```bash
   docker compose logs hatamoto | grep -i setup
   ```

   The command may also print a line about a migration. The one you need looks like this:

   ```text
   time=2026-12-10T03:40:56.741Z level=WARN msg="Setup: open /k7qm-x2rf-9tdc/setup and enter code K7M2-RT9P" setup_code=K7M2-RT9P
   ```

4. Open `http://localhost:8090` followed by that address, for example `http://localhost:8090/k7qm-x2rf-9tdc/setup`.

5. Finish the setup wizard. Enter the setup code, your name, your email and a password of 12 or more characters. Then go through the short screens: **Your account**, **Admin address**, **Your site**, **Email** (select **Skip**), **Look**, **Content** and **Done**. On **Content**, pick **Install starter content**.

   > [!NOTE]
   > Bookmark your admin address. The `/k7qm-x2rf-9tdc` part is private to your install, so bots cannot find your sign-in page. To print it again, run `docker compose exec hatamoto hatamoto admin-url`.

6. Publish a change. Open your admin address. If the admin shows **Complete your profile**, check your name and select **Save and continue**. Then open **Content** and pick one of the two starter blog posts (**Hello, world** or **How this site works**). Change its title, select **Update**, then select **View on site**. The starter posts are already published, so **Update** saves your change to the live post.
:::

> [!NOTE]
> **It worked.** The title of `http://localhost:8090/` is your site name, and the post shows its new title.

## What happened

You can skip this and come back later.

| Part | What it is |
|---|---|
| One program | Hatamoto is one program: web server, admin, page builder and update agent. It builds each page on the server, so the site needs no build step, Node or PHP. The image is signed, and so is every release. |
| Data in volumes | `pgdata` holds the database files (pages, posts, users, settings), `data` holds secrets and state, and `uploads` holds your images. `docker compose down` keeps all of it. `docker compose down -v` deletes everything, the database too. |
| The setup code | Anyone could open a new site before you do. The code proves you can read the log. The wizard closes for good when setup is finished. |
| Starter content | A home page, About and Contact pages, two posts, menus and a contact form. It is ordinary content you can edit or delete. |
| Supervisor | The container runs `hatamoto supervise`. This **supervisor** watches the server, can update Hatamoto in place, takes a backup first and rolls back if the new version fails. See [How updates work](../updates/overview.md). |

> [!WARNING]
> This setup is for trying Hatamoto. It runs in development mode with a well-known database password and plain HTTP. Before you put a site on the internet, follow [Harden an instance](../operate/hardening.md).

## If something went wrong

::: details Port 8090 is already in use
In `compose.yml`, change `"8090:8090"` to `"8091:8090"`, run `docker compose up -d` again and use `http://localhost:8091` instead of `http://localhost:8090`.
:::

::: details The admin says "Page not found" from another device
Browsers send the headers the admin checks only over HTTPS or on `localhost`, so the admin refuses a plain HTTP address on another device and shows "Page not found". Open it in a browser on the computer that runs Docker, or serve it over HTTPS.
:::

::: details There is no setup line in the log
Wait until `docker compose ps` shows `healthy`, then run the log command again. If you set `HATAMOTO_SETUP_CODE` yourself, the log still prints a `Setup:` line but not the code: use your value. A weak value stops Hatamoto from starting.
:::
