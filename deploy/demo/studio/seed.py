#!/usr/bin/env python3
"""Helpers for the studio demo seed (seed.sh), python3 standard library only.

  seed.py images OUTDIR CONTENT       write one PNG per CONTENT "media" entry into OUTDIR
  seed.py entry CONTENT MEDIAMAP SCHEMA SLUG
                                      print the --attributes JSON of one class or instructor
  seed.py rooms|products CONTENT      print one bridge body per line (rooms, products) to create
  seed.py rules CONTENT ENTITIES ROOMS
                                      print one bridge body per weekly class; ENTITIES is `entity list` output,
                                      ROOMS is a file of "name<TAB>id" lines
  seed.py body KEY=VALUE...           print a JSON object (KEY:=JSON for a number, bool or list)
  seed.py bridge METHOD PATH [BODY [QUERY-JSON]]
                                      print the envelope the plugin bridge takes
  seed.py reply [FIELD]               stdin is a bridge reply: exit 1 unless the plugin answered 200 with ok;
                                      print FIELD (dotted path) of its body
  seed.py pick TODAY LOW HIGH CLASS TIMETABLE-JSON...
                                      the first scheduled session of CLASS between TODAY+LOW and TODAY+HIGH days:
                                      print "<id> <capacity> <booked> <date> <start>"
  seed.py apply CONTENT MEDIAMAP ENTITIES BASE
                                      through the REST API (the key file is named by STUDIO_KEY_FILE): put the
                                      studio's own text into the kit's pages, keeping every plugin block
  MEDIAMAP is a file of "name<TAB>URL" lines (the uploaded images).

The image generator is copied from the studio site type's seed generator: flat, deterministic
illustrations (a diagonal gradient plus a pattern), invented here, so no third-party licence applies.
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


def cmd_entry(content, mediafile, schema, slug):
    for e in load(content)["entries"][schema]:
        if e["slug"] == slug:
            attrs = dict(e["attributes"])
            attrs.update(excerpt=e["excerpt"], featured_image=e["featured_image"], content=e["content"])
            print(json.dumps(fill(attrs, media_map(mediafile))))
            return
    sys.exit("no %s %s" % (schema, slug))


def cmd_lines(key, content):
    for r in load(content)[key]:
        print(json.dumps(dict(r, id=0)))


def entity_ids(path):
    ids = {}
    with open(path, encoding="utf-8") as f:
        for line in f:
            col = line.rstrip("\n").split("\t")
            if len(col) >= 4:
                ids[col[3]] = col[0]
    return ids


def cmd_rules(content, entfile, roomfile):
    ids = entity_ids(entfile)
    rooms = media_map(roomfile)
    for r in load(content)["rules"]:
        print(json.dumps({"id": 0, "class_id": ids[r["class"]], "instructor_id": ids[r["instructor"]],
                          "room_id": int(rooms[r["room"]]), "weekday": r["weekday"], "start_local": r["start"],
                          "duration_minutes": r["minutes"]}))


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


def cmd_pick(today, lo, hi, cls, *files):
    t = datetime.date.fromisoformat(today)
    lo, hi = t + datetime.timedelta(days=int(lo)), t + datetime.timedelta(days=int(hi))
    found = []
    for fn in files:
        with open(fn, encoding="utf-8") as f:
            d = json.load(f)
        for s in d.get("sessions") or []:
            day = datetime.date.fromisoformat(s["date"])
            if s["class_name"] == cls and s["status"] == "scheduled" and lo <= day <= hi:
                found.append((s["date"], s["start"], s))
    if not found:
        sys.exit(1)
    found.sort(key=lambda x: (x[0], x[1]))
    s = found[0][2]
    print(s["id"], s["capacity"], s["booked"], s["date"], s["start"])


def section_node(sid, typ, content):
    return {"id": "c-" + sid, "t": "container", "p": {"tag": "section", "v1": True},
            "c": [{"id": sid, "t": "component", "p": {"type": typ, "content": content}}]}


def cmd_apply(content, mediafile, entfile, base):
    c = load(content)
    media = media_map(mediafile)
    ids = entity_ids(entfile)
    with open(os.environ["STUDIO_KEY_FILE"], encoding="utf-8") as f:
        key = f.read().strip()
    bad = []
    written = 0

    def call(method, eid, body=None):
        req = urllib.request.Request("%s/api/v1/entities/%s" % (base, eid), method=method,
                                     data=None if body is None else json.dumps(body).encode(),
                                     headers={"X-API-Key": key, "Content-Type": "application/merge-patch+json"})
        return json.load(urllib.request.urlopen(req, timeout=30))

    def rewrite(slug, edit):
        nonlocal written
        eid = ids.get(slug)
        if not eid:
            bad.append("no page " + slug)
            return
        try:
            nodes = call("GET", eid)["attributes"]["page_doc"]["nodes"]
            if not edit(nodes):
                bad.append("%s: nothing to replace" % slug)
                return
            call("PATCH", eid, {"attributes": {"page_doc": {"v": 2, "nodes": nodes}}})
            written += 1
        except Exception as e:  # noqa: BLE001 - reported, then the seed stops
            bad.append("%s: %s" % (slug, e))

    def component(node):
        return (node.get("c") or [{}])[0].get("p", {})

    # The kit made these pages with a placeholder text block in front of its plugin blocks:
    # replace that text block only, so every plugin block stays.
    for slug, text in c["pages"].items():
        def edit(nodes, text=text):
            for n in nodes:
                p = component(n)
                if p.get("type") == "content":
                    p["content"] = {"headline": text["headline"], "body": fill(text["body"], media)}
                    return True
            return False
        rewrite(slug, edit)

    def edit_home(nodes):
        hero = c["home"]["hero"]
        ok = False
        for n in nodes:
            p = component(n)
            if p.get("type") == "intro_offer":
                p["content"]["text"] = c["home"]["intro_offer_text"]
                ok = True
        nodes.insert(0, section_node(hero["id"], hero["type"], fill(hero["content"], media)))
        return ok
    rewrite("home", edit_home)

    if bad:
        print("errors: " + "; ".join(bad))
        sys.exit(1)
    print("%d pages written" % written)


if __name__ == "__main__":
    cmds = {"images": cmd_images, "entry": cmd_entry, "rooms": lambda c: cmd_lines("rooms", c),
            "products": lambda c: cmd_lines("products", c), "rules": cmd_rules, "body": cmd_body,
            "bridge": cmd_bridge, "reply": cmd_reply, "pick": cmd_pick, "apply": cmd_apply}
    if len(sys.argv) < 2 or sys.argv[1] not in cmds:
        sys.exit("usage: seed.py images|entry|rooms|products|rules|body|bridge|reply|pick|apply ... (see the header)")
    cmds[sys.argv[1]](*sys.argv[2:])
