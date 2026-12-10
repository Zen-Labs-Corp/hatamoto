---
title: Put nginx in front
nav_title: nginx
description: Run nginx in front of Hatamoto with a certbot certificate, on the host or as a Docker Compose service.
next: reverse-proxy-tls.md, hardening.md, configuration-reference.md
---

In this guide you put nginx in front of Hatamoto. nginx holds the HTTPS certificate, which certbot obtains and renews, and forwards every request to Hatamoto's one port. At the end your site answers on `https://example.com`.

## Before you start

- Hatamoto running and answering on `127.0.0.1:8090`. See [Deploy with systemd](deploy-systemd.md) or [Deploy with Docker](deploy-docker.md).
- nginx and certbot with its nginx plugin. The file needs nginx 1.19.4 or later, which Debian 12 and Ubuntu 24.04 ship. Ubuntu 22.04 and Debian 11 ship 1.18: step 3 shows the change it needs. On nginx 1.25.1 or later, `nginx -t` warns that the `http2` parameter of `listen` is deprecated: the warning is harmless, and you can silence it by deleting `http2` from the four `listen ... 443 ssl http2` lines (IPv4 and IPv6) and adding `http2 on;` below each pair.
- A domain, here `example.com` and `www.example.com`, whose DNS points at the server, with ports 80 and 443 open.

## Steps

### Set up nginx

1. Get the certificate first. certbot never edits your nginx file, so the file below stays as shown:

   ```bash
   sudo certbot certonly --nginx -d example.com -d www.example.com
   ```

   If you already have a certificate from another source, change the two `ssl_certificate` paths in the file to point at it.

2. Write `/etc/nginx/conf.d/hatamoto.conf`. It is the same file as `deploy/proxy/nginx/hatamoto.conf` in the repository:

   ```nginx
   # Hatamoto behind nginx: /etc/nginx/conf.d/hatamoto.conf
   # Needs nginx 1.19.4 or later (ssl_reject_handshake); for older nginx see the second server block.
   # Replace example.com with your domain. Get the certificate first:
   #   sudo certbot certonly --nginx -d example.com -d www.example.com
   # Hatamoto sends its own security headers: do not add them here.
   # Your own limits and timeouts go in /etc/nginx/hatamoto.d/*.conf (see location /).

   # Requests for any other name or a bare address: close the connection, refuse the handshake.
   server {
       listen 80 default_server;
       listen [::]:80 default_server;
       return 444;
   }

   server {
       listen 443 ssl default_server;
       listen [::]:443 ssl default_server;
       ssl_protocols TLSv1.2 TLSv1.3;
       ssl_ciphers ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305;
       ssl_prefer_server_ciphers off;
       ssl_reject_handshake on;
       return 444;
       # nginx before 1.19.4: delete the ssl_reject_handshake line, create the certificate the page shows
       # and remove the # signs below.
       # BEGIN nginx before 1.19.4
       # ssl_certificate /etc/nginx/ssl/catch-all.crt;
       # ssl_certificate_key /etc/nginx/ssl/catch-all.key;
       # END nginx before 1.19.4
   }

   server {
       listen 80;
       listen [::]:80;
       server_name example.com www.example.com;
       return 301 https://example.com$request_uri;
   }

   server {
       listen 443 ssl http2;
       listen [::]:443 ssl http2;
       server_name www.example.com;
       ssl_certificate /etc/letsencrypt/live/example.com/fullchain.pem;
       ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem;
       ssl_protocols TLSv1.2 TLSv1.3;
       ssl_ciphers ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305;
       ssl_prefer_server_ciphers off;
       return 301 https://example.com$request_uri;
   }

   server {
       listen 443 ssl http2;
       listen [::]:443 ssl http2;
       server_name example.com;
       ssl_certificate /etc/letsencrypt/live/example.com/fullchain.pem;
       ssl_certificate_key /etc/letsencrypt/live/example.com/privkey.pem;
       ssl_protocols TLSv1.2 TLSv1.3;
       ssl_ciphers ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305;
       ssl_prefer_server_ciphers off;

       # Largest upload: max(max(MEDIA_MAX_SIZE_MB, MEDIA_MAX_AV_MB) * 4/3, 25) + 5 MB (MCP sends files as base64).
       # Raise it in /etc/nginx/hatamoto.d/, not here: nginx refuses the same directive twice.
       client_max_body_size 406m;

       gzip on;
       gzip_vary on;
       gzip_types text/css text/javascript application/javascript application/json application/ld+json application/xml application/rss+xml application/atom+xml text/xsl text/plain image/svg+xml;

       proxy_http_version 1.1;
       proxy_set_header Connection "";
       proxy_set_header Host $host;
       proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
       proxy_set_header X-Forwarded-Proto $scheme;
       proxy_set_header X-Forwarded-Host $host;

       location / {
           proxy_pass http://127.0.0.1:8090;
           # Files here may set client_max_body_size and proxy_*_timeout; they apply to
           # every path below. Never proxy_set_header: it would drop the lines above.
           include /etc/nginx/hatamoto.d/*.conf;

           # MCP answers with a stream: pass it on as it comes.
           location = /mcp {
               proxy_pass http://127.0.0.1:8090;
               proxy_buffering off;
               proxy_read_timeout 3600s;
               gzip off;
           }

           # WordPress import (up to 257 MiB), backups and CSV imports. Put your admin
           # address (hatamoto admin-url) in place of /k7qm-x2rf-9tdc/ and remove the # signs.
           # The limit inside must not be below the server-level one above and must cover
           # MEDIA_MAX_AV_MB plus 1 MiB of framing (406m for the default 300).
           # BEGIN large admin uploads
           # location ^~ /k7qm-x2rf-9tdc/ {
           #     proxy_pass http://127.0.0.1:8090;
           #     client_max_body_size 406m;
           #     proxy_request_buffering off;
           #     proxy_read_timeout 900s;
           #     proxy_send_timeout 900s;
           # }
           # END large admin uploads
       }

       # Hidden files (/.env, /.git) never reach Hatamoto; /.well-known does (ACME, security.txt).
       location ~ /\.(?!well-known(/|$)) {
           return 404;
       }
   }
   ```

3. Read what the file does, and change what is yours:

   - The `proxy_set_header` lines sit at server level on purpose. A `location` that sets any `proxy_set_header` of its own inherits none of the others, so the locations below only add `proxy_pass` and other directives.
   - `$proxy_add_x_forwarded_for` appends the address nginx saw to what the client sent. That is safe: Hatamoto reads the list from the right and stops at the first address it does not trust, so entries a client invents on the left are ignored.
   - The `location ~ /\.` block answers `404` for `/.env`, `/.git` and any path with a part starting with a dot, except `/.well-known` (certificate checks, `security.txt`). nginx matches the decoded, cleaned path, so `//.git/config` or `/%2e%65nv` cannot slip past it. Hatamoto's scanner-probe counter then does not see those requests; delete the block to let them through.
   - The `/mcp` block passes the stream of the MCP endpoint (the way AI tools talk to your site) on as it comes: no buffering, no compression, and a read timeout longer than its 30 minute session.
   - The file has no `zstd`, because nginx has no built-in zstd, so it compresses with gzip only (`text/html` is always compressed once `gzip on;` is set). Hatamoto's own compression and the proxy's do not double-compress.
   - `client_max_body_size 406m;` covers the largest form upload (25 MB), an audio or video upload at the default `MEDIA_MAX_AV_MB` of 300, and a WordPress import. The rule: at least max(max(`MEDIA_MAX_SIZE_MB`, `MEDIA_MAX_AV_MB`) x 4/3, 25) + 5 MB (the 4/3 is for a media upload through MCP, which sends the file as base64). A WordPress import of up to 257 MiB, a backup restore or a CSV import needs more, and a longer timeout. Put your admin address (`hatamoto admin-url`) in place of `/k7qm-x2rf-9tdc/` in the commented block and remove the `#` signs, and only the admin gets the larger limit. The admin block is a `^~` location, and nginx does not check regular-expression locations after a `^~` match, so the `location ~ /\.` block above no longer covers paths under your admin address (for example `/k7qm-x2rf-9tdc/.git`). Hatamoto answers those itself, so nothing on disk is exposed.
   - To change the body limit or a timeout without editing this file, create `/etc/nginx/hatamoto.d/` and put the directive in a `.conf` file there, for example `client_max_body_size 100m;`:

     ```bash
     sudo mkdir -p /etc/nginx/hatamoto.d
     echo 'client_max_body_size 100m;' | sudo tee /etc/nginx/hatamoto.d/limits.conf
     ```

     nginx includes those files inside `location /`, so they apply to every path and win over the server-level value (nginx refuses the same directive twice in one block, which is why the include sits one level down). `/mcp` keeps its own read timeout and the admin block its own limit. Do not put `proxy_set_header` there. The files survive when you replace this one.
   - The file listens on IPv4 and IPv6. On a server with IPv6 turned off in the kernel nginx cannot start with the `[::]` lines, so delete them there.
   - The first two `server` blocks take requests for any other name or a bare address: plain HTTP gets its connection closed (444) and HTTPS has its handshake refused (`ssl_reject_handshake`) or, when the certificate name matches but the `Host` header does not, its connection closed (`return 444`), so scanners never reach Hatamoto. On nginx 1.18, delete `ssl_reject_handshake on;`, create a throwaway certificate and remove the `#` signs between the `BEGIN` and `END nginx before 1.19.4` lines:

     ```bash
     sudo mkdir -p /etc/nginx/ssl
     sudo openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj /CN=catch-all.invalid -keyout /etc/nginx/ssl/catch-all.key -out /etc/nginx/ssl/catch-all.crt
     ```
   - `ssl_protocols TLSv1.2 TLSv1.3` and the `ssl_ciphers` list (Mozilla's intermediate profile) refuse TLS 1.0 and 1.1, which older distribution defaults still allow. nginx takes the protocol list from the port's default server, so every `443` block carries it.
   - Do not add the security headers here with `add_header`. Hatamoto sends them, and a second copy would appear twice.

4. On Debian and Ubuntu, remove the stock site first, unless it serves something you need (then delete only its `default_server` flags): its `default_server` would clash with the catch-all, and the catch-all applies to every site on this server, not only Hatamoto. If `nginx -t` reports a duplicate default server, another file still has `default_server`; remove it there. Then check the file and load it:

   ```bash
   sudo rm -f /etc/nginx/sites-enabled/default
   sudo nginx -t && sudo systemctl reload nginx
   ```

5. Go on with the shared steps in [Reverse proxy and TLS](reverse-proxy-tls.md): security headers, the public address, trusted proxies and production mode.

### With Docker: nginx on the host

Install nginx on the host and use the file above unchanged, with Hatamoto's port published on loopback only (`127.0.0.1:8090:8090`, as in [Deploy with Docker](deploy-docker.md)). nginx then reaches Hatamoto from the network's bridge gateway, not from loopback, so set `HATAMOTO_TRUSTED_PROXIES` to that gateway as step 4 of [Reverse proxy and TLS](reverse-proxy-tls.md) describes.

### With Docker: nginx as a Compose service

1. Save the file above as `hatamoto.conf` beside `docker-compose.yml`, and point it at the Hatamoto service:

   ```bash
   sed -i 's/127.0.0.1:8090/hatamoto:8090/' hatamoto.conf
   ```

2. Get the certificate on the host, with certbot's `--standalone` or `--webroot` mode in place of `--nginx`, for the same two names. Then add nginx to `production.yml` and stop publishing Hatamoto's port:

   ```yaml
   services:
     hatamoto:
       ports: !reset []
     nginx:
       image: nginx:1.30.8
       restart: unless-stopped
       depends_on:
         hatamoto:
           condition: service_started
           restart: true
       ports:
         - "80:80"
         - "443:443"
       volumes:
         - ./hatamoto.conf:/etc/nginx/conf.d/hatamoto.conf:ro
         - ./hatamoto.d:/etc/nginx/hatamoto.d:ro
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

   The tag is the version this page is tested with; move to a newer one deliberately. The `hatamoto.d` directory beside the compose files holds the override files of step 3 (it may stay empty).

   The `depends_on` entry restarts nginx whenever Compose recreates `hatamoto` (after an update, for example), so it looks the address up again instead of keeping the old one and answering `502`. Compose does this only when nginx is part of the same command, so always run `up -d` for the whole project (step 5), never `up -d hatamoto` on its own. `restart: true` needs Docker Compose 2.17 or later: check with `docker compose version`.

3. Make nginx pick up renewed certificates. Put a deploy hook in `/etc/letsencrypt/renewal-hooks/deploy/` that runs this in the directory of your compose files:

   ```bash
   docker compose -f docker-compose.yml -f production.yml exec nginx nginx -s reload
   ```

4. nginx connects from its fixed address on the Compose network, so trust only that address: set `HATAMOTO_TRUSTED_PROXIES: 172.30.0.10` under the `hatamoto` service `environment:`. Do not trust the whole network: any other container on it could then forge `X-Forwarded-For`. Pick a subnet that no other network on the host uses. The `ip_range` line makes Docker hand out dynamic addresses only from `172.30.0.128/25`, so no other container is given `172.30.0.10`. Compose applies it only when it creates the network, so if the stack already runs, run `docker compose -f docker-compose.yml -f production.yml down` once first.

   ```yaml
   services:
     hatamoto:
       environment:
         HATAMOTO_TRUSTED_PROXIES: 172.30.0.10
   ```

5. Start it, and run the same command after every change or update:

   ```bash
   docker compose -f docker-compose.yml -f production.yml up -d
   ```

   Leave the service name off. `up -d hatamoto` recreates Hatamoto with a new address but leaves nginx running with the old one, and every request answers `502` (see [Check it worked](#check-it-worked)).

### Without a domain

Create a self-signed test certificate for the server's address on your network, here `192.168.1.20`, on the server:

```bash
sudo mkdir -p /etc/nginx/ssl
sudo openssl req -x509 -newkey rsa:2048 -nodes -days 90 -subj /CN=192.168.1.20 -addext subjectAltName=IP:192.168.1.20 -keyout /etc/nginx/ssl/hatamoto.key -out /etc/nginx/ssl/hatamoto.crt
```

This replaces the file above: skip the certbot step, and save this as `/etc/nginx/conf.d/hatamoto.conf` instead of the domain file, so that nginx loads no `example.com` block and no Let's Encrypt certificate:

```nginx-ip
server {
    listen 80;
    listen [::]:80;
    server_name 192.168.1.20;
    return 301 https://192.168.1.20$request_uri;
}

server {
    listen 443 ssl http2;
    listen [::]:443 ssl http2;
    server_name 192.168.1.20;
    ssl_certificate /etc/nginx/ssl/hatamoto.crt;
    ssl_certificate_key /etc/nginx/ssl/hatamoto.key;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_ciphers ECDHE-ECDSA-AES128-GCM-SHA256:ECDHE-RSA-AES128-GCM-SHA256:ECDHE-ECDSA-AES256-GCM-SHA384:ECDHE-RSA-AES256-GCM-SHA384:ECDHE-ECDSA-CHACHA20-POLY1305:ECDHE-RSA-CHACHA20-POLY1305;
    ssl_prefer_server_ciphers off;

    client_max_body_size 406m;

    proxy_http_version 1.1;
    proxy_set_header Connection "";
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-Host $host;

    location / {
        proxy_pass http://127.0.0.1:8090;
    }

    location = /mcp {
        proxy_pass http://127.0.0.1:8090;
        proxy_buffering off;
        proxy_read_timeout 3600s;
    }

    location ~ /\.(?!well-known(/|$)) {
        return 404;
    }
}
```

Then run `sudo nginx -t && sudo systemctl reload nginx`.

Open `https://192.168.1.20/` and accept the browser's certificate warning on each device. The warning stays because the certificate does not come from a public authority, so use this for testing only.

### Behind Cloudflare

Leave the forwarding lines alone. nginx adds the address it saw (a Cloudflare edge address) to `X-Forwarded-For`, and Cloudflare's `CF-Connecting-IP` header passes through to Hatamoto unchanged, which is what Hatamoto reads. Do not strip or rewrite that header.

Optionally, make nginx's own access log show the visitor. Add a `log_format` in a file in `/etc/nginx/conf.d/` and use it in the main `server` block:

```text
log_format visitor '$http_cf_connecting_ip - $remote_addr [$time_local] "$request" $status $body_bytes_sent';
access_log /var/log/nginx/hatamoto.log visitor;
```

`CF-Connecting-IP` is a request header: unless only Cloudflare can reach this server, a client that connects directly can write any address into this log column. Admit only Cloudflare (firewall or Authenticated Origin Pulls), see [Behind Cloudflare](reverse-proxy-tls.md#behind-cloudflare).

Do not use `real_ip_header` for this: it changes the address nginx puts in `X-Forwarded-For`.

## Check it worked

From any machine:

```bash
curl -sI https://example.com/
```

You see a `200` status line and exactly one `X-Frame-Options: SAMEORIGIN` line, which is what Hatamoto sends on public pages. Two lines, or `DENY`, mean something in your nginx configuration sets the header again.

If nginx as a Compose service answers `502` after Hatamoto was recreated on its own (`docker compose up -d hatamoto`), nginx still sends requests to the old container's address. Run `docker compose -f docker-compose.yml -f production.yml up -d` for the whole project, or restart nginx. To make nginx look the address up again by itself, use Docker's DNS server and a variable upstream: add these two lines to each `server` block of `hatamoto.conf`, and change each `proxy_pass http://hatamoto:8090;` to `proxy_pass http://$hatamoto_upstream;`.

```text
resolver 127.0.0.11 valid=10s;
set $hatamoto_upstream hatamoto:8090;
```

If an upload fails with `413`, it is above `client_max_body_size`: raise it in `/etc/nginx/hatamoto.d/` (step 3), or use the admin block. For the other checks and for `502` and trusted-proxy problems, see [Reverse proxy and TLS](reverse-proxy-tls.md).
