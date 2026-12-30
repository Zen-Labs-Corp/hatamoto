// Which sections the form inspector shows per type, and the label-to-name ops. Run: node --test scripts/admin-qa/unit/forms-inspector.test.mjs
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
// A just-enough DOM for building the sections: elements keep attributes, children and listeners.
class El {
  constructor(tag) {
    Object.assign(this, { tag, attrs: {}, kids: [], on: {}, dataset: {}, value: "", textContent: "", hidden: false, checked: false });
  }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k.startsWith("data-")) this.dataset[k.slice(5).replace(/-(.)/g, (_, c) => c.toUpperCase())] = String(v); if (k === "hidden") this.hidden = true; }
  getAttribute(k) { return this.attrs[k] ?? null; }
  append(...k) { this.kids.push(...k); }
  addEventListener(t, f) { (this.on[t] ??= []).push(f); }
  walk(f) { f(this); this.kids.forEach((k) => k.walk?.(f)); }
}
globalThis.document = { createElement: (t) => new El(t), querySelector: () => null };

const { createSections, sectionsFor } = await import(new URL("forms/inspsections.js", root));
const { compatible, TYPES } = await import(new URL("forms/types.js", root));
const { labelOps, applyOp, canPrefill, withType } = await import(new URL("forms/ops.js", root));

test("text types have no Choices; choice types do", () => {
  for (const t of ["text", "email", "textarea", "number"]) assert.ok(!sectionsFor({ type: t }).includes("choices"), t);
  for (const t of ["select", "radio", "checkbox"]) assert.ok(sectionsFor({ type: t }).includes("choices"), t);
});

test("layout types have only Content", () => {
  for (const t of ["heading", "paragraph", "divider"]) assert.deepEqual(sectionsFor({ type: t }), ["content"]);
});

test("inputs get rules and advanced; hidden has no rules or layout", () => {
  assert.deepEqual(sectionsFor({ type: "email" }), ["content", "layout", "rules", "advanced", "prefill"]);
  assert.deepEqual(sectionsFor({ type: "hidden" }), ["content", "advanced"]);
  assert.deepEqual(sectionsFor({ type: "consent" }), ["content", "layout", "rules"]);
});

test("prefill goes to input, date, select, radio and single checkbox fields only", () => {
  for (const t of ["text", "phone", "url", "textarea", "number", "date", "select", "radio"]) assert.equal(sectionsFor({ type: t }).at(-1), "prefill", t);
  assert.deepEqual(sectionsFor({ type: "date" }), ["content", "layout", "rules", "prefill"]);
  assert.equal(sectionsFor({ type: "checkbox" }).at(-1), "prefill");
  assert.ok(sectionsFor({ type: "checkbox", options: [] }).includes("prefill"));
  for (const f of [{ type: "checkbox", options: [{ label: "A", value: "a" }] }, { type: "hidden" }, { type: "consent" }, { type: "file" }, { type: "heading" }]) assert.ok(!sectionsFor(f).includes("prefill"), f.type);
});

test("the type switcher offers only the same family", () => {
  assert.deepEqual(compatible("select"), ["select", "radio", "checkbox"]);
  assert.deepEqual(compatible("heading"), ["heading", "paragraph"]);
  assert.ok(compatible("email").every((t) => TYPES[t].family === "input"));
  assert.ok(!compatible("email").includes("select"));
});

test("a label sets the name until the name is pinned", () => {
  const doc = { fields: [{ id: "a", type: "text", label: "Name", name: "name" }, { id: "b", type: "text", label: "X", name: "x" }, { id: "h", type: "heading", label: "", name: "" }] };
  const run = (ops) => ops.reduce((d, op) => applyOp(d, op).doc, doc);
  assert.equal(run(labelOps(doc, "b", "Full name")).fields[1].name, "full_name");
  assert.equal(run(labelOps(doc, "b", "Name")).fields[1].name, "name_2");
  assert.equal(labelOps({ fields: [{ ...doc.fields[1], name_locked: true }] }, "b", "Other").length, 1);
  assert.equal(labelOps(doc, "h", "Hello").length, 1);
});

function build(field) {
  const sent = [];
  const nodes = createSections({ field, fields: [field], commit: (ops) => sent.push(ops) });
  const all = [];
  nodes.forEach((n) => n.walk((e) => all.push(e)));
  return { all, sent };
}

test("the inspector's text sync never targets an object-valued setting", () => {
  // inspector.js draw() copies f[data-fd-key] into every such box while another box is typed in.
  const field = { id: "a", type: "date", label: "When", name: "when", prefill: { param: "date" } };
  const { all } = build(field);
  const marked = all.filter((e) => e.dataset.fdKey !== undefined);
  assert.ok(marked.length > 0);
  for (const e of marked) assert.equal(typeof (field[e.dataset.fdKey] ?? ""), "string", e.dataset.fdKey);
  const box = all.find((e) => e.attrs.id?.endsWith("-prefill"));
  assert.equal(box.value, "date");
});

test("text-like inputs get an Autofill box that commits the token; other types do not", () => {
  const box = (type, extra = {}) => {
    const built = build({ id: "a", type, label: "L", name: "n", ...extra });
    return { ...built, el: built.all.find((e) => e.dataset.fdKey === "autocomplete") };
  };
  for (const t of ["text", "email", "phone", "textarea", "number", "url"]) assert.ok(box(t).el, t);
  for (const t of ["file", "hidden", "checkbox", "consent", "radio", "heading"]) assert.ok(!box(t).el, t);
  const { el, sent } = box("text", { autocomplete: "name" });
  assert.equal(el.value, "name");
  el.value = "  email ";
  el.on.input[0]();
  assert.deepEqual(sent.at(-1)[0], { op: "setField", id: "a", key: "autocomplete", value: "email" });
});

test("canPrefill mirrors the server's allowed set", () => {
  for (const t of ["text", "email", "phone", "number", "date", "url", "textarea", "select", "radio"]) assert.ok(canPrefill({ type: t }), t);
  assert.ok(canPrefill({ type: "checkbox" }));
  for (const f of [{ type: "checkbox", options: [{ label: "A", value: "a" }] }, { type: "hidden" }, { type: "consent" }, { type: "file" }]) assert.ok(!canPrefill(f), f.type);
});

test("adding the first option to a single checkbox drops its prefill in the same step", () => {
  const field = { id: "a", type: "checkbox", label: "Tick", name: "tick", prefill: { param: "tick" } };
  const { all, sent } = build(field);
  all.find((e) => e.tag === "button" && e.textContent === "Add an option").on.click[0]();
  const ops = sent[0];
  const doc = ops.reduce((d, op) => applyOp(d, op).doc, { fields: [field] });
  assert.equal(doc.fields[0].options.length, 1);
  assert.ok(!("prefill" in doc.fields[0]));
});

test("a field that can still prefill keeps it when options change", () => {
  const field = { id: "a", type: "select", label: "Pick", name: "pick", options: [], prefill: { param: "p" } };
  const { all, sent } = build(field);
  all.find((e) => e.tag === "button" && e.textContent === "Add an option").on.click[0]();
  assert.equal(sent[0].length, 1);
});

test("switching the type drops a prefill the new type cannot use", () => {
  const f = { id: "a", type: "select", label: "Pick", name: "pick", options: [{ label: "A", value: "a" }], prefill: { param: "p" } };
  assert.ok(!("prefill" in withType(f, "checkbox")));
  assert.deepEqual(withType(f, "radio").prefill, { param: "p" });
  assert.ok("prefill" in f);
});

test("switching the type drops an Autofill token the new type cannot use", () => {
  const f = { id: "a", type: "text", label: "Name", name: "name", autocomplete: "name" };
  assert.ok(!("autocomplete" in withType(f, "date")));
  assert.ok(!("autocomplete" in withType(f, "radio")));
  assert.equal(withType(f, "email").autocomplete, "name");
  assert.equal(f.autocomplete, "name");
});
