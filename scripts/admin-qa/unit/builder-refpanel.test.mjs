// The ref panel's Props group: it reads the component again on every open, and a toggle is named by its prop.
// Run: node --test scripts/admin-qa/unit/builder-refpanel.test.mjs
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
  constructor(tag) { this.tag = tag; this.attrs = {}; this.kids = []; this.textContent = ""; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k]; }
  append(...k) { this.kids.push(...k); }
  replaceChildren(...k) { this.kids = k; }
  addEventListener() {}
  walk(out = []) { for (const k of this.kids) if (typeof k === "object") (out.push(k), k.walk(out)); return out; }
}
globalThis.document = { createElement: (t) => new El(t), querySelector: () => null };
const ID = "11111111-1111-4111-8111-111111111111";
let gets = 0;
let reply = { id: ID, name: "Card", props: [{ key: "title", type: "text", label: "Title", default: "A" }] };
globalThis.fetch = async () => (gets++, { ok: true, json: async () => structuredClone(reply) });
const { refPanel } = await import(new URL("builder/reuse.js", root));

const mount = () =>
  refPanel({ id: "r", t: "ref", p: { block: ID } }, {
    reuse: { blocks: [{ id: ID, name: "Card" }], urls: { blocks: "/b" } },
    getDoc: () => ({ v: 2, nodes: [{ id: "r", t: "ref", p: { block: ID } }] }),
    commit: () => true, select() {}, announce() {}, csrf: () => "t",
  });
const settle = () => new Promise((r) => setTimeout(r, 0));

test("every open reads the component again, so edits made in another tab show", async () => {
  let panel = mount();
  await settle();
  assert.equal(gets, 1);
  reply = { ...reply, props: [{ key: "title", type: "text", label: "Title", default: "B" }, { key: "sub", type: "text", label: "Sub", default: "" }] };
  panel = mount();
  await settle();
  assert.equal(gets, 2);
  const inputs = panel.walk().filter((n) => n.tag === "input");
  assert.equal(inputs.length, 2, "the new prop is editable");
  assert.equal(inputs[0].attrs.value, "B", "the new default");
});

test("Reset has a descriptive name; a toggle's switch names its prop", async () => {
  reply = { id: ID, name: "Card", props: [{ key: "a", type: "toggle", label: "Banner", default: true }, { key: "b", type: "toggle", label: "Badge", default: true }] };
  const panel = mount();
  await settle();
  const all = panel.walk();
  assert.ok(all.some((n) => n.attrs["aria-label"] === "Reset to the component's values"));
  const sw = all.filter((n) => n.attrs.role === "switch").map((n) => n.attrs.id);
  assert.equal(sw.length, 2);
  const names = all.filter((n) => n.tag === "span").map((n) => n.textContent);
  assert.ok(names.includes("Banner: shown") && names.includes("Badge: shown"));
});
