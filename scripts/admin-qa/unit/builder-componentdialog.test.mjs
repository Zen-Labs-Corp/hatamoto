// The Make component dialog: focus, Cancel, validation, Copy mode, replace row, a failing save (a tiny element stub stands in for the DOM).
// Run: node --test scripts/admin-qa/unit/builder-componentdialog.test.mjs
// Run: node --test scripts/admin-qa/unit/builder-savedialog.test.mjs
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
  constructor(tag) { this.tag = tag; this.attrs = {}; this.kids = []; this.on = {}; this.textContent = ""; this.open = false; this.hidden = false; this.value = ""; }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === "value") this.value = String(v); if (k === "hidden") this.hidden = true; }
  removeAttribute(k) { delete this.attrs[k]; }
  append(...k) { this.kids.push(...k); }
  addEventListener(t, f) { (this.on[t] ??= []).push(f); }
  async fire(t, e = {}) { for (const f of this.on[t] ?? []) await f({ preventDefault() {}, ...e }); }
  focus() { globalThis.document.activeElement = this; }
  showModal() { this.open = true; }
  close() { this.open = false; this.fire("close"); }
  remove() { this.removed = true; }
  walk(out = []) { for (const k of this.kids) if (typeof k === "object") (out.push(k), k.walk(out)); return out; }
}
globalThis.document = { createElement: (t) => new El(t), querySelector: () => null, body: new El("body"), activeElement: null };
const { makeComponentDialog } = await import(new URL("builder/componentdialog.js", root));

const cands = [
  { node: "h", path: [0], field: "text", type: "text", key: "text", label: "Text", sample: "One" },
  { node: "b", path: [1], field: "href", type: "link", key: "href", label: "Href", sample: "/1" },
  { node: "i", path: [2], field: "src", type: "image", key: "src", label: "Src", sample: "/a.png" },
];
const parts = () => {
  const dlg = document.body.kids.at(-1);
  const all = dlg.walk();
  const inputs = all.filter((n) => n.tag === "input");
  return {
    dlg, form: all.find((n) => n.tag === "form"), problem: all.find((n) => n.attrs.role === "alert"), buttons: all.filter((n) => n.tag === "button"),
    name: inputs.find((n) => n.attrs.id === "hm-bs-comp-name"),
    boxes: inputs.filter((n) => n.attrs.type === "checkbox" && n.attrs.id !== "hm-bs-comp-replace"),
    keys: inputs.filter((n) => n.attrs["aria-label"]?.startsWith("Prop name")),
    copy: inputs.find((n) => n.attrs.id === "hm-bs-comp-copy"),
    linked: inputs.find((n) => n.attrs.id === "hm-bs-comp-linked"),
    replace: inputs.find((n) => n.attrs.id === "hm-bs-comp-replace"),
    texts: all.map((n) => n.textContent),
  };
};

test("opens with the name focused; text and link props are on, the image is off; Cancel resolves null", async () => {
  const p = makeComponentDialog({ candidates: cands, initial: "Card" }, async () => {});
  const { dlg, name, boxes, buttons } = parts();
  assert.equal(dlg.open, true);
  assert.equal(document.activeElement, name);
  assert.equal(name.value, "Card");
  assert.deepEqual(boxes.map((b) => b.checked), [true, true, false]);
  assert.deepEqual(buttons.map((b) => b.textContent), ["Cancel", "Create component"]);
  buttons[0].fire("click");
  assert.equal(await p, null);
});

test("empty name, a bad key and a duplicate key are refused with a message and aria-invalid", async () => {
  const p = makeComponentDialog({ candidates: cands }, async () => {});
  const { dlg, form, problem, name, keys } = parts();
  await form.fire("submit");
  assert.equal(problem.textContent, "Enter a name.");
  assert.equal(name.attrs["aria-invalid"], "true");
  name.value = "Card";
  keys[0].value = "Bad Key";
  await form.fire("submit");
  assert.match(problem.textContent, /^Use lowercase letters/);
  assert.equal(keys[0].attrs["aria-invalid"], "true");
  keys[0].value = "href";
  await form.fire("submit");
  assert.equal(problem.textContent, "Each prop needs its own name.");
  assert.equal(dlg.open, true);
  keys[0].value = "title";
  await form.fire("submit");
  const r = await p;
  assert.deepEqual(r.picks.map((x) => x.key), ["title", "href"], "edited keys are passed on");
  assert.deepEqual([r.name, r.mode, r.replace], ["Card", "linked", false]);
});

test("Copy disables the prop rows, sends no picks and skips their validation", async () => {
  const p = makeComponentDialog({ candidates: cands, similar: 2 }, async () => {});
  const { form, name, boxes, keys, copy, linked, replace, buttons, texts } = parts();
  name.value = "Card";
  keys[0].value = "Bad Key";
  copy.checked = true;
  await copy.fire("change");
  assert.ok(boxes.every((b) => b.disabled) && keys.every((k) => k.disabled) && replace.disabled);
  assert.equal(buttons[1].textContent, "Save template", "Copy saves a template, so the button says so");
  assert.ok(texts.includes("Save a copy as a template under Patterns. Your page is not changed."));
  copy.checked = false;
  linked.checked = true;
  await linked.fire("change");
  assert.equal(buttons[1].textContent, "Create component");
  copy.checked = true;
  await copy.fire("change");
  await form.fire("submit");
  const r = await p;
  assert.deepEqual([r.mode, r.picks.length, r.replace], ["copy", 0, false]);
});

test("the replace row shows only with similar elements and says how many", async () => {
  makeComponentDialog({ candidates: [] }, async () => {});
  let q = parts();
  assert.equal(q.replace, undefined);
  assert.ok(q.texts.includes("Nothing in this element can change per use yet. It will be saved without props."));
  q.buttons[0].fire("click");
  const p = makeComponentDialog({ candidates: cands, similar: 1 }, async () => {});
  q = parts();
  assert.ok(q.texts.includes("Replace the 1 similar element on this page"));
  q.name.value = "Card";
  q.replace.checked = true;
  await q.form.fire("submit");
  assert.equal((await p).replace, true);
});

test("a failing save keeps the dialog open with the message, then works on retry", async () => {
  let n = 0;
  const p = makeComponentDialog({ candidates: cands }, async () => { if (++n === 1) throw new Error("That name is taken."); });
  const { dlg, form, problem, name, buttons } = parts();
  name.value = "Card";
  await form.fire("submit");
  assert.equal(dlg.open, true);
  assert.equal(problem.textContent, "That name is taken.");
  assert.equal(buttons[1].disabled, false);
  await form.fire("submit");
  assert.equal((await p).name, "Card");
});

test("the replace count follows the chosen picks", async () => {
  const seen = [];
  makeComponentDialog({ candidates: cands, similarFor: (picks) => (seen.push(picks.length), picks.length === 2 ? 3 : 0) }, async () => {});
  const q = parts();
  assert.ok(q.texts.includes("Replace the 3 similar elements on this page"), "the two default picks");
  q.boxes[0].checked = false;
  await q.boxes[0].fire("change");
  assert.equal(seen.at(-1), 1);
  assert.equal(q.replace.checked, false);
});

test("a server failure does not mark the name invalid", async () => {
  makeComponentDialog({ candidates: [] }, async () => { throw new Error("Network down."); });
  const { form, problem, name } = parts();
  name.value = "Card";
  await form.fire("submit");
  assert.equal(problem.textContent, "Network down.");
  assert.equal(name.attrs["aria-invalid"], undefined);
});
