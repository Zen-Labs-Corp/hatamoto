// The Components tab body: empty state, filter, click inserts.
// Run: node --test scripts/admin-qa/unit/builder-componentstab.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";

const root = new URL("../../../backend/web/admin/js/", import.meta.url).href;
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s.startsWith("@hm/")) return { url: ${JSON.stringify(root)} + s.slice(4) + ".js", shortCircuit: true };
      return next(s, c);
    }`),
);

class El {
  constructor(tag) { this.tag = tag; this.attrs = {}; this.kids = []; this.on = {}; this.textContent = ""; this.hidden = false; this.value = ""; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k]; }
  append(...k) { this.kids.push(...k); }
  replaceChildren(...k) { this.kids = k; }
  addEventListener(t, f) { (this.on[t] ??= []).push(f); }
  fire(t, e = {}) { for (const f of this.on[t] ?? []) f(e); }
  walk(out = []) { for (const k of this.kids) if (typeof k === "object") (out.push(k), k.walk(out)); return out; }
  text() { return [this.textContent, ...this.kids.map((k) => (typeof k === "object" ? k.text() : k))].join(" "); }
}
globalThis.document = { createElement: (t) => new El(t) };
const { mountComponents, filterComponents } = await import(new URL("builder/componentstab.js", root));

const ITEMS = [{ key: "blk:1", name: "Footer CTA", hint: "" }, { key: "blk:2", name: "Hero", hint: "" }];
const mount = (items, extra = {}) => {
  const host = new El("div");
  const said = [];
  const picked = [];
  const ui = mountComponents(host, { items: () => items, onInsert: (i, o) => picked.push([i.key, o.keyboard]), announce: (m) => said.push(m), ...extra });
  return { host, ui, said, picked, search: host.walk().find((e) => e.tag === "input"), buttons: () => host.walk().filter((e) => e.tag === "button") };
};

test("filterComponents matches the name, blank shows all", () => {
  assert.equal(filterComponents(ITEMS, "  ").length, 2);
  assert.deepEqual(filterComponents(ITEMS, "her").map((i) => i.name), ["Hero"]);
});

test("no components: the empty state says how to make one", () => {
  const { host, buttons } = mount([]);
  assert.equal(buttons().length, 0);
  assert.match(host.text(), /No components yet/);
  assert.match(host.text(), /Make component/);
});

test("typing filters the list, announces the count and says when nothing matches", () => {
  const { host, search, buttons, said } = mount(ITEMS);
  assert.equal(buttons().length, 2);
  search.value = "foo";
  search.fire("input");
  assert.equal(buttons().length, 1);
  assert.deepEqual(said, ["1 match"]);
  search.value = "zzz";
  search.fire("input");
  assert.match(host.text(), /Nothing matches\./);
});

test("a click inserts that component; detail 0 is the keyboard", () => {
  const { buttons, picked } = mount(ITEMS);
  buttons()[1].fire("click", { detail: 1 });
  buttons()[0].fire("click", { detail: 0 });
  assert.deepEqual(picked, [["blk:2", false], ["blk:1", true]]);
});

test("repaint follows the items", () => {
  const items = [];
  const { ui, buttons } = mount(items);
  items.push(ITEMS[0]);
  ui.repaint();
  assert.equal(buttons().length, 1);
});
