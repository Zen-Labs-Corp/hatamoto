---
title: Put Caddy in front
nav_title: Caddy
description: Run Caddy in front of Hatamoto with automatic HTTPS, on the host or as a Docker Compose service.
next: reverse-proxy-tls.md, hardening.md, configuration-reference.md
---

In this guide you put Caddy in front of Hatamoto. Caddy obtains and renews the HTTPS certificate itself and forwards every request to Hatamoto's one port. At the end your site answers on `https://example.com`.

## Before you start

- Hatamoto running and answering on `127.0.0.1:8090`. See [Deploy with systemd](deploy-systemd.md) or [Deploy with Docker](deploy-docker.md).
- Caddy 2 installed, or Docker if Caddy runs in a container.
- A domain, here `example.com` and `www.example.com`, whose DNS points at the server, with ports 80 and 443 open.

## Steps

### Set up Caddy

1. Write the Caddy site file, `/etc/caddy/Caddyfile`. It is the same file as `deploy/proxy/caddy/Caddyfile` in the repository. `reverse_proxy` sets `X-Forwarded-For`, `X-Forwarded-Proto` and `X-Forwarded-Host` by default, which is what Hatamoto reads, and no path rules are needed. The `encode` line compresses everything except `/mcp`, because compressing the stream of the MCP endpoint (the way AI tools talk to your site) delays its messages. This is the whole site:

   ```caddyfile
   www.example.com {
       redir https://example.com{uri} permanent
   }

   example.com {
       @notmcp not path /mcp
       encode @notmcp zstd gzip
       reverse_proxy localhost:8090
   }
   ```

2. Check and load the file:

   ```bash
   caddy validate --config /etc/caddy/Caddyfile
   sudo systemctl reload caddy
   ```

   `caddy validate` may warn that the file is not formatted. The warning is harmless; the file is shown as shipped.

3. Go on with the shared steps in [Reverse proxy and TLS](reverse-proxy-tls.md): security headers, the public address, trusted proxies and production mode.

The repository's own site file, `deploy/caddy/hatamoto.dev.caddy`, adds extras for the project's own host: it serves signed release files and the plugin registry as static files, and answers Go import paths. A self-hosted site needs none of that; if you run your own package registry or release server, see [SDK and registry](../migrate-contribute/sdk-and-registry.md).

### With Docker: Caddy on the host

Install Caddy on the host and use the file above unchanged, with Hatamoto's port published on loopback only (`127.0.0.1:8090:8090`, as in [Deploy with Docker](deploy-docker.md)). Caddy then reaches Hatamoto from the network's bridge gateway, not from loopback, so set `HATAMOTO_TRUSTED_PROXIES` to that gateway as step 4 of [Reverse proxy and TLS](reverse-proxy-tls.md) describes.

### With Docker: Caddy as a Compose service

1. Save the Caddyfile above as `Caddyfile` beside `docker-compose.yml`, and point it at the Hatamoto service instead of `localhost`:

   ```bash
   sed -i 's/localhost:8090/hatamoto:8090/' Caddyfile
   ```

2. Add Caddy to `production.yml` and stop publishing Hatamoto's port, so only Caddy can reach it. Caddy keeps its certificates in the `caddy_data` volume:

   ```yaml
   services:
     hatamoto:
       ports: !reset []
     caddy:
       image: caddy:2.11.9
       restart: unless-stopped
       ports:
         - "80:80"
         - "443:443"
       volumes:
         - ./Caddyfile:/etc/caddy/Caddyfile:ro
         - caddy_data:/data
       networks:
         default:
           ipv4_address: 172.30.0.10
   volumes:
     caddy_data:
   networks:
     default:
       ipam:
         config:
           - subnet: 172.30.0.0/24
             ip_range: 172.30.0.128/25
   ```

   The tag is the version this page is tested with; move to a newer one deliberately.

3. Caddy connects from its fixed address on the Compose network, so trust only that address: set `HATAMOTO_TRUSTED_PROXIES: 172.30.0.10` under the `hatamoto` service `environment:`. Do not trust the whole network: any other container on it could then forge `X-Forwarded-For`. Pick a subnet that no other network on the host uses. The `ip_range` line makes Docker hand out dynamic addresses only from `172.30.0.128/25`, so no other container is given `172.30.0.10`. Compose applies it only when it creates the network, so if the stack already runs, run `docker compose -f docker-compose.yml -f production.yml down` once first.

   ```yaml
   services:
     hatamoto:
       environment:
         HATAMOTO_TRUSTED_PROXIES: 172.30.0.10
   ```

4. Start it:

   ```bash
   docker compose -f docker-compose.yml -f production.yml up -d
   ```

### Without a domain

Let Caddy issue its own test certificate with `tls internal` for the server's address on your network, here `192.168.1.20`. Use this block in place of the two blocks above:

```text
https://192.168.1.20 {
    tls internal
    reverse_proxy localhost:8090
}
```

Open `https://192.168.1.20/` and accept the browser's certificate warning on each device. The warning stays because the certificate comes from Caddy's own authority, not a public one, so use this for testing only.

### Behind Cloudflare

Leave Caddy's `reverse_proxy` defaults alone. Caddy adds the address it saw (a Cloudflare edge address) to `X-Forwarded-For`, and Cloudflare's `CF-Connecting-IP` header passes through to Hatamoto unchanged, which is what Hatamoto reads. Do not strip or rewrite that header.

Optionally, give Caddy the same ranges so that its access log also carries the visitor in `client_ip`: add Cloudflare's addresses under `trusted_proxies` in the Caddy `servers` options. Hatamoto's own log ingest works without that. To feed Caddy's access log into crawler analytics, see [Access-log ingest](../ai-seo/access-log-ingest.md); it needs the path of the JSON log file.

Caddy's log records `Cf-Connecting-Ip` as a request header: unless only Cloudflare can reach this server, a client that connects directly can write any address into this log column. Admit only Cloudflare (firewall or Authenticated Origin Pulls), see [Behind Cloudflare](reverse-proxy-tls.md#behind-cloudflare).

## Check it worked

From any machine:

```bash
curl -sI https://example.com/health
```

The first line is a `200` status. For the other checks and for `502` and trusted-proxy problems, see [Reverse proxy and TLS](reverse-proxy-tls.md).
