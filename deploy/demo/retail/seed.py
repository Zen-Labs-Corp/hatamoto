#!/usr/bin/env python3
"""Helpers for the retail demo seed (seed.sh), python3 standard library only.

  seed.py images OUTDIR CONTENT      write one PNG per CONTENT "media" entry into OUTDIR
  seed.py plan CONTENT MEDIAMAP      print what to create, one tab-separated line each, oldest first:
                                       E schema slug name attributes-json   an entity to create
                                       T schema slug name category-slug     a category to attach to it
  seed.py stock CONTENT ENTITIES     one JSON body per line for the cart's POST /admin/stock (every variant counted)
  seed.py zones CONTENT              one JSON body per line for POST /admin/zones
  seed.py pickups CONTENT            one JSON body per line for POST /admin/pickups
  seed.py apply CONTENT MEDIAMAP ENTITIES BASE
                                     through the REST API (the key file is named by RETAIL_KEY_FILE):
                                     rewrite the kit's pages (home, about, delivery, ...), leaving the cart,
                                     checkout and order pages to the cart plugin
  MEDIAMAP is a file of "name<TAB>URL" lines (the uploaded images); ENTITIES is `entity list` output.

The image generator is copied from the retail site type's seed generator: flat, deterministic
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


def section_node(sid, typ, content):
    return {"id": "c-" + sid, "t": "container", "p": {"tag": "section", "v1": True},
            "c": [{"id": sid, "t": "component", "p": {"type": typ, "content": content}}]}


def cmd_images(outdir, content):
    media = load(content)["media"]
    for m in media:
        png("%s/%s" % (outdir, m["name"]), m["w"], m["h"], m["colours"], m["style"])
    print("%d images written" % len(media))


def cmd_plan(content, mediafile):
    c = load(content)
    media = media_map(mediafile)
    out = []
    # Oldest first, so the shop lists them the way the content file dates them.
    for p in sorted(c["products"], key=lambda p: -p.get("days_ago", 0)):
        attrs = fill(dict(p["attributes"]), media)
        attrs["featured_image"] = fill(p["featured_image"], media)
        if p.get("description"):
            attrs["description"] = p["description"]
        out.append("\t".join(["E", "product", p["slug"], p["name"], json.dumps(attrs)]))
        out.append("\t".join(["T", "product", p["slug"], p["name"], p["category_slug"]]))
    print("\n".join(out))


def entity_ids(entfile):
    ids = {}
    with open(entfile, encoding="utf-8") as f:
        for line in f:
            col = line.rstrip("\n").split("\t")
            if len(col) >= 4:
                ids[(col[2], col[3])] = col[0]
    return ids


def cmd_stock(content, entfile):
    ids = entity_ids(entfile)
    for p in load(content)["products"]:
        pid = ids.get(("product", p["slug"]))
        if not pid:
            sys.exit("no product " + p["slug"])
        keys = [v["key"] for v in p["attributes"].get("variants") or []] or [""]
        if sorted(keys) != sorted(p["stock"]):
            sys.exit("stock of %s does not match its variants" % p["slug"])
        for k in keys:
            print(json.dumps({"product_id": pid, "variant_key": k, "on_hand": p["stock"][k], "track": True}))


def cmd_zones(content):
    for z in load(content)["zones"]:
        print(json.dumps(z))


def cmd_pickups(content):
    for p in load(content)["pickups"]:
        print(json.dumps(p))


def page_nodes(c, pg, media):
    """The nodes of one page: its sections, as the seed lists them."""
    return [section_node(s["id"], s["type"], fill(s["content"], media)) for s in pg["sections"]]


def home_nodes(c, media):
    """The kit's own home (new in, category tiles, reviews) under the shop's hero, with the visit and collect copy."""
    h = c["home"]
    return [
        section_node("hero-1", "hero", fill(h["hero"], media)),
        section_node("product_grid-2", "product_grid",
                     {"anchor": "new-in", "heading": "New in", "linkLabel": "Shop all", "linkUrl": "/shop"}),
        section_node("category_tiles-3", "category_tiles", {"heading": "Shop by category"}),
        section_node("reviews-4", "reviews", {}),
        section_node("content-5", "content", h["collect"]),
        section_node("contact_info-6", "contact_info", h["visit"]),
    ]


def cmd_apply(content, mediafile, entfile, base):
    c = load(content)
    media = media_map(mediafile)
    ids = entity_ids(entfile)
    with open(os.environ["RETAIL_KEY_FILE"], encoding="utf-8") as f:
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

    # The kit made these pages: fill them, do not create others beside them.
    eid = ids.get(("page", "home"))
    if eid:
        patch(eid, {"attributes": {"page_doc": {"v": 2, "nodes": home_nodes(c, media)}}})
    else:
        bad.append("no page home")
    for pg in c["pages"]:
        eid = ids.get(("page", pg["slug"]))
        if not eid:
            bad.append("no page " + pg["slug"])
            continue
        attrs = {"page_doc": {"v": 2, "nodes": page_nodes(c, pg, media)}}
        if pg.get("description"):
            attrs["description"] = pg["description"]
        patch(eid, {"attributes": attrs})
    if bad:
        print("errors: " + "; ".join(bad))
        sys.exit(1)
    print("%d entities written" % written)


if __name__ == "__main__":
    cmds = {"images": cmd_images, "plan": cmd_plan, "stock": cmd_stock, "zones": cmd_zones,
            "pickups": cmd_pickups, "apply": cmd_apply}
    if len(sys.argv) < 2 or sys.argv[1] not in cmds:
        sys.exit("usage: seed.py images|plan|stock|zones|pickups|apply ... (see the header)")
    cmds[sys.argv[1]](*sys.argv[2:])
