---
title: Access-log ingest
nav_title: Access-log ingest
description: Every setting, field, limit and answer of the optional feed that adds AI crawler fetches of your images and files from a web server or CDN log (Caddy, nginx or Apache).
---

This page lists the optional way to see AI crawlers fetching your images and documents: Hatamoto reads a Caddy, nginx or Apache access log or receives Cloudflare Logpush batches. It is for the developer or administrator who sets it up; for the reports it feeds, see [See AI crawler visits](see-ai-crawler-visits.md).

## Overview

Media files are not page requests, and the server does not record `/media/*` as crawler hits (see [Crawler analytics](crawler-analytics.md#what-is-captured)). The only way to see crawlers fetching media is a web server or CDN access log. Nothing is enabled by default: with the flag unset, the endpoint does not exist (it answers `404`) and no file is read.

| Way in | Needs | Reads |
|---|---|---|
| HTTP endpoint `POST /api/v1/public/agent-logs` | `AGENT_LOG_INGEST=true` and a secret | NDJSON batches from Cloudflare Logpush or any sender |
| File tailer | `AGENT_LOG_INGEST=true` and a file path | A local access log: Caddy JSON, nginx or Apache `combined`, or the JSON format below |

## Settings

| Variable | Default | Meaning |
|---|---|---|
| `AGENT_LOG_INGEST` | `false` | Set to `true` to turn log ingest on. Any value Go reads as a boolean works (`true`, `1`, `t`). |
| `AGENT_LOG_INGEST_SECRET` | empty | Secret for `POST /api/v1/public/agent-logs`, sent in the header `X-Agent-Log-Secret`. It is never derived from another secret. |
| `AGENT_LOG_PATH` | empty | Optional. With the flag on, Hatamoto tails this access log, read-only. The file does not have to exist at start. |
| `AGENT_LOG_FORMAT` | `auto` (`caddy` when only `AGENT_LOG_CADDY_PATH` is set) | Line format of the tailed log. `auto` detects each line. `caddy` is Caddy JSON (and Logpush lines, as before). `combined` is the nginx and Apache combined format. `json` is the JSON format in the nginx and Apache sections below. Any other value stops the start with `AGENT_LOG_FORMAT: "<v>" is not a known format (auto, caddy, combined, json)`. |
| `AGENT_LOG_CADDY_PATH` | empty | Older name for `AGENT_LOG_PATH`; its format defaults to `caddy`. When both are set, `AGENT_LOG_PATH` is used and a startup warning is logged. |

How these combine:

- The HTTP endpoint is mounted only when the flag is on **and** the secret is not empty. A flag with no secret logs a startup warning (`AGENT_LOG_INGEST is on but AGENT_LOG_INGEST_SECRET is empty: agent-logs endpoint disabled`) and leaves the route unmounted.
- The file tailer needs the flag and a path (`AGENT_LOG_PATH` or the older `AGENT_LOG_CADDY_PATH`), and does not use the secret. It reads a local file, so there is nothing to authenticate.

See the [configuration reference](../operate/configuration-reference.md) for the full variable list.

## What a log may contribute

To avoid counting a request twice, a log contributes very little. Only requests whose path starts with `/media/` are stored, at any status, with `source = 'log'`. Media is the one surface no other capture path sees. Every other line is skipped and counted as `skipped`, including 5xx answers on pages, because the server already records pages, sitemaps, `llms.txt` and `robots.txt`, failures included.

Other rules applied to every line:

- Query strings and fragments are removed from the path, and the logged status is stored as it is.
- A line with a user agent that is not in the agent registry is skipped, like everywhere else in analytics.
- A line whose timestamp is more than 7 days old, or more than 5 minutes in the future, is skipped. This keeps a wrong clock from polluting the data.
- A line with no user agent, no path, or a status outside 100 to 599 is skipped.
- A line whose timestamp is missing or cannot be read is skipped (combined lines and the nginx/Apache JSON format).

The stored hit then goes through the same verification and retention as any other. See [Crawler analytics](crawler-analytics.md#verification).

## The HTTP endpoint

`POST /api/v1/public/agent-logs` takes NDJSON: one JSON record per line. Blank lines are ignored. The shape is detected per line, so a body can mix them: Logpush, Caddy JSON, or the JSON format of the nginx and Apache sections below. The endpoint takes JSON only, so `combined` lines are counted as `skipped`.

| Source | Fields read |
|---|---|
| Cloudflare Logpush, dataset `http_requests` | `ClientIP`, `ClientRequestURI`, `ClientRequestMethod`, `ClientRequestUserAgent`, `EdgeResponseStatus`, `EdgeResponseBytes`, `EdgeStartTimestamp` |
| Caddy JSON | `ts`, `status`, `size`, `duration` (seconds), `request.client_ip` or `request.remote_ip`, `request.method`, `request.uri`, `request.headers["User-Agent"]` |
| nginx / Apache JSON | `ts`, `remote_addr`, `cf_connecting_ip`, `method`, `uri`, `status`, `bytes`, `user_agent` |

Caddy's `ts` may be float seconds (the default) or a string, either RFC 3339 or numeric, when you have customised `time_format`. A request with `Content-Encoding: gzip` is accepted, which is the Logpush default.

### Limits

| Limit | Value |
|---|---|
| One line | 1 MiB |
| One body, after decompression | 8 MiB |
| Lines per request | 1000 |
| Rate | 2 requests per second per IP, with a burst of 10 |

The size limits are all or nothing on purpose, so that a sender notices instead of silently losing the tail of a batch.

### Answers

| Answer | When |
|---|---|
| `202` with `{"accepted": n, "skipped": m, "dropped": d}` | The body was read. `dropped` counts kept hits that the writer's queue refused. |
| `401 unauthorized` | The secret is wrong or missing. |
| `400 invalid gzip body` or `400 invalid body` | The body is not valid gzip or cannot be read. |
| `413 too many lines` or `413 payload too large` | A line, the body or the line count is over its limit. Nothing is recorded. |
| `503 writer queue full` with `Retry-After: 30` | The queue refused every kept hit, so the sender should retry the whole batch. |
| `404` | Ingest is off, or on without a secret. |

An example with one Caddy line. Use a current timestamp when you try it, because anything older than 7 days is skipped.

```bash
printf '%s\n' '{"ts":1768400000.1,"status":200,"size":48211,"duration":0.004,"request":{"client_ip":"203.0.113.9","method":"GET","uri":"/media/2026/logo.png","headers":{"User-Agent":["GPTBot/1.1"]}}}' \
  | gzip \
  | curl -s -X POST https://example.com/api/v1/public/agent-logs \
      -H "X-Agent-Log-Secret: $AGENT_LOG_INGEST_SECRET" \
      -H 'Content-Encoding: gzip' \
      --data-binary @-
```

## Tailing a Caddy log

Hatamoto never edits or reloads your Caddy configuration. Add a JSON access log to the site block yourself, for example:

```text
example.com {
    log {
        output file /var/log/caddy/example.access.log
        format json
    }
    reverse_proxy 127.0.0.1:8090
}
```

Then set the variables for the Hatamoto process and make sure its user can read the file:

```bash
AGENT_LOG_INGEST=true
AGENT_LOG_PATH=/var/log/caddy/example.access.log
```

`AGENT_LOG_CADDY_PATH` still works as the older name. Older Hatamoto versions read only `AGENT_LOG_CADDY_PATH`, so for Caddy the rollback-safe setup is to keep only `AGENT_LOG_CADDY_PATH` (with the Caddy format). Setting both variables works, but Hatamoto logs a warning on every start.

The tailer starts at the end of the file, polls every second, and follows rotation by rename or truncation. It keeps no offset, so lines written while Hatamoto is down are not read. Add the secret too if you also want the HTTP endpoint. See [Reverse proxy and TLS](../operate/reverse-proxy-tls.md) for a complete Caddy setup.

## Tailing an nginx log

nginx writes the `combined` format by default, so a plain `access_log /var/log/nginx/access.log;` already works. Formats that only append fields to `combined`, such as the common `main` format with `$http_x_forwarded_for` at the end, work too.

If you prefer JSON, add this format and log to it:

```nginx
log_format hatamoto_json escape=json '{"ts":"$time_iso8601","remote_addr":"$remote_addr","cf_connecting_ip":"$http_cf_connecting_ip","method":"$request_method","uri":"$request_uri","status":$status,"bytes":$body_bytes_sent,"user_agent":"$http_user_agent"}';
access_log /var/log/nginx/hatamoto.access.json hatamoto_json;
```

`CF-Connecting-IP` is a request header: unless only Cloudflare can reach this server, a client that connects directly can write any address into this log column. Admit only Cloudflare (firewall or Authenticated Origin Pulls), see [Behind Cloudflare](../operate/reverse-proxy-tls.md#behind-cloudflare).

This adds a second `access_log` that writes to its own file, so it does not duplicate lines in `access.log`. Do not point both `access_log` directives at the same file, or every request is written twice and counted as two hits.

Then set the variables for the Hatamoto process, pointing at the JSON file written above:

```bash
AGENT_LOG_INGEST=true
AGENT_LOG_PATH=/var/log/nginx/hatamoto.access.json
AGENT_LOG_FORMAT=json
```

The user that runs Hatamoto needs read access to the file. On Debian and Ubuntu, the `adm` group can read nginx logs. The tailer starts at the end of the file, polls every second, and follows rotation by rename or truncation, so a logrotate rename is handled. It keeps no offset, so lines written while Hatamoto is down are not read.

## Tailing an Apache log

On Debian and Ubuntu the default virtual host writes the `combined` format, which Hatamoto reads:

```apache
CustomLog ${APACHE_LOG_DIR}/access.log combined
```

To log the real client address behind Cloudflare, enable `mod_remoteip` (`RemoteIPHeader CF-Connecting-IP` plus `RemoteIPTrustedProxy` for the edge ranges; `RemoteIPTrustedProxy` must list only Cloudflare's ranges, otherwise any client can set the address). When the connecting address is a trusted proxy, `mod_remoteip` replaces the client address Apache logs in both `%h` and `%a` (tested with Apache 2.4 and `HostnameLookups Off`, the default), so the stock `combined` format above already logs the visitor. When the connecting address is not trusted, the header is ignored and both show the connecting address.

Two cautions. First, the `common` format has no user agent, so its lines are skipped. Second, the `vhost_combined` format (the `other_vhosts_access.log` file on Debian and Ubuntu) is read too:

```apache
LogFormat "%v:%p %h %l %u %t \"%r\" %>s %O \"%{Referer}i\" \"%{User-Agent}i\"" vhost_combined
```

Hatamoto ignores the leading `%v:%p` (virtual host and port), so every site that writes to that file adds its `/media/` hits. Point `AGENT_LOG_PATH` at a file only the Hatamoto site writes.

When the tailer has read 500 lines since it opened the file and none of them is in a format `AGENT_LOG_FORMAT` accepts (for example the Apache `common` format, or `caddy` set for an nginx log), it logs one warning: `agent log tail: /var/log/apache2/access.log: 500 lines read, 500 skipped (no supported format); see access-log ingest docs`. Lines that are read correctly but are not `/media/` requests do not count, so a normal log never triggers it. The count starts again when the file is rotated, replaced or truncated.

For JSON, define this format and log to it. It uses `%B` for the size (not `%b`, which writes `-`) and `%a` for the client address:

```apache
LogFormat "{\"ts\":\"%{%Y-%m-%dT%H:%M:%S%z}t\",\"remote_addr\":\"%a\",\"cf_connecting_ip\":\"%{CF-Connecting-IP}i\",\"method\":\"%m\",\"uri\":\"%U%q\",\"status\":%>s,\"bytes\":%B,\"user_agent\":\"%{User-agent}i\"}" hatamoto_json
CustomLog ${APACHE_LOG_DIR}/hatamoto.access.json hatamoto_json
```

`CF-Connecting-IP` is a request header: unless only Cloudflare can reach this server, a client that connects directly can write any address into this log column. Admit only Cloudflare (firewall or Authenticated Origin Pulls), see [Behind Cloudflare](../operate/reverse-proxy-tls.md#behind-cloudflare).

Apache writes a control byte in a header, and any non-ASCII byte in the path (`%U` is the decoded path), as `\xhh`, which is not valid JSON. That one line cannot be read and is skipped, so a media path with non-ASCII characters is lost in this format. Use the `combined` format if you need those paths: `%r` keeps the raw encoded request line. Set `AGENT_LOG_INGEST=true` and `AGENT_LOG_PATH` to the file, as in the nginx section, and make sure the Hatamoto user can read it.

## Cloudflare Logpush

Create an HTTP destination job for the zone's `http_requests` dataset and select at least the seven fields in the table above. Three settings must match the endpoint:

- `max_upload_records=1000`. This equals the per-request line cap. Logpush's default of 100,000 records would produce batches that the endpoint rejects with `413` on every retry.
- The secret goes in the destination URL as a header parameter, which Logpush sends as a request header, as in the example below.
- gzip stays on, which is the default for HTTP destinations.

```text
https://example.com/api/v1/public/agent-logs?header_X-Agent-Log-Secret=<secret>
```

## The client IP caveat

Verification trusts the IP stored with a hit. The server takes the rightmost untrusted `X-Forwarded-For` entry. If Cloudflare or another CDN sits in front of the site, that entry is the CDN's address, and real crawlers would look `spoofed`. Two things fix it:

- **For the hits the server records itself**, set `HATAMOTO_TRUSTED_CDN=cloudflare` (see [Trusted CDN](../operate/configuration-reference.md#trusted-cdn)).
- **For log feeds**, the log carries its own client address. Logpush's `ClientIP` is the original visitor. A Caddy line's `client_ip` is the visitor only if you have set `trusted_proxies` in Caddy to the CDN's ranges; otherwise it is the CDN's edge address, not the visitor's. With the preset on, Hatamoto checks each Caddy address: when it is a Cloudflare edge address, it uses the logged `Cf-Connecting-Ip` request header instead, provided the header holds a valid non-edge address. If the line has no usable header, the hit is stored with an **empty IP** rather than the edge address, and verifies as `unverifiable`, never `spoofed`. Without the preset, Caddy addresses are taken as logged.
- **For nginx and Apache logs**, a combined line carries `$remote_addr` (nginx) or `%h` (Apache's stock format): the address the web server saw. Behind Cloudflare that is the edge, unless you set up nginx `real_ip` (`set_real_ip_from` plus `real_ip_header CF-Connecting-IP`) or Apache `mod_remoteip` (`RemoteIPHeader CF-Connecting-IP` plus `RemoteIPTrustedProxy`). With `HATAMOTO_TRUSTED_CDN=cloudflare`, an edge address in a combined line is stored as an empty IP: it cannot be verified, and it is never spoofed. The JSON format's `cf_connecting_ip` is used like Caddy's header, only when the logged address is an edge address. That protects analytics, not the raw log: a forged header can still appear in the log file itself.
