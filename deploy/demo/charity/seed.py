#!/usr/bin/env python3
"""deploy/demo/charity/seed.py - helpers for the charity demo seed (seed.sh). Standard library only.

  seed.py entities CONTENT GROUP     print one line per entry of GROUP: name TAB slug TAB attributes-json
  seed.py apply CONTENT ENTITIES BASE  write the kit's page text through the REST API; the key is read from
                                       the file named by CHARITY_KEY_FILE.
"""
import datetime
import json
import os
import sys
import urllib.request

SCHEMAS = {"causes": "cause", "campaigns": "campaign", "reports": "report", "roles": "role"}


def load(path):
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def cmd_entities(content, group):
    today = datetime.date.today()
    for e in load(content)[group]:
        a = {k: v for k, v in e.items() if k not in ("name", "slug", "days")}
        if "days" in e:
            a["goal_ends_on"] = (today + datetime.timedelta(days=e["days"])).isoformat()
        print("%s\t%s\t%s" % (e["name"], e["slug"], json.dumps(a)))


def entity_ids(path):
    ids = {}
    with open(path, encoding="utf-8") as f:
        for line in f:
            p = line.rstrip("\n").split("\t")
            if len(p) >= 5:
                ids[p[3]] = p[0]
    return ids


def cmd_apply(content, entfile, base):
    c = load(content)
    ids = entity_ids(entfile)
    with open(os.environ["CHARITY_KEY_FILE"], encoding="utf-8") as f:
        key = f.read().strip()

    def call(method, eid, body=None):
        req = urllib.request.Request("%s/api/v1/entities/%s" % (base, eid), method=method,
                                     data=None if body is None else json.dumps(body).encode(),
                                     headers={"X-API-Key": key, "Content-Type": "application/merge-patch+json"})
        return json.load(urllib.request.urlopen(req, timeout=30))

    def comp(node):
        return (node.get("c") or [{}])[0].get("p", {})

    bad, written = [], 0
    pages = dict(c["pages"])
    pages["home"] = c["home"]
    for slug, text in pages.items():
        eid = ids.get(slug)
        if not eid:
            bad.append("no page " + slug)
            continue
        try:
            nodes = call("GET", eid)["attributes"]["page_doc"]["nodes"]
            done = False
            for n in nodes:
                p = comp(n)
                body = (p.get("content") or {}).get("body", "")
                if p.get("type") == "content" and "Replace this text" in body:
                    p["content"] = {"headline": text["headline"], "body": text["body"]}
                    done = True
                elif slug == "home" and p.get("type") == "story_hero":
                    p["content"]["line"] = c["hero"]["line"]
                elif slug == "home" and p.get("type") == "stats":
                    p["content"]["stats"] = c["stats"]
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
    a = sys.argv[1:]
    if len(a) == 3 and a[0] == "entities":
        cmd_entities(a[1], a[2])
    elif len(a) == 4 and a[0] == "apply":
        cmd_apply(a[1], a[2], a[3])
    else:
        sys.exit(__doc__)
