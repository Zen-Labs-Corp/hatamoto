// Which kinds show the inspector's Content group: decided from the kind, never from the DOM after a lazy mount.
// Run: node --test scripts/admin-qa/unit/builder-inspcontent.test.mjs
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
  constructor(tag) {
    Object.assign(this, { tag, attrs: {}, kids: [], on: {}, dataset: {}, textContent: "", value: "", checked: false, parent: null, hidden: false, disabled: false });
    this.classList = { toggle() {}, add() {}, contains: () => false };
  }
  get isConnected() { return false; }
  setAttribute(k, v) { this.attrs[k] = String(v); }
  getAttribute(k) { return this.attrs[k] ?? null; }
  removeAttribute(k) { delete this.attrs[k]; }
  append(...k) { for (const x of k) { if (typeof x === "object") x.parent = this; this.kids.push(x); } }
  addEventListener(t, f) { (this.on[t] ??= []).push(f); }
  querySelector(sel) { let hit = null; this.walk((n) => !hit && n !== this && n.match(sel) && (hit = n)); return hit; }
  match(sel) { const m = /^\.([\w-]+)$/.exec(sel); return !!m && (this.attrs.class ?? "").split(" ").includes(m[1]); }
  closest() { return null; }
  focus() {}
  walk(f) { f(this); this.kids.forEach((k) => typeof k === "object" && k.walk(f)); }
}
globalThis.document = { querySelector: () => null, createElement: (t) => new El(t), activeElement: null };
globalThis.window = globalThis;
const { hasContent, createContent } = await import(new URL("builder/inspcontent.js", root));

const kind = (...keys) => ({ props: keys.map((key) => ({ key, type: "string" })) });

test("a heading has a Content group (its text and level)", () => {
  assert.equal(hasContent({ t: "heading" }, kind("text", "level", "tag")), true);
});

test("a button and an image have a Content group", () => {
  assert.equal(hasContent({ t: "button" }, kind("text", "href")), true);
  assert.equal(hasContent({ t: "image" }, kind("src", "alt")), true);
});

test("a theme section and a reusable block have one before their form or panel has loaded", () => {
  assert.equal(hasContent({ t: "component", p: { type: "intro" } }, kind("type", "content")), true);
  assert.equal(hasContent({ t: "ref" }, undefined), true);
});

test("an items kind has one even with no plain prop", () => {
  assert.equal(hasContent({ t: "tabs" }, kind()), true);
});

test("a kind whose props all live under Advanced or are not plain controls has none", () => {
  assert.equal(hasContent({ t: "divider" }, kind("hidden", "tag")), false);
  assert.equal(hasContent({ t: "spacer" }, undefined), false);
});

test("the inspector hides the Content chapter by kind, not by querying the mounted DOM", async () => {
  const { readFile } = await import("node:fs/promises");
  const src = await readFile(new URL("builder/inspector.js", root), "utf8");
  assert.match(src, /c\.hasContent\(node\)/);
  assert.doesNotMatch(src, /contentSlot\.querySelector/);
});

const heading = { kind: "heading", props: [{ key: "text", type: "string", bind: "text" }] };
const bindField = (node, doc) => {
  const api = { kinds: [heading], getDoc: () => ({ ...doc, nodes: [node] }), bindSources: [{ source: "entity.title", group: "Page", label: "Title" }], announce() {} };
  const c = createContent({ api, root: new El("div"), commit: () => true, draw() {}, kindInfo: () => heading, gen: () => 0, pushRich() {}, setFields() {} });
  const field = c.propField(node, heading.props[0]);
  const found = [];
  field.walk((n) => found.push(n));
  return { ctl: found.find((n) => (n.attrs.class ?? "").includes("hm-field__control")), text: found.map((n) => n.textContent).join(" ") };
};

test("a field bound to a component prop stays editable and the chip names the prop", () => {
  const node = { id: "h", t: "heading", p: { text: "Hello" }, b: { text: "prop.title" } };
  const { ctl, text } = bindField(node, { props: [{ key: "title", type: "text", label: "Title" }] });
  assert.ok(ctl);
  assert.equal(ctl.disabled, false);
  assert.match(text, /Prop: Title/);
});

test("a field bound to page data is still disabled", () => {
  const node = { id: "h", t: "heading", p: { text: "Hello" }, b: { text: "entity.title" } };
  const { ctl, text } = bindField(node, {});
  assert.equal(ctl.disabled, true);
  assert.match(text, /entity\.title/);
});
