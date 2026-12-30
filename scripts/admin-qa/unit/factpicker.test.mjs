// The Insert fact dialog: two steps, cancel, insert and the empty-field message.
// Run: node --test scripts/admin-qa/unit/factpicker.test.mjs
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
  constructor(tag) { this.tag = tag; this.attrs = {}; this.kids = []; this.on = {}; this.textContent = ""; this.dataset = {}; this._value = null; }
  get value() { if (this._value !== null) return this._value; return this.tag === "select" ? (this.kids.find((k) => "selected" in k.attrs) ?? this.kids[0])?.attrs.value ?? "" : ""; }
  set value(v) { this._value = v; }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k.startsWith("data-")) this.dataset[k.slice(5).replace(/-(\w)/g, (_, c) => c.toUpperCase())] = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  removeAttribute(k) { delete this.attrs[k]; }
  append(...k) { for (const n of k) if (typeof n === "object") n.parent = this; this.kids.push(...k); }
  replaceChildren(...k) { this.kids = []; this.append(...k); }
  addEventListener(t, f) { (this.on[t] ??= []).push(f); }
  fire(t, ev = {}) { for (const f of this.on[t] ?? []) f({ preventDefault() {}, ...ev }); }
  click() { this.fire("click"); }
  focus() { document.activeElement = this; }
  remove() { this.removed = true; }
  showModal() { this.open = true; }
  close() { this.open = false; this.fire("close"); }
  walk(out = []) { for (const k of this.kids) if (typeof k === "object") (out.push(k), k.walk(out)); return out; }
  querySelector(sel) { const id = sel.slice(1); return this.walk().find((n) => n.attrs.id === id) ?? null; }
  text() { return [this.textContent, ...this.kids.map((k) => (typeof k === "object" ? k.text() : String(k)))].join(" "); }
}
const body = new El("body");
const opener = new El("button");
globalThis.document = { body, activeElement: opener, createElement: (t) => new El(t), querySelector: () => null };

const answers = {};
globalThis.fetch = async (url) => {
  const key = Object.keys(answers).find((k) => url.includes(k));
  return key ? { ok: true, json: async () => answers[key] } : { ok: false, status: 404 };
};
const { pickFact } = await import(new URL("factpicker.js", root));
const tick = () => new Promise((r) => setImmediate(r));
const dialog = () => body.kids.at(-1);
const find = (d, pred) => d.walk().find(pred);
const button = (d, label) => find(d, (n) => n.tag === "button" && n.attrs.text === undefined && n.textContent === label);

test("two steps: pick an entry, pick a field, insert", async () => {
  answers["/pick/entities"] = [{ value: "e1", label: "Harbour", hint: "page" }];
  answers["/pick/fact-fields"] = { entry: { id: "e1", label: "Harbour" }, fields: [{ path: "name", label: "Name", type: "string", value: "Harbour" }, { path: "hours.friday", label: "Hours › Friday", type: "string", value: "9-17" }] };
  const p = pickFact({ adminPath: "/admin" });
  await tick();
  const d = dialog();
  assert.ok(d.open);
  assert.match(d.text(), /Step 1 of 2/);
  const next = button(d, "Next");
  assert.equal(next.disabled, true);
  const option = find(d, (n) => n.attrs.role === "option");
  option.click();
  assert.equal(next.disabled, false);
  assert.equal(option.attrs["aria-selected"], "true");
  next.click();
  await tick();
  assert.match(d.text(), /Step 2 of 2/);
  const sel = find(d, (n) => n.tag === "select");
  sel.value = "1";
  sel.fire("change");
  assert.match(d.text(), /Preview: 9-17/);
  d.kids[0].fire("submit");
  assert.deepEqual(await p, { entry: "e1", field: "hours.friday", entryLabel: "Harbour", fieldLabel: "Hours › Friday", preview: "9-17" });
  assert.ok(d.removed);
  assert.equal(document.activeElement, opener);
});

test("cancel resolves null", async () => {
  const p = pickFact({ adminPath: "/admin" });
  await tick();
  button(dialog(), "Cancel").click();
  assert.equal(await p, null);
});

test("an entry with no scalar fields says so and cannot insert", async () => {
  answers["/pick/fact-fields"] = { entry: { id: "e1", label: "Harbour" }, fields: [] };
  const p = pickFact({ adminPath: "/admin", current: { entry: "e1", entryLabel: "Harbour" } });
  await tick();
  const d = dialog();
  assert.match(d.text(), /no fields that can be shown as a fact/);
  assert.equal(button(d, "Insert").disabled, true);
  d.close();
  assert.equal(await p, null);
});
