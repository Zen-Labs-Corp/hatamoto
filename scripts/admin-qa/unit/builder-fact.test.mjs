// The Fact inspector branch: the Pick button sets entry and field in one command and the preview line is built from label and value.
// Run: node --test scripts/admin-qa/unit/builder-fact.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";

const root = new URL("../../../backend/web/admin/js/", import.meta.url).href;
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s === "@hm/factpicker") return { url: "data:text/javascript,export const pickFact=(o)=>Promise.resolve(globalThis.__picked)", shortCircuit: true };
      if (s.startsWith("@hm/")) return { url: ${JSON.stringify(root)} + s.slice(4) + ".js", shortCircuit: true };
      return next(s, c);
    }`),
);

class El {
  constructor(tag) {
    Object.assign(this, { tag, attrs: {}, kids: [], on: {}, dataset: {}, textContent: "", value: "", checked: false, parent: null, hidden: false });
    this.classList = { toggle() {}, add() {}, contains: () => false };
  }
  get isConnected() { return false; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  removeAttribute(k) { delete this.attrs[k]; }
  append(...k) { for (const x of k) { if (typeof x === "object") x.parent = this; this.kids.push(x); } }
  addEventListener(t, f) { (this.on[t] ??= []).push(f); }
  fire(t) { for (const f of this.on[t] ?? []) f({ target: this }); }
  querySelector(sel) { let hit = null; this.walk((n) => !hit && n !== this && n.match(sel) && (hit = n)); return hit; }
  match(sel) { const m = /^\.([\w-]+)$|^select$|^\[data-prop="(\w+)"\]$/.exec(sel); return !m ? false : m[1] ? (this.attrs.class ?? "").split(" ").includes(m[1]) : m[2] ? this.dataset.prop === m[2] : this.tag === "select"; }
  closest() { return null; }
  focus() {}
  walk(f) { f(this); this.kids.forEach((k) => typeof k === "object" && k.walk(f)); }
}
globalThis.document = { querySelector: () => null, createElement: (t) => new El(t), activeElement: null };
globalThis.window = globalThis;

const { createContent, factPreview } = await import(new URL("builder/inspcontent.js", root));

const P = (key, extra = {}) => ({ key, type: "string", ...extra });
const kinds = [{ kind: "fact", props: [P("entry"), P("field"), P("label"), P("format")] }];
const find = (el, pred) => { let hit = null; el.walk((n) => !hit && pred(n) && (hit = n)); return hit; };
const text = (el) => { const out = []; el.walk((n) => n.textContent && out.push(n.textContent)); return out; };
const tick = () => new Promise((r) => setTimeout(r, 30));
const setup = (node) => {
  const commits = [];
  const api = { kinds, getDoc: () => ({ nodes: [node] }), bindSources: [], announce() {}, options: {} };
  const c = createContent({ api, root: new El("div"), commit: (ops, opts) => (commits.push({ ops, opts }), true), draw() {}, kindInfo: (t) => kinds.find((k) => k.kind === t), gen: () => 0, pushRich() {}, setFields() {} });
  return { c, commits };
};
globalThis.fetch = () => Promise.resolve({ ok: true, json: () => Promise.resolve({ entry: { label: "Pricing" }, fields: [{ path: "price", label: "Price", value: "12" }] }) });

test("factPreview joins the field label and its stored value; an unknown path is empty", () => {
  const data = { fields: [{ path: "price", label: "Price", value: "12" }] };
  assert.equal(factPreview(data, "price"), "Preview: Price: 12");
  assert.equal(factPreview(data, "nope"), "");
});

test("Pick sets entry and field in one commit, from a keyboard-reachable button with a name", async () => {
  const node = { id: "f", t: "fact", p: {} };
  const { c, commits } = setup(node);
  const field = c.propField(node, kinds[0].props[0]);
  const pathRow = c.propField(node, kinds[0].props[1]);
  assert.ok(text(pathRow).includes("Not set"));
  const btn = find(field, (n) => n.tag === "button");
  assert.equal(btn.attrs["aria-label"], "Pick an entry and field");
  globalThis.__picked = { entry: "0b1c2d3e-0000-4000-8000-000000000001", field: "price", entryLabel: "Pricing", fieldLabel: "Price", preview: "12" };
  btn.fire("click");
  for (let i = 0; i < 50 && !commits.length; i++) await tick();
  assert.equal(commits.length, 1);
  assert.deepEqual(commits[0].ops, [
    { op: "setProp", id: "f", key: "entry", value: "0b1c2d3e-0000-4000-8000-000000000001" },
    { op: "setProp", id: "f", key: "field", value: "price" },
  ]);
  assert.ok(text(field).includes("Entry: Pricing"));
  assert.ok(text(pathRow).includes("price"), "the Field row is redrawn after Pick");
  assert.ok(!text(pathRow).includes("Not set"));
  assert.ok(text(field).includes("Preview: Price: 12"));
});

test("a cancelled picker commits nothing; the field prop shows the path read-only", async () => {
  const node = { id: "f", t: "fact", p: { entry: "e", field: "price" } };
  const { c, commits } = setup(node);
  const field = c.propField(node, kinds[0].props[0]);
  globalThis.__picked = null;
  find(field, (n) => n.tag === "button").fire("click");
  await tick();
  assert.equal(commits.length, 0);
  const path = c.propField(node, kinds[0].props[1]);
  assert.ok(text(path).includes("price"));
  assert.equal(find(path, (n) => n.tag === "input" || n.tag === "button"), null);
});
