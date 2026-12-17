#!/usr/bin/env python3
"""Helpers for the realty demo seed (seed.sh), python3 standard library only. SEED is site/seed.json, the realty
site-type seed of the themes repository vendored here (site.pin, check-site-sync.sh): the agency's agents, areas
and homes and their photos. CONTENT is content.json: the text of the kit's pages, which is the demo's own.

  seed.py get SEED KEY           print a value (dotted path, e.g. site.name)
  seed.py media SEED             name<TAB>file<TAB>mime per media entry (committed files only, inside site/)
  seed.py paths SEED             the paths that must answer 200 after the seed, "/" first
  seed.py plan SEED MEDIAMAP SCHEMAS ENTITIES
                                 one line per entry of the listed schemas (comma separated, e.g. agent,area):
                                   E schema slug name attributes-json
                                 ENTITIES is `entity list` output (id, status, schema, slug, name per line); an
                                 {{entity:SLUG}} in an entry becomes that entry's id, an unknown one is fatal
  seed.py apply CONTENT SEED MEDIAMAP ENTITIES BASE
                                 through the REST API (the key file is named by REALTY_KEY_FILE): put the demo's
                                 own text into the kit's pages, keeping every plugin block
  seed.py sql SEED               one psql transaction (connection from the PG* environment, or $PSQL): the
                                 publication dates of the entries
  seed.py check CONTENT          the strings a page of CONTENT must show, as path<TAB>text lines
  MEDIAMAP is a file of "name<TAB>URL" lines (the uploaded images).
"""
import json
import os
import re
import subprocess
import sys
import urllib.request
from datetime import datetime, timedelta, timezone

MIMES = {".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp"}
SCHEMAS = ("agent", "area", "listing")
ENTITY_REF = re.compile(r"\{\{entity:([^}]+)\}\}")
ARCHIVED = ("sold", "let")
FORM_TAG = '<p>[form slug="listing-enquiry"]</p>'
MEDIA_REF = re.compile(r"\{\{media:([A-Za-z0-9_.-]+)\}\}")


def die(msg):
    sys.exit("seed.py: " + msg)


def load(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def media_map(path):
    m = {}
    with open(path, encoding="utf-8") as f:
        for line in f:
            if "\t" in line:
                name, url = line.rstrip("\n").split("\t", 1)
                m[name] = url
    return m


def entity_ids(path):
    """slug -> id and (schema, slug) -> id from `entity list` output."""
    ids = {}
    with open(path, encoding="utf-8") as f:
        for line in f:
            col = line.rstrip("\n").split("\t")
            if len(col) >= 4:
                ids[(col[2], col[3])] = col[0]
    return ids


def fill(value, media, ids=None):
    """Replace {{media:NAME}} by the uploaded URL and {{entity:SLUG}} by an entry id; an unknown name is fatal."""
    if isinstance(value, str):
        def one(x):
            if x.group(1) not in media:
                die("no uploaded image named " + x.group(1))
            return media[x.group(1)]

        def ent(x):
            found = [v for (s, slug), v in (ids or {}).items() if slug == x.group(1) and s in SCHEMAS]
            if len(found) != 1:
                die("no single entry with the slug " + x.group(1))
            return found[0]
        return ENTITY_REF.sub(ent, MEDIA_REF.sub(one, value))
    if isinstance(value, list):
        return [fill(v, media, ids) for v in value]
    if isinstance(value, dict):
        return {k: fill(v, media, ids) for k, v in value.items()}
    return value


def entry_attrs(e, media, ids):
    """The attributes of an entry, as the themes seed script builds them."""
    a = dict(e.get("attributes") or {})
    if e.get("content"):
        a["content"] = e["content"]
    for k in ("excerpt", "description", "featured_image"):
        if e.get(k):
            a[k] = e[k]
    return fill(a, media, ids)


def entries(S):
    out = []
    for schema in SCHEMAS:
        out += [(schema, e) for e in S["entries"].get(schema, [])]
    return out


def cmd_get(seed, key):
    v = load(seed)
    for part in key.split("."):
        if not isinstance(v, dict) or part not in v:
            die("no key " + key)
        v = v[part]
    print(v)


def cmd_media(seed):
    S = load(seed)
    base = os.path.dirname(os.path.abspath(seed))
    for m in S.get("media", []):
        if not m.get("file"):
            die("the demo seed takes committed files only (media %s has none)" % m.get("name"))
        path = os.path.normpath(os.path.join(base, m["file"]))
        if not path.startswith(base + os.sep) or not os.path.isfile(path):
            die("media file %s not found inside %s" % (m["file"], base))
        mime = MIMES.get(os.path.splitext(path)[1].lower())
        if not mime:
            die("media file %s is not an image type the seed knows" % m["file"])
        print("%s\t%s\t%s" % (m["name"], path, mime))


def cmd_paths(seed):
    S = load(seed)
    listings = S["entries"]["listing"]
    pick = []
    for want in (("sale", "available"), ("rent", "available"), ("sale", "sold"), ("sale", "under_offer")):
        for e in listings:
            a = e["attributes"]
            if (a["market"], a["status"]) == want:
                pick.append(e["slug"])
                break
    out = ["/", "/property-for-sale", "/property-to-rent", "/sold", "/valuation", "/valuation-thanks", "/sell", "/landlords",
           "/buying-guide", "/renting-guide", "/team", "/areas", "/about", "/contact", "/alerts", "/fees", "/complaints",
           "/privacy", "/cookies"]
    out += ["/property/" + s for s in pick]
    out += ["/team/" + e["slug"] for e in S["entries"]["agent"]]
    out += ["/areas/" + e["slug"] for e in S["entries"]["area"]]
    print("\n".join(dict.fromkeys(out)))


def cmd_plan(seed, mediafile, schemas, entfile):
    S = load(seed)
    media = media_map(mediafile)
    ids = entity_ids(entfile)
    want = schemas.split(",")
    for schema, e in entries(S):
        if schema not in want:
            continue
        a = entry_attrs(e, media, ids)
        # The theme shows the enquiry form on a home's page only when the page names the form, so every home that can
        # still be asked about carries it (a sold or let one takes no enquiry).
        if schema == "listing" and a.get("status") not in ARCHIVED:
            a["content"] = a.get("content", "") + FORM_TAG
        print("\t".join(["E", schema, e["slug"], e["name"], json.dumps(a)]))


def cmd_check(content):
    C = load(content)
    for path, text in C.get("check", {}).items():
        print("%s\t%s" % (path, text))


def section_node(sid, typ, content):
    return {"id": "c-" + sid, "t": "container", "p": {"tag": "section", "v1": True},
            "c": [{"id": sid, "t": "component", "p": {"type": typ, "content": content}}]}


def components(nodes):
    """Every component node of a tree, depth first."""
    for n in nodes:
        if n.get("t") == "component":
            yield n
        yield from components(n.get("c") or [])


def cmd_apply(content, seed, mediafile, entfile, base):
    C = load(content)
    media = media_map(mediafile)
    ids = entity_ids(entfile)
    with open(os.environ["REALTY_KEY_FILE"], encoding="utf-8") as f:
        key = f.read().strip()
    bad = []
    written = 0

    def call(method, eid, body=None):
        req = urllib.request.Request("%s/api/v1/entities/%s" % (base, eid), method=method,
                                     data=None if body is None else json.dumps(body).encode(),
                                     headers={"X-API-Key": key, "Content-Type": "application/merge-patch+json"})
        return json.load(urllib.request.urlopen(req, timeout=30))

    # content.json "pages": page slug -> a list of {"type": TYPE, "set": {...}}. The kit made the pages with a
    # placeholder text block in front of its plugin blocks: the first block of that type takes the new props and
    # every other block stays.
    for slug, patches in C["pages"].items():
        eid = ids.get(("page", slug))
        if not eid:
            bad.append("no page " + slug)
            continue
        try:
            nodes = call("GET", eid)["attributes"]["page_doc"]["nodes"]
            for patch in patches:
                hit = next((c for c in components(nodes) if (c.get("p") or {}).get("type") == patch["type"]), None)
                if hit is None:
                    bad.append("%s: no %s block" % (slug, patch["type"]))
                    continue
                hit["p"].setdefault("content", {}).update(fill(patch["set"], media))
            call("PATCH", eid, {"attributes": {"page_doc": {"v": 2, "nodes": nodes}}})
            written += 1
        except Exception as e:  # noqa: BLE001 - reported, then the seed stops
            bad.append("%s: %s" % (slug, e))
    if bad:
        print("errors: " + "; ".join(bad))
        sys.exit(1)
    print("%d pages written" % written)


def cmd_sql(seed):
    S = load(seed)
    args, q, expect = [], [], []

    def v(x):
        """A psql variable for x: values never become part of the SQL text."""
        args.extend(["-v", "v%d=%s" % (len(args) // 2 + 1, x)])
        return ":'v%d'" % (len(args) // 2)

    now = datetime.now(timezone.utc).replace(hour=9, minute=0, second=0, microsecond=0)
    dated = 0
    for schema, e in entries(S):
        if "days_ago" not in e:
            continue
        at = v((now - timedelta(days=e["days_ago"])).isoformat())
        q.append("with u as (update hatamoto_entities set published_at = %s, created_at = %s where slug = %s "
                 "and schema_id = (select id from hatamoto_entity_schemas where slug = %s) returning 1) "
                 "select 'date ' || count(*) from u;" % (at, at, v(e["slug"]), v(schema)))
        expect.append("date 1")
        dated += 1
    r = subprocess.run([os.environ.get("PSQL", "psql"), "-X", "-1", "-v", "ON_ERROR_STOP=1", "-qtA", *args, "-f", "-"],
                       input="\n".join(q) + "\n", capture_output=True, text=True)
    lines = [ln for ln in r.stdout.splitlines() if ln.strip()]
    if r.returncode or lines != expect:
        die("sql failed: " + (r.stderr.strip() or "got %s, expected %s" % (lines, expect)))
    print("sql: %d entries dated" % dated)


if __name__ == "__main__":
    cmds = {"get": cmd_get, "media": cmd_media, "paths": cmd_paths, "plan": cmd_plan, "apply": cmd_apply,
            "sql": cmd_sql, "check": cmd_check}
    if len(sys.argv) < 2 or sys.argv[1] not in cmds:
        sys.exit("usage: seed.py get|media|paths|plan|apply|sql|check ... (see the header)")
    cmds[sys.argv[1]](*sys.argv[2:])
