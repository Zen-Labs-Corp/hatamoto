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
  MEDIAMAP is a file of "name<TAB>URL" lines (the uploaded images).
"""
import html
import json
import os
import re
import sys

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


if __name__ == "__main__":
    cmds = {"get": cmd_get, "paths": cmd_paths, "media": cmd_media, "plan": cmd_plan, "check": cmd_check}
    if len(sys.argv) < 2 or sys.argv[1] not in cmds:
        sys.exit("usage: seed.py get|paths|media|plan|check ... (see the header)")
    cmds[sys.argv[1]](*sys.argv[2:])
