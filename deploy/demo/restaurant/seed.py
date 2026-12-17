#!/usr/bin/env python3
"""Helpers for the restaurant demo seed (seed.sh), python3 standard library only.

  seed.py images OUTDIR CONTENT       write one PNG per CONTENT "media" entry into OUTDIR
  seed.py entry CONTENT MEDIAMAP GROUP SLUG
                                      print the --attributes JSON of one entry of GROUP (menus, experiences, spaces)
  seed.py lines KIND CONTENT TODAY [MAPFILE]
                                      print one bridge body per line for KIND (areas, tables, services, experiences,
                                      rules, closures, bookings). MAPFILE has "area:NAME<TAB>id" and "service:NAME<TAB>id"
                                      lines; TODAY is the venue's date (YYYY-MM-DD)
  seed.py body KEY=VALUE...           print a JSON object (KEY:=JSON for a number, bool or list)
  seed.py bridge METHOD PATH [BODY [QUERY-JSON]]
                                      print the envelope the plugin bridge takes
  seed.py reply [FIELD]               stdin is a bridge reply: exit 1 unless the plugin answered 200 with ok;
                                      print FIELD (dotted path) of its body
  seed.py settings CONTENT TODAY      print the plugin settings as KEY=VALUE lines
  seed.py apply CONTENT MEDIAMAP ENTITIES BASE
                                      through the REST API (the key file is named by RESTAURANT_KEY_FILE): put the
                                      restaurant's own text into the kit's pages, keeping every plugin block
  MEDIAMAP is a file of "name<TAB>URL" lines (the uploaded images).

The image generator is the studio demo's: flat, deterministic illustrations invented here, so no third-party
licence applies and no image file is committed.
"""
import datetime
import json
import os
import re
import struct
import sys
import urllib.request
import zlib


def hexrgb(h):
    h = h.lstrip("#")
    return tuple(int(h[i:i + 2], 16) for i in (0, 2, 4))


def png(path, w, h, colours, style):
    """A flat, deterministic illustration: a diagonal gradient plus a pattern."""
    a, b = hexrgb(colours[0]), hexrgb(colours[1 % len(colours)])
    c = hexrgb(colours[2 % len(colours)])
    rows = []
    for y in range(h):
        row = bytearray(b"\x00")
        for x in range(w):
            t = (x / w + y / h) / 2
            px = [int(a[i] + (b[i] - a[i]) * t) for i in range(3)]
            on = False
            if style == "stripes":
                on = ((x + y) // max(8, w // 40)) % 2 == 0
            elif style == "dots":
                g = max(16, w // 24)
                on = (x % g - g / 2) ** 2 + (y % g - g / 2) ** 2 < (g / 6) ** 2
            elif style == "arcs":
                r = ((x - w * 0.7) ** 2 + (y - h * 1.1) ** 2) ** 0.5
                on = int(r / max(10, w // 30)) % 2 == 0
            elif style == "grid":
                g = max(20, w // 16)
                on = x % g < 2 or y % g < 2
            if on:
                px = [int(px[i] * 0.78 + c[i] * 0.22) for i in range(3)]
            row += bytes(px)
        rows.append(bytes(row))
    raw = zlib.compress(b"".join(rows), 9)

    def chunk(t, d):
        return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)

    with open(path, "wb") as f:
        f.write(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
                + chunk(b"IDAT", raw) + chunk(b"IEND", b""))


def load(content):
    with open(content, encoding="utf-8") as f:
        return json.load(f)


def media_map(path):
    m = {}
    with open(path, encoding="utf-8") as f:
        for line in f:
            if "\t" in line:
                name, url = line.rstrip("\n").split("\t", 1)
                m[name] = url
    return m


def fill(value, media):
    """Replace every {{media:NAME}} token in a JSON value by the uploaded URL."""
    if isinstance(value, str):
        return re.sub(r"\{\{media:([A-Za-z0-9_.-]+)\}\}", lambda x: media[x.group(1)], value)
    if isinstance(value, list):
        return [fill(v, media) for v in value]
    if isinstance(value, dict):
        return {k: fill(v, media) for k, v in value.items()}
    return value


def cmd_images(outdir, content):
    media = load(content)["media"]
    for m in media:
        png("%s/%s" % (outdir, m["name"]), m["w"], m["h"], m["colours"], m["style"])
    print("%d images written" % len(media))


def cmd_entry(content, mediafile, group, slug):
    for e in load(content)[group]:
        if e["slug"] == slug:
            attrs = dict(e["attributes"])
            attrs.update(excerpt=e["excerpt"], content=e["content"])
            if e.get("featured_image"):
                attrs["featured_image"] = e["featured_image"]
            print(json.dumps(fill(attrs, media_map(mediafile))))
            return
    sys.exit("no %s %s" % (schema, slug))


def entity_ids(path):
    ids = {}
    with open(path, encoding="utf-8") as f:
        for line in f:
            col = line.rstrip("\n").split("\t")
            if len(col) >= 4:
                ids[col[3]] = col[0]
    return ids



def idmap(path):
    m = {}
    with open(path, encoding="utf-8") as f:
        for line in f:
            if "\t" in line:
                k, v = line.rstrip("\n").split("\t", 1)
                m[k] = int(v)
    return m


def open_days(today, weekdays, n):
    """The first n dates after today (ISO weekday numbers 1..7 in weekdays)."""
    t = datetime.date.fromisoformat(today)
    out = []
    d = t
    while len(out) < n:
        d += datetime.timedelta(days=1)
        if d.isoweekday() in weekdays:
            out.append(d.isoformat())
    return out


def cmd_lines(kind, content, today, mapfile=None):
    c = load(content)
    m = idmap(mapfile) if mapfile else {}
    if kind == "areas":
        rows = [dict(a, id=0) for a in c["areas"]]
    elif kind == "tables":
        rows = [{"id": 0, "label": l, "area_id": m["area:" + a], "min_seats": lo, "max_seats": hi, "online": True}
                for a, l, lo, hi in c["tables"]]
    elif kind == "services":
        rows = [dict(sv, id=0) for sv in c["services"]]
    elif kind == "experiences":
        rows = [{"id": 0, "code": e["code"], "name": e["name"], "service_id": m["service:" + e["service"]],
                 "area_id": m["area:" + e["area"]], "weekdays": e["weekdays"], "times": e["times"], "online": e["online"]}
                for e in c["experience_rows"]]
    elif kind == "rules":
        rows = [{"id": 0, "name": r["name"], "priority": r["priority"], "party_min": r["party_min"], "party_max": r["party_max"],
                 "service_id": m["service:" + r["service"]] if r["service"] else None, "weekdays": r["weekdays"],
                 "first_day": None, "last_day": None, "kind": r["kind"], "per_guest_cents": r["per_guest_cents"],
                 "cancel_hours": None, "online": r["online"]} for r in c["rules"]]
    elif kind == "closures":
        day = (datetime.date.fromisoformat(today) + datetime.timedelta(days=c["closure"]["days_ahead"])).isoformat()
        rows = [{"id": 0, "first_day": day, "last_day": day, "service_id": None, "reason": c["closure"]["reason"]}]
    elif kind == "bookings":
        by = {}
        for sv in c["services"]:
            by[sv["name"]] = open_days(today, sv["weekdays"], 4)
        rows = []
        for b in c["bookings"]:
            row = {"kind": "phone", "date": by[b["service"]][b["day"] - 1], "time": b["time"], "service_id": m["service:" + b["service"]],
                   "party": b["party"], "name": b["name"], "email": b.get("email", ""), "phone": b.get("phone", ""),
                   "occasion": b["occasion"], "notes": b["notes"], "staff_note": b.get("staff", "")}
            rows.append(row)
    else:
        sys.exit("unknown kind " + kind)
    for r in rows:
        print(json.dumps(r))


def cmd_settings(content, today):
    s = dict(load(content)["settings"])
    days = s.pop("allergen_checked_on_days_ago")
    s["allergen_checked_on"] = (datetime.date.fromisoformat(today) - datetime.timedelta(days=days)).isoformat()
    for k, v in s.items():
        print("%s=%s" % (k, v))


def cmd_body(*kv):
    out = {}
    for a in kv:
        k, op, v = re.match(r"([^=:]+)(:?=)(.*)$", a, re.S).groups()
        out[k] = json.loads(v) if op == ":=" else v
    print(json.dumps(out))


def cmd_bridge(method, path, body="", query="{}"):
    print(json.dumps({"op": "route", "method": method, "path": path, "query": json.loads(query or "{}"), "body": body}))


def cmd_reply(field=""):
    r = json.load(sys.stdin)
    inner = r.get("body")
    try:
        body = json.loads(inner) if isinstance(inner, str) else inner
    except ValueError:
        body = {}
    if r.get("status") != 200 or not isinstance(body, dict) or body.get("ok") is False:
        print("status %s: %s" % (r.get("status"), inner), file=sys.stderr)
        sys.exit(1)
    for part in filter(None, field.split(".")):
        body = body[int(part)] if isinstance(body, list) else body[part]
    print(body if isinstance(body, str) else json.dumps(body))


def entity_ids(path):
    ids = {}
    with open(path, encoding="utf-8") as f:
        for line in f:
            col = line.rstrip("\n").split("\t")
            if len(col) >= 4:
                ids[col[2] + "/" + col[3]] = col[0]
    return ids


def cmd_apply(content, mediafile, entfile, base):
    c = load(content)
    media = media_map(mediafile)
    ids = entity_ids(entfile)
    with open(os.environ["RESTAURANT_KEY_FILE"], encoding="utf-8") as f:
        key = f.read().strip()
    bad = []
    written = 0

    def call(method, eid, body=None):
        req = urllib.request.Request("%s/api/v1/entities/%s" % (base, eid), method=method,
                                     data=None if body is None else json.dumps(body).encode(),
                                     headers={"X-API-Key": key, "Content-Type": "application/merge-patch+json"})
        return json.load(urllib.request.urlopen(req, timeout=30))

    def component(node):
        return (node.get("c") or [{}])[0].get("p", {})

    # The kit made these pages with a placeholder text block in front of its plugin blocks:
    # replace that text block only, so every plugin block stays.
    pages = dict(c["pages"])
    pages["home"] = c["home"]
    for slug, text in pages.items():
        eid = ids.get("page/" + slug)
        if not eid:
            bad.append("no page " + slug)
            continue
        try:
            nodes = call("GET", eid)["attributes"]["page_doc"]["nodes"]
            done = False
            for n in nodes:
                p = component(n)
                if p.get("type") == "content":
                    p["content"] = {"headline": text["headline"], "body": fill(text["body"], media)}
                    done = True
                    break
            if not done:
                bad.append("%s: nothing to replace" % slug)
                continue
            call("PATCH", eid, {"attributes": {"page_doc": {"v": 2, "nodes": nodes}}})
            written += 1
        except Exception as e:  # noqa: BLE001 - reported, then the seed stops
            bad.append("%s: %s" % (slug, e))
    if bad:
        print("errors: " + "; ".join(bad))
        sys.exit(1)
    print("%d pages written" % written)


if __name__ == "__main__":
    cmds = {"images": cmd_images, "entry": cmd_entry, "lines": cmd_lines, "settings": cmd_settings, "body": cmd_body,
            "bridge": cmd_bridge, "reply": cmd_reply, "apply": cmd_apply}
    if len(sys.argv) < 2 or sys.argv[1] not in cmds:
        sys.exit("usage: seed.py images|entry|lines|settings|body|bridge|reply|apply ... (see the header)")
    cmds[sys.argv[1]](*sys.argv[2:])
