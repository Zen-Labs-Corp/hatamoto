#!/usr/bin/env python3
"""Helpers for the publisher demo seed (seed.sh), python3 standard library only.

  seed.py images OUTDIR CONTENT      write one PNG per CONTENT "media" entry into OUTDIR
  seed.py plan CONTENT MEDIAMAP      print what to create, one tab-separated line each, oldest first:
                                       E schema slug name attributes-json   an entity to create
                                       T schema slug name category-slug     a category to attach to it
                                       B schema slug person-slug            a byline to set on it
  seed.py apply CONTENT MEDIAMAP ENTITIES BASE
                                     through the REST API (the key file is named by PUBLISHER_KEY_FILE):
                                     set the bylines and rewrite the kit's pages (home, about, ...)
  MEDIAMAP is a file of "name<TAB>URL" lines (the uploaded images); ENTITIES is `entity list` output.

The image generator is copied from the publisher site type's seed generator: flat, deterministic
illustrations (a diagonal gradient plus a pattern), invented here, so no third-party licence applies.
"""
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


def cmd_images(outdir, content):
    with open(content, encoding="utf-8") as f:
        media = json.load(f)["media"]
    for m in media:
        png("%s/%s" % (outdir, m["name"]), m["w"], m["h"], m["colours"], m["style"])
    print("%d images written" % len(media))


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


def cmd_plan(content, mediafile):
    c = load(content)
    media = media_map(mediafile)
    out = []

    def line(*cols):
        out.append("\t".join(cols))

    for p in c["people"]:
        attrs = {"job_title": p["job_title"], "short_bio": p["short_bio"], "public": True,
                 "photo": fill(p["photo"], media)}
        line("E", "person", p["slug"], p["name"], json.dumps(attrs))
    # Oldest first, so the archive lists them the way the content file dates them.
    posts = sorted(c["posts"], key=lambda p: -p.get("days_ago", 0))
    for p in posts:
        attrs = dict(p.get("attributes") or {})
        attrs.update(content=p["content"], excerpt=p["excerpt"], featured_image=fill(p["featured_image"], media))
        line("E", "post", p["slug"], p["name"], json.dumps(attrs))
        line("T", "post", p["slug"], p["name"], p["category_slug"])
        if p.get("byline"):
            line("B", "post", p["slug"], p["byline"])
    for e in sorted(c["entries"]["episode"], key=lambda e: -e.get("days_ago", 0)):
        attrs = dict(e.get("attributes") or {})
        attrs.update(content=e["content"], excerpt=e["excerpt"], featured_image=fill(e["featured_image"], media))
        line("E", "episode", e["slug"], e["name"], json.dumps(attrs))
        if e.get("byline"):
            line("B", "episode", e["slug"], e["byline"])
    print("\n".join(out))


def section_node(sid, typ, content):
    return {"id": "c-" + sid, "t": "container", "p": {"tag": "section", "v1": True},
            "c": [{"id": sid, "t": "component", "p": {"type": typ, "content": content}}]}


def cmd_apply(content, mediafile, entfile, base):
    c = load(content)
    media = media_map(mediafile)
    ids = {}
    with open(entfile, encoding="utf-8") as f:
        for line in f:
            col = line.rstrip("\n").split("\t")
            if len(col) >= 4:
                ids[(col[2], col[3])] = col[0]
    with open(os.environ["PUBLISHER_KEY_FILE"], encoding="utf-8") as f:
        key = f.read().strip()
    bad = []
    written = 0

    def patch(eid, body):
        nonlocal written
        req = urllib.request.Request("%s/api/v1/entities/%s" % (base, eid), method="PATCH",
                                     data=json.dumps(body).encode(),
                                     headers={"X-API-Key": key, "Content-Type": "application/merge-patch+json"})
        try:
            urllib.request.urlopen(req, timeout=30).read()
            written += 1
        except Exception as e:  # noqa: BLE001 - reported, then the seed stops
            bad.append("%s: %s" % (eid, e))

    for p in c["posts"]:
        if p.get("byline") and ("post", p["slug"]) in ids and ("person", p["byline"]) in ids:
            patch(ids[("post", p["slug"])], {"byline_person_id": ids[("person", p["byline"])]})
    for e in c["entries"]["episode"]:
        if e.get("byline") and ("episode", e["slug"]) in ids and ("person", e["byline"]) in ids:
            patch(ids[("episode", e["slug"])], {"byline_person_id": ids[("person", e["byline"])]})

    # The kit made these pages: fill them, do not create others beside them.
    for pg in c["pages"]:
        slug = "home" if pg.get("home") else pg["slug"]
        eid = ids.get(("page", slug))
        if not eid:
            bad.append("no page " + slug)
            continue
        if pg.get("home"):
            nodes = [section_node(s["id"], s["type"], fill(s["content"], media)) for s in pg["sections"]]
            nodes.append(section_node("members_signup-9", "members_signup", {}))
        else:
            nodes = [section_node("content-1", "content", {"headline": pg["name"], "body": pg["content"]})]
        patch(eid, {"attributes": {"page_doc": {"v": 2, "nodes": nodes}}})
    if bad:
        print("errors: " + "; ".join(bad))
        sys.exit(1)
    print("%d entities written" % written)

if __name__ == "__main__":
    cmds = {"images": cmd_images, "plan": cmd_plan, "apply": cmd_apply}
    if len(sys.argv) < 2 or sys.argv[1] not in cmds:
        sys.exit("usage: seed.py images|plan|apply ... (see the header)")
    cmds[sys.argv[1]](*sys.argv[2:])
