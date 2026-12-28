---
title: Put a reverse proxy in front
nav_title: Reverse proxy and TLS
description: Serve your site over HTTPS with Caddy, nginx or Apache 2.4 in front of Hatamoto, with the forwarded headers and public address set correctly.
next: hardening.md, email.md, configuration-reference.md
---

In this guide you put a reverse proxy in front of Hatamoto so visitors reach your site over HTTPS. Hatamoto speaks plain HTTP on one port (8090 by default) and does not handle TLS itself. Pick Caddy, nginx or Apache 2.4 below: at the end the proxy holds the certificate, forwards every request to that one port, and Hatamoto knows its public address and which proxy to trust.

- [Caddy](reverse-proxy-caddy.md): gets and renews the certificate itself; the shortest file.
- [nginx](reverse-proxy-nginx.md): certificate from certbot.
- [Apache 2.4](reverse-proxy-apache.md): certificate from certbot.

## Before you start

- Hatamoto running and answering on `127.0.0.1:8090`. See [Deploy with systemd](deploy-systemd.md) or [Deploy with Docker](deploy-docker.md).
- A domain, here `example.com`, whose DNS points at the server, with ports 80 and 443 open.
- One of Caddy, nginx 1.19.4 or later, or Apache 2.4.52 or later installed.

## Steps

> [!NOTE]
> Your admin address is private to your install, for example `/k7qm-x2rf-9tdc`. Print it on the server with `hatamoto admin-url`. This page writes it as `<admin>`.

1. Set up your server with its page: [Caddy](reverse-proxy-caddy.md), [nginx](reverse-proxy-nginx.md) or [Apache 2.4](reverse-proxy-apache.md). Pages, the admin (`<admin>`), `/api/*`, `/media/*`, `/health`, `robots.txt`, sitemaps, `llms.txt`, theme files and site icons all come from the same process, so no path rules are needed. Each file sets `X-Forwarded-For`, `X-Forwarded-Proto` and `X-Forwarded-Host`, which is what Hatamoto reads.

   Request body limits differ. The nginx file on its page limits request bodies to 406 MiB: enough for the largest form upload (25 MB) and, at the defaults `MEDIA_MAX_SIZE_MB` of 100 and `MEDIA_MAX_AV_MB` of 300, for a media upload through MCP, which sends the file as base64 (4/3 of its size). These are the host maximums the owner's limits in Settings > Media stay under. If you raise either, give nginx at least max(max(`MEDIA_MAX_SIZE_MB`, `MEDIA_MAX_AV_MB`) x 4/3, 25) + 5 MB in `/etc/nginx/hatamoto.d/` (see its page). A server set up by the installer with `HATAMOTO_PROXY=nginx` derives the limit from `MEDIA_MAX_SIZE_MB` and `MEDIA_MAX_AV_MB` instead, 406 MiB by default, so a WordPress import fits (see [nginx or Apache instead of Caddy](../getting-started/install-vps.md#nginx-or-apache-instead-of-caddy)). Its page also shows how to raise the limit for the admin, where the largest import archive goes. Caddy and Apache set no proxy body cap, and Hatamoto enforces its own limits (`MEDIA_MAX_SIZE_MB`, `MEDIA_MAX_AV_MB` and the import caps).

   Hatamoto also compresses its own text responses (zstd, or gzip for browsers without zstd) and stores cached pages already compressed. The switch is **Compress responses** in Settings, Performance, on by default. Proxy compression is therefore optional: Caddy's `encode`, nginx's `gzip` and Apache's `mod_deflate` all leave a response that already has a `Content-Encoding` alone, so they do not double-compress. If the switch is off and your public address still answers uncompressed, Hatamoto logs a warning at startup and after a save, and the Performance page shows a notice with the address it checked.

2. Do not repeat Hatamoto's security headers in the proxy. It already sends them (see [Harden an instance](hardening.md)), and a different value set in the proxy replaces Hatamoto's. For example, public pages send `X-Frame-Options: SAMEORIGIN` so the admin preview can show them; a proxy that sets `DENY` breaks that preview. On Apache, look for a global `Header always set X-Frame-Options DENY`, and check `conf-enabled/security.conf` on Debian and Ubuntu, which may set headers for every site.

3. Set the public address in Hatamoto's environment and restart it. It fixes the host used in canonical links, sitemaps, structured data, `llms.txt` and emailed links, because the host the server sees may be an internal address. Password reset and invitation emails are sent only when this or the Site address setting is set, and the page cache needs one of them.

   ```bash
   PUBLIC_BASE_URL=https://example.com
   ```

4. Check which proxies Hatamoto trusts. It believes `X-Forwarded-*` headers only from a trusted address. The default is loopback only, which covers a proxy on the same host that connects to `127.0.0.1` and Hatamoto itself runs on that host. **Docker is different:** a host proxy that reaches a published port (`127.0.0.1:8090:8090`) arrives inside the container from the network's bridge gateway (for example `172.18.0.1`), not from loopback, so Docker deployments must set `HATAMOTO_TRUSTED_PROXIES` to that gateway, or, when the proxy is a Compose service, to the proxy container's fixed address only (the server pages give it one with `ipv4_address`), never the whole Compose network. Trust the gateway only while the port is published on `127.0.0.1`: with `"8090:8090"` (every interface) remote clients arrive from the gateway too and can forge `X-Forwarded-For`. Find the gateway with `docker network inspect <project>_default --format '{{(index .IPAM.Config 0).Gateway}}'`. If your proxy is in another container (for example a proxy service in Docker Compose), on another machine, or a cloud load balancer, you must list its address or range, comma separated; until you do, Hatamoto ignores the forwarded client IP and scheme and logs a one-time warning. Private ranges are not trusted automatically. A non-empty value replaces the default, and an invalid entry stops the boot. What trust changes (client IP, HTTPS, host) is in the [configuration reference](configuration-reference.md).

   ```bash
   HATAMOTO_TRUSTED_PROXIES=10.0.0.0/8,203.0.113.7
   ```

   For Docker with a host proxy, set the bridge gateway in `production.yml` under the `hatamoto` service `environment:`:

   ```yaml
   HATAMOTO_TRUSTED_PROXIES: 172.18.0.1
   ```

5. Only then set `ENVIRONMENT=production`. Hatamoto then sends `Strict-Transport-Security: max-age=31536000; includeSubDomains`, which browsers cache for a year for every subdomain. First make sure no subdomain of your domain is still served over plain HTTP, or it becomes unreachable for anyone who has visited. Do not add a second HSTS header in the proxy. HSTS tells browsers to use only the secure address of your site.

To feed the proxy's access log into crawler analytics, see [Access-log ingest](../ai-seo/access-log-ingest.md); it needs `AGENT_LOG_INGEST`, a secret and, for Caddy, the path of the JSON log file.

## Without a domain

The admin opens only over HTTPS or through `localhost`. Browsers send the request headers it checks (`Sec-Fetch-*`) only there, so over plain HTTP from another device every admin page answers with the site's not-found page. To use the admin from other devices before you have a domain, give the proxy a test certificate for the server's address on your network, here `192.168.1.20`. Each server page shows how: [Caddy](reverse-proxy-caddy.md) issues one itself, while [nginx](reverse-proxy-nginx.md) and [Apache 2.4](reverse-proxy-apache.md) use a self-signed certificate you create.

Open `https://192.168.1.20/` and accept the browser's certificate warning on each device. The warning stays because the certificate does not come from a public authority, so use this for testing only.

## Behind Cloudflare

If Cloudflare proxies your domain and forwards to your proxy on the server, the connection the app sees is Cloudflare, then your proxy. To make the app see the real visitor:

1. Set `HATAMOTO_TRUSTED_CDN=cloudflare` in the app's environment and restart. Keep `HATAMOTO_TRUSTED_PROXIES` pointing at your own proxy (loopback by default). See [Trusted CDN](configuration-reference.md#trusted-cdn).
2. Leave the proxy's forwarding settings from your server page alone. It adds the address it saw (a Cloudflare edge address) to `X-Forwarded-For`, and Cloudflare's `CF-Connecting-IP` header passes through to the app unchanged, which is what the app reads. Do not strip or rewrite that header in the proxy.
3. Only Cloudflare may reach your proxy: use a firewall that admits only Cloudflare's published ranges, or Authenticated Origin Pulls. The preset trusts any Cloudflare address, not just your own account, and a Cloudflare Worker can only present a Cloudflare address as the client. A firewall that admits Cloudflare's ranges still admits other Cloudflare accounts; Authenticated Origin Pulls (zone-level, with your own certificate) restricts traffic to your own zone. Hatamoto believes the header only from a Cloudflare edge address, so a client that connects to the origin directly cannot change the address Hatamoto uses; it can still write any value into the proxy's own access log, and it still reaches the origin.

Optionally, set up the proxy's own access log to show the visitor too; the settings are on each server page. With the preset on, Hatamoto's own log ingest works without that; see [Access-log ingest](../ai-seo/access-log-ingest.md#the-client-ip-caveat).

## Outbound requests

Hatamoto itself makes few outbound requests. The one that runs by default is the daily download of AI-crawler IP ranges used to verify crawler analytics. If your server sits behind an egress firewall, or you want no third-party contact, set `HATAMOTO_AGENT_RANGES=off`. The Cloudflare preset also stops refreshing its address list and keeps the stored or built-in one. Verification then falls back to reverse DNS, which uses your resolver, not HTTP; details in the [configuration reference](configuration-reference.md#crawler-ip-range-refresh).

## Check it worked

From any machine:

```bash
curl -sI https://example.com/health
curl -s https://example.com/ready
```

The first prints a `200` status line and the headers, including Hatamoto's `X-Content-Type-Options: nosniff`; the second prints `ok`. Add `-H "X-API-Key: ..."` to `/ready` to see the JSON detail, `{"database":"connected","status":"ready"}`. `/health` answers as soon as the process is up; `/ready` also checks the database and answers 503 when it cannot reach it. See [health checks](multi-replica-and-health.md).

If you get `502 Bad Gateway`, the proxy cannot reach Hatamoto: check that `curl -s http://127.0.0.1:8090/health` works on the server. If uploads fail with `413`, raise the body limit as on your server's page (nginx is the only one of the three that sets a cap: 406 MiB in the file on its page, derived from `MEDIA_MAX_SIZE_MB` and `MEDIA_MAX_AV_MB` on an installer-made server). If the login lockout or analytics show the proxy's address for every visitor, Hatamoto does not trust the proxy: add its address as in step 4.
