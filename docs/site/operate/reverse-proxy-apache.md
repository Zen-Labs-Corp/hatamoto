---
title: Put Apache in front
nav_title: Apache 2.4
description: Run Apache 2.4 in front of Hatamoto with a certbot certificate, on the host or as a Docker Compose service.
next: reverse-proxy-tls.md, hardening.md, configuration-reference.md
---

In this guide you put Apache 2.4 in front of Hatamoto. Apache holds the HTTPS certificate, which certbot obtains and renews, and forwards every request to Hatamoto's one port. At the end your site answers on `https://example.com`.

## Before you start

- Hatamoto running and answering on `127.0.0.1:8090`. See [Deploy with systemd](deploy-systemd.md) or [Deploy with Docker](deploy-docker.md).
- Apache 2.4.39 or later (older versions let a `//` prefix slip past path rules such as the hidden-file block; Debian 11 and Ubuntu 20.04 and later ship newer) with the Debian or Ubuntu layout (`a2enmod`, `a2ensite`), and certbot with its Apache plugin.
- A domain, here `example.com` and `www.example.com`, whose DNS points at the server, with ports 80 and 443 open.

## Steps

### Set up Apache

1. Enable the modules the file uses:

   ```bash
   sudo a2enmod ssl proxy proxy_http headers deflate
   ```

2. Get the certificate. certbot never edits your Apache file, so the file below stays as shown:

   ```bash
   sudo certbot certonly --apache -d example.com -d www.example.com
   ```

   If you already have a certificate from another source, change the two certificate paths in the file to point at it.

   certbot uses the distribution's `000-default` site on port 80 for this first certificate only. Step 6 replaces that site with the file's own `*:80` hosts instead of keeping both, so renewals and plain-HTTP requests go through this file.

3. Write `/etc/apache2/sites-available/hatamoto.conf`. It is the same file as `deploy/proxy/apache/hatamoto.conf` in the repository:

   ```apache
   # Hatamoto behind Apache 2.4: /etc/apache2/sites-available/hatamoto.conf
   # Needs Apache 2.4.39 or later, and: sudo a2enmod ssl proxy proxy_http headers deflate
   # Replace example.com with your domain. Get the certificate first:
   #   sudo certbot certonly --apache -d example.com -d www.example.com
   # Hatamoto sends its own security headers: do not set them here.
   # Your own settings go in /etc/apache2/hatamoto.d/*.conf (see the main host).

   # Requests for any other name are refused. Apache answers a name it does not know
   # from the first host it loaded, so these two must come first (see the page).
   <VirtualHost *:80>
       ServerName catch-all.invalid
       <Location "/">
           Require all denied
       </Location>
   </VirtualHost>

   <VirtualHost *:443>
       ServerName catch-all.invalid
       SSLEngine on
       SSLProtocol -all +TLSv1.2 +TLSv1.3
       SSLCipherSuite ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305
       SSLHonorCipherOrder off
       SSLCertificateFile /etc/letsencrypt/live/example.com/fullchain.pem
       SSLCertificateKeyFile /etc/letsencrypt/live/example.com/privkey.pem
       <Location "/">
           Require all denied
       </Location>
   </VirtualHost>

   <VirtualHost *:80>
       ServerName example.com
       ServerAlias www.example.com
       Redirect permanent / https://example.com/
   </VirtualHost>

   <VirtualHost *:443>
       ServerName www.example.com
       SSLEngine on
       SSLProtocol -all +TLSv1.2 +TLSv1.3
       SSLCipherSuite ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305
       SSLHonorCipherOrder off
       SSLCertificateFile /etc/letsencrypt/live/example.com/fullchain.pem
       SSLCertificateKeyFile /etc/letsencrypt/live/example.com/privkey.pem
       Redirect permanent / https://example.com/
   </VirtualHost>

   <VirtualHost *:443>
       ServerName example.com
       SSLEngine on
       SSLProtocol -all +TLSv1.2 +TLSv1.3
       SSLCipherSuite ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305
       SSLHonorCipherOrder off
       SSLCertificateFile /etc/letsencrypt/live/example.com/fullchain.pem
       SSLCertificateKeyFile /etc/letsencrypt/live/example.com/privkey.pem

       ProxyRequests Off
       ProxyPreserveHost On
       # mod_proxy adds X-Forwarded-For, and X-Forwarded-Host after this header is removed.
       # Both headers below must come from here, never from the client.
       RequestHeader unset X-Forwarded-Host
       RequestHeader set X-Forwarded-Proto "https"

       # Hidden files (/.env, /.git) never reach Hatamoto; /.well-known does. The pattern is
       # not anchored, so a // prefix cannot slip past it.
       <LocationMatch "/\.(?!well-known(/|$))">
           Require all denied
       </LocationMatch>

       # Your own settings (ProxyTimeout, extra ProxyPass lines), kept when this file is replaced.
       IncludeOptional /etc/apache2/hatamoto.d/*.conf

       # Apache sets no body cap on proxied requests (LimitRequestBody is not enforced under
       # ProxyPass); Hatamoto enforces its own limits (MEDIA_MAX_SIZE_MB, import caps).

       AddOutputFilterByType DEFLATE text/html text/css text/javascript application/javascript application/json application/ld+json application/xml application/rss+xml application/atom+xml text/xsl text/plain image/svg+xml

       # MCP answers with a stream: pass it on as it comes.
       ProxyPass "/mcp" "http://127.0.0.1:8090/mcp" flushpackets=on timeout=3600
       <Location "/mcp">
           SetEnv no-gzip 1
       </Location>

       # WordPress import (up to 257 MiB), backups and CSV imports take longer than a minute.
       # Put your admin address (hatamoto admin-url) in place of /k7qm-x2rf-9tdc/ and remove
       # the # sign.
       # BEGIN large admin uploads
       # ProxyPass "/k7qm-x2rf-9tdc/" "http://127.0.0.1:8090/k7qm-x2rf-9tdc/" timeout=900
       # END large admin uploads

       ProxyPass "/" "http://127.0.0.1:8090/"
       ProxyPassReverse "/" "http://127.0.0.1:8090/"
   </VirtualHost>
   ```

4. Read what the file does, and change what is yours:

   - `RequestHeader set X-Forwarded-Proto "https"` is required. `mod_proxy` adds `X-Forwarded-For` and `X-Forwarded-Host` but not the scheme, and Hatamoto trusts the scheme header, so it must be set, never passed on from the client. `RequestHeader unset X-Forwarded-Host` drops a value a client sends, because `mod_proxy` would otherwise append its own after it.
   - The `/mcp` lines pass the stream of the MCP endpoint (the way AI tools talk to your site) on as it comes: `flushpackets=on`, a long timeout and no compression. They come before the catch-all `ProxyPass`, which Apache applies in order.
   - The first two hosts answer any other name, or a bare address, with `403`, so scanners never reach Hatamoto. Apache answers an unknown name from the first host it loaded: step 6 disables the stock sites; on a server with other sites whose files sort before `hatamoto.conf`, save this file as `000-hatamoto.conf` instead. The `*:443` catch-all needs a certificate and uses the site's own.
   - `SSLProtocol -all +TLSv1.2 +TLSv1.3` and the cipher list (Mozilla's intermediate profile) refuse TLS 1.0 and 1.1; every `*:443` host carries them because the first one decides the handshake.
   - The `LocationMatch` block refuses `/.env`, `/.git` and any path with a part starting with a dot, except `/.well-known`. Hatamoto's scanner-probe counter then does not see those requests; delete the block to let them through.
   - To keep your own settings when you replace this file, create `/etc/apache2/hatamoto.d/` (`sudo mkdir -p /etc/apache2/hatamoto.d`). Files there are read inside the main host before the `ProxyPass` lines, for example `ProxyTimeout 300`, or the admin `ProxyPass` line. Keep them to settings like that: do not set or unset `X-Forwarded-*` with `RequestHeader`, do not re-allow dot paths with a `Require all granted` (the hidden-file block above them), and add a `ProxyPass` line only on purpose, because the first match wins and it would shadow the file's own.
   - Compression comes from `mod_deflate`. Hatamoto's own compression and the proxy's do not double-compress.
   - Apache sets no proxy body cap, and Hatamoto enforces its own limits (`MEDIA_MAX_SIZE_MB` and the import caps). Do not add `LimitRequestBody`: Apache does not apply it to proxied requests.
   - A WordPress import, a backup restore or a CSV import takes longer than Apache's default timeout. Put your admin address (`hatamoto admin-url`) in place of `/k7qm-x2rf-9tdc/` in the commented block and remove the `#` signs. The timeout is the `timeout=` key of `ProxyPass`, because `ProxyTimeout` is not valid inside a `Location`.

5. Check that nothing else sets security headers. A global `Header always set X-Frame-Options DENY`, or a similar line in `conf-enabled/security.conf`, replaces Hatamoto's `SAMEORIGIN` and breaks the admin preview. Remove it, or limit it to other virtual hosts.

6. Enable the site, check the configuration and reload:

   ```bash
   sudo a2dissite 000-default default-ssl
   sudo a2ensite hatamoto && sudo apachectl configtest && sudo systemctl reload apache2
   ```

   Disable `000-default` and `default-ssl` only if they serve nothing you need: if one does, move that site to its own file first, because the catch-all hosts answer `403` for every name that no site claims, on all sites of this server.

   `a2dissite` says "already disabled" for a site that is off, which is fine. This is the step that replaces the distribution's `*:80` site rather than adding a second one beside it.

   Then go on with the shared steps in [Reverse proxy and TLS](reverse-proxy-tls.md): security headers, the public address, trusted proxies and production mode.

### With Docker: Apache on the host

Install Apache on the host and use the file above unchanged, with Hatamoto's port published on loopback only (`127.0.0.1:8090:8090`, as in [Deploy with Docker](deploy-docker.md)). Apache then reaches Hatamoto from the network's bridge gateway, not from loopback, so set `HATAMOTO_TRUSTED_PROXIES` to that gateway as step 4 of [Reverse proxy and TLS](reverse-proxy-tls.md) describes.

### With Docker: Apache as a Compose service

1. Save the file above as `hatamoto.conf` beside `docker-compose.yml`, and point it at the Hatamoto service:

   ```bash
   sed -i 's/127.0.0.1:8090/hatamoto:8090/' hatamoto.conf
   ```

2. The official `httpd` image has no `a2enmod`, so build a small image that turns the modules on and includes the file. Save this as `Dockerfile.apache`:

   ```dockerfile
   FROM httpd:2.4.71
   RUN for m in ssl socache_shmcb proxy proxy_http headers deflate filter; do sed -i "s|^#\(LoadModule ${m}_module \)|\1|" /usr/local/apache2/conf/httpd.conf; done
   RUN printf 'Listen 443\nServerName example.com\nInclude conf/extra/hatamoto.conf\n' >> /usr/local/apache2/conf/httpd.conf
   ```

   The tag is the version this page is tested with; move to a newer one deliberately.

3. Get the certificate on the host, with certbot's `--standalone` or `--webroot` mode in place of `--apache`, for the same two names. Then add Apache to `production.yml` and stop publishing Hatamoto's port:

   ```yaml
   services:
     hatamoto:
       ports: !reset []
     apache:
       build:
         context: .
         dockerfile: Dockerfile.apache
       restart: unless-stopped
       depends_on:
         hatamoto:
           condition: service_started
           restart: true
       ports:
         - "80:80"
         - "443:443"
       volumes:
         - ./hatamoto.conf:/usr/local/apache2/conf/extra/hatamoto.conf:ro
         - ./hatamoto.d:/etc/apache2/hatamoto.d:ro
         - /etc/letsencrypt:/etc/letsencrypt:ro
       networks:
         default:
           ipv4_address: 172.30.0.10

   networks:
     default:
       ipam:
         config:
           - subnet: 172.30.0.0/24
             ip_range: 172.30.0.128/25
   ```

   The `depends_on` entry restarts Apache whenever Compose recreates `hatamoto` (after an update, for example), so it looks the address up again instead of keeping the old one and answering `502`. Compose does this only when Apache is part of the same command, so always run `up -d` for the whole project (step 5), never `up -d hatamoto` on its own. `restart: true` needs Docker Compose 2.17 or later: check with `docker compose version`.

4. Apache connects from its fixed address on the Compose network, so trust only that address: set `HATAMOTO_TRUSTED_PROXIES: 172.30.0.10` under the `hatamoto` service `environment:`. Do not trust the whole network: any other container on it could then forge `X-Forwarded-For`. Pick a subnet that no other network on the host uses. The `ip_range` line makes Docker hand out dynamic addresses only from `172.30.0.128/25`, so no other container is given `172.30.0.10`. Compose applies it only when it creates the network, so if the stack already runs, run `docker compose -f docker-compose.yml -f production.yml down` once first.

   ```yaml
   services:
     hatamoto:
       environment:
         HATAMOTO_TRUSTED_PROXIES: 172.30.0.10
   ```

5. Start it, and reload Apache after each certificate renewal with a deploy hook in `/etc/letsencrypt/renewal-hooks/deploy/`:

   ```bash
   docker compose -f docker-compose.yml -f production.yml up -d --build
   docker compose -f docker-compose.yml -f production.yml exec apache httpd -k graceful
   ```

   Run the same `up -d` after every change or update, without a service name. `up -d hatamoto` recreates Hatamoto with a new address but leaves Apache running with the old one, and every request answers `502` (see [Check it worked](#check-it-worked)).

### Without a domain

Create a self-signed test certificate for the server's address on your network, here `192.168.1.20`, on the server:

```bash
sudo mkdir -p /etc/apache2/ssl
sudo openssl req -x509 -newkey rsa:2048 -nodes -days 90 -subj /CN=192.168.1.20 -addext subjectAltName=IP:192.168.1.20 -keyout /etc/apache2/ssl/hatamoto.key -out /etc/apache2/ssl/hatamoto.crt
```

This replaces the file above: skip the certbot step, and enable this file instead of the domain one (`sudo a2dissite hatamoto` first if you already enabled it), so that Apache loads no `example.com` host and no Let's Encrypt certificate. Save it as `/etc/apache2/sites-available/hatamoto.conf`:

```apache-ip
<VirtualHost *:80>
    ServerName 192.168.1.20
    Redirect permanent / https://192.168.1.20/
</VirtualHost>

<VirtualHost *:443>
    ServerName 192.168.1.20
    SSLEngine on
    SSLProtocol -all +TLSv1.2 +TLSv1.3
    SSLCipherSuite ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305
    SSLHonorCipherOrder off
    SSLCertificateFile /etc/apache2/ssl/hatamoto.crt
    SSLCertificateKeyFile /etc/apache2/ssl/hatamoto.key

    ProxyRequests Off
    ProxyPreserveHost On
    RequestHeader unset X-Forwarded-Host
    RequestHeader set X-Forwarded-Proto "https"

    <LocationMatch "/\.(?!well-known(/|$))">
        Require all denied
    </LocationMatch>

    ProxyPass "/mcp" "http://127.0.0.1:8090/mcp" flushpackets=on timeout=3600
    <Location "/mcp">
        SetEnv no-gzip 1
    </Location>

    ProxyPass "/" "http://127.0.0.1:8090/"
    ProxyPassReverse "/" "http://127.0.0.1:8090/"
</VirtualHost>
```

Then run `sudo a2ensite hatamoto && sudo apachectl configtest && sudo systemctl reload apache2`.

Open `https://192.168.1.20/` and accept the browser's certificate warning on each device. The warning stays because the certificate does not come from a public authority, so use this for testing only.

### Behind Cloudflare

Leave the forwarding lines alone. Apache adds the address it saw (a Cloudflare edge address) to `X-Forwarded-For`, and Cloudflare's `CF-Connecting-IP` header passes through to Hatamoto unchanged, which is what Hatamoto reads. Do not strip or rewrite that header. (If you enable `mod_remoteip` with a trusted proxy as described below, it consumes `CF-Connecting-IP` and the visitor arrives in `X-Forwarded-For` instead.)

Optionally, make Apache's own access log show the visitor. Add these lines to the main `*:443` virtual host:

```text
LogFormat "%{CF-Connecting-IP}i %h %t \"%r\" %>s %b" visitor
CustomLog ${APACHE_LOG_DIR}/hatamoto.log visitor
```

`CF-Connecting-IP` is a request header: unless only Cloudflare can reach this server, a client that connects directly can write any address into this log column. Admit only Cloudflare (firewall or Authenticated Origin Pulls), see [Behind Cloudflare](reverse-proxy-tls.md#behind-cloudflare).

`mod_remoteip` also works for this, with one effect to know about: when the connecting address is in `RemoteIPTrustedProxy`, Apache logs the restored visitor in `%h` and `%a`, and the `X-Forwarded-For` header it sends to the backend carries that visitor address instead of the Cloudflare edge address (the address Apache appends to `X-Forwarded-For` was tested with Apache 2.4, `mod_proxy` and `RemoteIPHeader CF-Connecting-IP`). When the connecting address is not trusted, the header is ignored and `X-Forwarded-For` carries the connecting address. See [Access-log ingest](../ai-seo/access-log-ingest.md#tailing-an-apache-log).

## Check it worked

From any machine:

```bash
curl -sI https://example.com/
```

You see a `200` status line and exactly one `X-Frame-Options: SAMEORIGIN` line, which is what Hatamoto sends on public pages. Two lines, or `DENY`, mean something in your Apache configuration sets the header again.

If Apache as a Compose service answers `502` after Hatamoto was recreated on its own (`docker compose up -d hatamoto`), Apache still sends requests to the old container's address. Run `docker compose -f docker-compose.yml -f production.yml up -d` for the whole project, or restart Apache with `docker compose -f docker-compose.yml -f production.yml restart apache`.

For the other checks and for `502` and trusted-proxy problems, see [Reverse proxy and TLS](reverse-proxy-tls.md).
