#!/usr/bin/env python3
"""Helpers for the publisher demo seed (seed.sh), python3 standard library only. SEED is site/seed.json, the
publisher site-type seed of the themes repository vendored here (site.pin, check-site-sync.sh); the hook applies it
the way that repository's seed script does, on top of the kit's site.

  seed.py get SEED KEY           print a value (dotted path, e.g. site.name); "#posts" prints a list length
  seed.py paths SEED             the paths that must answer 200 after the seed, "/" first
  seed.py media SEED             name<TAB>file<TAB>mime per media entry (committed files only, inside site/)
  seed.py plan SEED MEDIAMAP     what to create, one tab-separated line each:
                                   C slug name                           a category
                                   E schema slug name attributes-json    an entity to create
                                   T post slug name category-slug        a category to attach to it
  seed.py check SEED             path<TAB>before<TAB>after per gated post (text before / after its cut)
  seed.py credits SEED           the creator (or title) of each credited photo, as /about writes it
  seed.py apply SEED MEDIAMAP ENTITIES BASE
                                 through the REST API (the key file is named by PUBLISHER_KEY_FILE): set the
                                 bylines, merge the seed's pages into the kit's, list the photo credits on About
  seed.py sql SEED               one psql transaction (connection from the PG* environment, or $PSQL): publication
                                 dates, the header button, theme settings and menus, as the themes seed script does
  ENTITIES is `entity list` output (id, status, schema, slug, name per line).
  MEDIAMAP is a file of "name<TAB>URL" lines (the uploaded images).
"""
import html
import json
import os
import re
import subprocess
import sys
import urllib.request
import uuid
from datetime import datetime, timedelta, timezone

POST_PREFIX, EPISODE_PREFIX = "/blog/", "/podcast/"  # core's post pattern; the kit's episode url_pattern
MIMES = {".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp"}
CUT = '<hr class="hm-cut">'


def die(msg):
    sys.exit("seed.py: " + msg)


def slugify(name):
    return re.sub(r"[^a-z0-9]+", "-", name.lower()).strip("-")


def as_bool(v):
    # JSON booleans pass through; the strings "false", "0", "no" and "off" (any case) are false.
    if isinstance(v, str):
        return v.strip().lower() not in ("", "false", "0", "no", "off")
    return bool(v)


def load(seed):
    with open(seed, encoding="utf-8") as f:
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
    """Replace every {{media:NAME}} token in a JSON value by the uploaded URL; an unknown name is fatal."""
    if isinstance(value, str):
        def one(x):
            if x.group(1) not in media:
                die("no uploaded image named " + x.group(1))
            return media[x.group(1)]
        return re.sub(r"\{\{media:([A-Za-z0-9_.-]+)\}\}", one, value)
    if isinstance(value, list):
        return [fill(v, media) for v in value]
    if isinstance(value, dict):
        return {k: fill(v, media) for k, v in value.items()}
    return value


def people(S):
    """The seed's people plus the owner as an ordinary person (the demo owner login stays as it is)."""
    out = []
    for p in S.get("people", []) + [dict(S["owner"], slug=slugify(S["owner"]["name"]))]:
        a = {k: p[k] for k in ("job_title", "short_bio", "bio", "photo") if p.get(k)}
        a["public"] = as_bool(p.get("public", True))
        if "on_team" in p:
            a["on_team"] = as_bool(p["on_team"])
        out.append((p["slug"], p["name"], a))
    return out


def entry_attrs(e, media):
    """The attributes of a post, episode or page, as the themes seed script builds them."""
    a = dict(e.get("attributes") or {})
    if e.get("content"):
        a["content"] = e["content"]
    for k in ("excerpt", "description", "featured_image", "category"):
        if e.get(k):
            a[k] = e[k]
    return fill(a, media)


def entries(S):
    """(schema, entry) for every post and every extra entry, in seed order."""
    out = [("post", e) for e in S.get("posts", [])]
    for schema, items in S.get("entries", {}).items():
        out += [(schema, e) for e in items]
    return out


def cmd_get(seed, key):
    v = load(seed)
    if key.startswith("#"):
        key = key[1:]
        count = True
    else:
        count = False
    for part in key.split("."):
        if not isinstance(v, dict) or part not in v:
            die("no key " + key)
        v = v[part]
    print(len(v) if count else v)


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
    posts = S["posts"]
    paid = [p for p in posts if (p.get("attributes") or {}).get("access", {}).get("level") == "paid"]
    newest = min(posts, key=lambda p: p.get("days_ago", 0))
    out = ["/", "/blog", POST_PREFIX + newest["slug"]]
    if paid:
        out.append(POST_PREFIX + paid[0]["slug"])
    out += ["/subscribe", "/podcast"]
    episodes = S.get("entries", {}).get("episode", [])
    if episodes:
        out.append(EPISODE_PREFIX + episodes[0]["slug"])
    out += ["/authors", "/about", "/start-here", "/recommendations"]
    out += ["/author/" + slug for slug, _, _ in people(S)]
    print("\n".join(dict.fromkeys(out)))


def cmd_plan(seed, mediafile):
    S = load(seed)
    media = media_map(mediafile)
    persons = {slug for slug, _, _ in people(S)}
    cats = {c["slug"] for c in S.get("categories", [])}
    for schema, e in entries(S):
        if e.get("byline") and e["byline"] not in persons:
            die("%s %s: byline %s is not a person of the seed" % (schema, e["slug"], e["byline"]))
        if e.get("category_slug") and e["category_slug"] not in cats:
            die("%s %s: category %s is not in the seed" % (schema, e["slug"], e["category_slug"]))
        if (e.get("attributes") or {}).get("access") and e.get("content", "").count(CUT) != 1:
            die("%s %s is gated and needs exactly one %s" % (schema, e["slug"], CUT))
    out = []

    def line(*cols):
        out.append("\t".join(cols))

    for c in S.get("categories", []):
        line("C", c["slug"], c["name"])
    for slug, name, attrs in people(S):
        line("E", "person", slug, name, json.dumps(fill(attrs, media)))
    for pg in S.get("pages", []):
        attrs = entry_attrs(pg, media)
        line("E", "page", "home" if pg.get("home") else pg["slug"], pg["name"], json.dumps(attrs))
    for schema, e in entries(S):
        line("E", schema, e["slug"], e["name"], json.dumps(entry_attrs(e, media)))
    for e in S.get("posts", []):
        if e.get("category_slug"):
            line("T", "post", e["slug"], e["name"], e["category_slug"])
    print("\n".join(out))


def text_of(fragment):
    return html.unescape(re.sub(r"<[^>]*>", "", fragment)).strip()


def lead_words(text, n=6):
    """The leading run of up to n words made of letters, digits and . , : ; % - (plain ASCII, so it matches the page as is)."""
    words = []
    for w in text.split():
        if not re.fullmatch(r"[A-Za-z0-9.,:;%-]+", w) or len(words) == n:
            break
        words.append(w)
    return " ".join(words)


def cmd_check(seed):
    S = load(seed)
    for schema, e in entries(S):
        if not (e.get("attributes") or {}).get("access"):
            continue
        before, after = e["content"].split(CUT)
        pb = re.findall(r"<p[^>]*>(.*?)</p>", before, re.S)
        pa = re.findall(r"<p[^>]*>(.*?)</p>", after, re.S)
        if not pb or not pa:
            die("%s has no paragraph on one side of its cut" % e["slug"])
        fb, fa = lead_words(text_of(pb[-1])), lead_words(text_of(pa[0]))
        for f in (fb, fa):
            if len(f.split()) < 3:
                die("%s: cannot take a 3 word fragment next to its cut" % e["slug"])
        if any(fa in t for t in (e["name"], e.get("excerpt", ""), text_of(before))):
            die("%s: the text after the cut also appears before it" % e["slug"])
        prefix = EPISODE_PREFIX if schema == "episode" else POST_PREFIX
        print("%s\t%s\t%s" % (prefix + e["slug"], fb, fa))

def section_node(sid, typ, content):
    return {"id": "c-" + sid, "t": "container", "p": {"tag": "section", "v1": True},
            "c": [{"id": sid, "t": "component", "p": {"type": typ, "content": content}}]}


def component_types(nodes):
    """The type of every component in a node tree, depth first."""
    for n in nodes:
        if n.get("t") == "component":
            yield (n.get("p") or {}).get("type")
        yield from component_types(n.get("c") or [])


def has_plugin_block(nodes):
    return any(t != "content" for t in component_types(nodes))


def is_content_node(n):
    kids = n.get("c") or []
    if n.get("t") == "component":
        return (n.get("p") or {}).get("type") == "content"
    return n.get("t") == "container" and len(kids) == 1 and is_content_node(kids[0]) and kids[0].get("t") == "component"


def replace_content(nodes, props):
    """The kit's content nodes become one content section (at the first one's place, else in front); others stay."""
    new = section_node("content-1", "content", props)
    out, placed = [], False
    for n in nodes:
        if not is_content_node(n):
            out.append(n)
        elif not placed:
            out.append(new)
            placed = True
    return out if placed else [new] + out


def credit_rows(path):
    """The rows of the Markdown table of CREDITS.md, each a dict by lower-case column name."""
    rows, cols = [], None
    with open(path, encoding="utf-8") as f:
        for line in f:
            if not line.startswith("|"):
                continue
            cells = [c.strip() for c in line.strip().strip("|").split("|")]
            if cols is None:
                cols = [c.lower() for c in cells]
            elif not set("".join(cells)) <= set("-: "):
                rows.append(dict(zip(cols, cells)))
    return rows


def credits_path(seed):
    return os.path.join(os.path.dirname(os.path.abspath(seed)), "media", "CREDITS.md")


def credits_html(path):
    """A list of the photo credits from the Markdown table of CREDITS.md."""
    rows = credit_rows(path)
    esc = lambda v: html.escape(v, quote=True)  # noqa: E731
    items = []
    for r in rows:
        creator = r.get("creator", "")
        by = "" if creator.lower() == "unknown" else " by " + esc(creator)
        m = re.fullmatch(r"\[([^\]]+)\]\(([^)]+)\)", r.get("licence", ""))
        lic = '<a href="%s">%s</a>' % (esc(m.group(2)), esc(m.group(1))) if m else esc(r.get("licence", ""))
        # CC BY and BY-SA ask for a note when the photo was modified; the Modified column says how.
        mod = " (%s)" % esc(r["modified"]) if r.get("modified") else ""
        items.append('<li>&ldquo;%s&rdquo;%s, %s, <a href="%s">source</a>%s</li>'
                     % (esc(r.get("title", "")), by, lic, esc(r.get("source", "")), mod))
    return ("<h2>Photo credits</h2><p>The photos are free-licensed and are not covered by this site's licence.</p>"
            "<ul>" + "".join(items) + "</ul>")


def cmd_credits(seed):
    """What /about must show for each photo: its creator as plain text (the title when the creator is unknown).
    The page is compared after html.unescape, so the escaping of ' and " by the sanitizer does not matter."""
    for r in credit_rows(credits_path(seed)):
        c = r.get("creator", "")
        print(r.get("title", "") if c.lower() == "unknown" else c)


def cmd_apply(seed, mediafile, entfile, base):
    S = load(seed)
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

    def call(method, eid, body=None):
        nonlocal written
        headers = {"X-API-Key": key}
        if body is not None:
            headers["Content-Type"] = "application/merge-patch+json"
        req = urllib.request.Request("%s/api/v1/entities/%s" % (base, eid), method=method, headers=headers,
                                     data=None if body is None else json.dumps(body).encode())
        try:
            out = json.loads(urllib.request.urlopen(req, timeout=30).read() or b"null")
        except Exception as e:  # noqa: BLE001 - reported, then the seed stops
            bad.append("%s %s: %s" % (method, eid, e))
            return None
        if method == "PATCH":
            written += 1
        return out

    for schema, e in entries(S):
        if e.get("byline"):
            eid, pid = ids.get((schema, e["slug"])), ids.get(("person", e["byline"]))
            if eid and pid:
                call("PATCH", eid, {"byline_person_id": pid})
            else:
                bad.append("no id for %s %s or its byline %s" % (schema, e["slug"], e["byline"]))

    credits = credits_html(credits_path(seed))
    for pg in S.get("pages", []):
        slug = "home" if pg.get("home") else pg["slug"]
        eid = ids.get(("page", slug))
        if not eid:
            bad.append("no page " + slug)
            continue
        cur = call("GET", eid)
        if cur is None:
            continue
        nodes = ((cur.get("attributes") or {}).get("page_doc") or {}).get("nodes") or []
        body = fill(pg.get("content", ""), media) + (credits if slug == "about" else "")
        front = [section_node(s.get("id") or "s%d" % (i + 1), s["type"], fill(s.get("content", {}), media))
                 for i, s in enumerate(pg.get("sections", []))]
        # A page with a plugin block (members_signup, members_pricing, ...) keeps it; any other page is the
        # article the theme renders from the page's own fields.
        nodes = front + replace_content(nodes, {"headline": pg["name"], "body": body}) if has_plugin_block(nodes) else front
        attrs = {"page_doc": {"v": 2, "nodes": nodes}, "content": body}
        if pg.get("description"):
            attrs["description"] = pg["description"]
        call("PATCH", eid, {"name": pg["name"], "attributes": attrs})
    if bad:
        print("errors: " + "; ".join(bad))
        sys.exit(1)
    print("%d entities written" % written)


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

    hb = S["site"].get("header_button")
    if hb:
        if not (hb.get("text") and hb.get("url")):
            die("site.header_button needs text and url")
        q.append("with u as (update hatamoto_site_config set theme_extra = coalesce(theme_extra, '{}'::jsonb) "
                 "|| jsonb_build_object('headerCta', %s::jsonb) returning 1) select 'site ' || count(*) from u;"
                 % v(json.dumps({"text": hb["text"], "url": hb["url"]})))
        expect.append("site 1")

    for theme, values in S.get("theme_settings", {}).items():
        q.append("insert into hatamoto_theme_settings (theme, settings) values (%s, %s::jsonb) "
                 "on conflict (theme) do update set settings = excluded.settings, updated_at = now();"
                 % (v(theme), v(json.dumps(values))))

    def item(loc, it, pos, parent=None):
        iid = str(uuid.uuid4())
        ent, url, sch = "null", "null", "null"
        if "page" in it:
            kind = "entity"
            ent = ("(select e.id from hatamoto_entities e join hatamoto_entity_schemas s on s.id = e.schema_id "
                   "where s.slug = 'page' and e.slug = %s)" % v(it["page"]))
        elif "archive" in it:
            kind, sch = "archive", v(it["archive"])
        elif it.get("url", "").startswith(("http://", "https://")):
            kind, url = "external", v(it["url"])
        else:
            kind, url = "custom", v(it.get("url", ""))
        q.append("insert into hatamoto_menu_items (id, menu_id, parent_id, label, link_type, entity_id, url, schema_slug, "
                 "position) values (%s::uuid, (select id from hatamoto_menus where location = %s), %s::uuid, %s, %s, "
                 "%s, %s, %s, %s::int);" % (v(iid), v(loc), v(parent) if parent else "null", v(it["label"]), v(kind),
                                             ent, url, sch, v(str(pos))))
        n = 1
        for j, ch in enumerate(it.get("children", [])):
            n += item(loc, ch, j, iid)
        return n

    menus = {}
    for loc, items in S.get("menus", {}).items():
        ref = v(loc)
        q.append("insert into hatamoto_menus (name, slug, location) select %s, %s, %s where not exists "
                 "(select 1 from hatamoto_menus where location = %s);" % (v(loc.capitalize()), ref, ref, ref))
        q.append("delete from hatamoto_menu_items where menu_id = (select id from hatamoto_menus where location = %s);" % ref)
        menus[loc] = sum(item(loc, it, i) for i, it in enumerate(items))
        q.append("select 'menu ' || %s || ' ' || count(*) from hatamoto_menu_items where menu_id = "
                 "(select id from hatamoto_menus where location = %s);" % (ref, ref))
        expect.append("menu %s %d" % (loc, menus[loc]))
    q.append("select 'unlinked ' || count(*) from hatamoto_menu_items where link_type = 'entity' and entity_id is null;")
    expect.append("unlinked 0")

    # One psql process and one transaction (-1): the role has few connections, and a failure leaves nothing half done.
    r = subprocess.run([os.environ.get("PSQL", "psql"), "-X", "-1", "-v", "ON_ERROR_STOP=1", "-qtA", *args, "-f", "-"],
                       input="\n".join(q) + "\n", capture_output=True, text=True)
    lines = [ln for ln in r.stdout.splitlines() if ln.strip()]
    if r.returncode or lines != expect:
        die("sql failed: " + (r.stderr.strip() or "got %s, expected %s" % (lines, expect)))
    print("sql: %d dates, header button, theme settings %s, menus %s"
          % (dated, ",".join(S.get("theme_settings", {})) or "none", ", ".join("%s %d" % m for m in menus.items())))


if __name__ == "__main__":
    cmds = {"get": cmd_get, "paths": cmd_paths, "media": cmd_media, "plan": cmd_plan, "check": cmd_check,
            "apply": cmd_apply, "sql": cmd_sql, "credits": cmd_credits}
    if len(sys.argv) < 2 or sys.argv[1] not in cmds:
        sys.exit("usage: seed.py get|paths|media|plan|check|credits|apply|sql ... (see the header)")
    cmds[sys.argv[1]](*sys.argv[2:])
