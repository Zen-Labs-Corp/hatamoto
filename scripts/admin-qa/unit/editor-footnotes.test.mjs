// Pure footnote logic. The module imports Tiptap and the @hm import map, which Node cannot
// resolve, so a resolver hook swaps them for stubs and maps longform to the real file.
// Run: node --test scripts/admin-qa/unit/editor-footnotes.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";

const root = new URL("../../../backend/web/admin/js/editor/", import.meta.url);
const stub = "data:text/javascript,export const Node={create:(c)=>c}; export const Extension={create:(c)=>c}; export const Plugin=class{}; export const PluginKey=class{};";
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s.startsWith("@tiptap/")) return { url: ${JSON.stringify(stub)}, shortCircuit: true };
      if (s === "@hm/editor/longform") return { url: ${JSON.stringify(new URL("longform.js", root).href)}, shortCircuit: true };
      if (s === "@hm/shelllogic") return { url: ${JSON.stringify(new URL("../shelllogic.js", root).href)}, shortCircuit: true };
      return next(s, c);
    }`),
);
const { noteText, deriveFootnotes, onlyEmptyParagraphsAfter, footnoteListPlan, endListPosition } = await import(new URL("footnotes.js", root));

const text = (t) => ({ nodeType: 3, textContent: t });
const back = { nodeType: 1, className: "hm-fn-back", textContent: "Back to text" };
const li = (...kids) => ({ childNodes: kids });

test("noteText drops the back link and trims", () => {
  assert.equal(noteText(li(text("Survey method: an online form. "), back)), "Survey method: an online form.");
  assert.equal(noteText(li(text("Plain"))), "Plain");
});

test("two markers and a matching end list need no change", () => {
  const d = deriveFootnotes(["one", "two"], [{ items: ["one", "two"], atEnd: true }]);
  assert.deepEqual(d.refs, [{ n: 1, note: "one" }, { n: 2, note: "two" }]);
  assert.equal(d.ok, true);
});

test("deleting the first of two markers leaves one item numbered 1 with the old note 2", () => {
  const d = deriveFootnotes(["second"], [{ items: ["first", "second"], atEnd: true }]);
  assert.deepEqual(d.refs, [{ n: 1, note: "second" }]);
  assert.deepEqual(d.items, ["second"]);
  assert.equal(d.ok, false);
});

test("no markers: any list is stale, none is fine", () => {
  assert.equal(deriveFootnotes([], [{ items: ["x"], atEnd: true }]).ok, false);
  assert.equal(deriveFootnotes([], []).ok, true);
});

test("a missing, duplicate or misplaced list is regenerated", () => {
  assert.equal(deriveFootnotes(["a"], []).ok, false);
  assert.equal(deriveFootnotes(["a"], [{ items: ["a"], atEnd: false }]).ok, false);
  assert.equal(deriveFootnotes(["a"], [{ items: ["a"], atEnd: true }, { items: ["a"], atEnd: true }]).ok, false);
});

test("the list still counts as last when only empty paragraphs follow it", () => {
  const node = (type, size = 0) => ({ type: { name: type }, content: { size } });
  const doc = (...kids) => ({ childCount: kids.length, child: (i) => kids[i] });
  assert.equal(onlyEmptyParagraphsAfter(doc(node("paragraph", 5), node("footnotes")), 1), true);
  assert.equal(onlyEmptyParagraphsAfter(doc(node("footnotes"), node("paragraph")), 0), true);
  assert.equal(onlyEmptyParagraphsAfter(doc(node("footnotes"), node("paragraph", 3)), 0), false);
  assert.equal(onlyEmptyParagraphsAfter(doc(node("footnotes"), node("gallery")), 0), false);
});

// A small document model that applies the sync plugin's decisions plus the editor's trailing-node
// rule (an empty paragraph after a last block that is not a paragraph), so repeated edits show
// whether empty paragraphs pile up.
const para = (size = 0) => ({ type: { name: "paragraph" }, content: { size }, nodeSize: size + 2 });
const list = (items) => ({ type: { name: "footnotes" }, attrs: { items }, content: { size: 0 }, nodeSize: 1 });
const asDoc = (kids) => ({
  childCount: kids.length,
  child: (i) => kids[i],
  content: { size: kids.reduce((n, k) => n + k.nodeSize, 0) },
});
function sync(kids, notes) {
  const doc = asDoc(kids);
  const lists = kids.map((n, i) => ({ n, i })).filter((x) => x.n.type.name === "footnotes");
  const want = deriveFootnotes(notes, lists.map((l) => ({ items: l.n.attrs.items, atEnd: onlyEmptyParagraphsAfter(doc, l.i) })));
  const plan = footnoteListPlan(want, lists.map((l) => ({ atEnd: onlyEmptyParagraphsAfter(doc, l.i) })));
  let out = kids.slice();
  if (plan === "update") out[lists[0].i] = list(want.items);
  else if (plan === "rebuild") {
    out = out.filter((n) => n.type.name !== "footnotes");
    if (notes.length) {
      const at = endListPosition(asDoc(out));
      let pos = 0;
      let idx = 0;
      while (idx < out.length && pos < at) pos += out[idx++].nodeSize;
      out.splice(idx, 0, list(want.items));
    }
  }
  if (out.length && out[out.length - 1].type.name !== "paragraph") out.push(para());
  return out;
}
const counts = (kids) => ({
  lists: kids.filter((n) => n.type.name === "footnotes").length,
  items: kids.filter((n) => n.type.name === "footnotes").flatMap((n) => n.attrs.items).length,
  empty: kids.filter((n) => n.type.name === "paragraph" && !n.content.size).length,
});

test("adding, editing and deleting footnotes never piles up empty paragraphs", () => {
  let kids = [para(10)];
  const notes = [];
  for (const n of ["one", "two", "three", "four"]) {
    notes.push(n);
    kids = sync(kids, notes);
    assert.deepEqual(counts(kids), { lists: 1, items: notes.length, empty: 1 });
  }
  for (const v of ["a", "ab", "abc"]) {
    notes[1] = v; // edit a note
    kids = sync(kids, notes);
    assert.deepEqual(counts(kids), { lists: 1, items: 4, empty: 1 });
    assert.deepEqual(kids.find((n) => n.type.name === "footnotes").attrs.items, notes);
  }
  while (notes.length > 1) {
    notes.shift(); // delete a marker
    kids = sync(kids, notes);
    assert.deepEqual(counts(kids), { lists: 1, items: notes.length, empty: 1 });
  }
  notes.pop();
  kids = sync(kids, notes);
  assert.equal(counts(kids).lists, 0);
});

test("a misplaced list is rebuilt before the trailing empty paragraphs, not after them", () => {
  const kids = [para(4), list(["a"]), para(7), para(), para()];
  const out = sync(kids, ["a"]);
  assert.equal(out.map((n) => n.type.name).join(), "paragraph,paragraph,footnotes,paragraph,paragraph");
  assert.equal(footnoteListPlan({ ok: false, refs: [1] }, [{ atEnd: false }]), "rebuild");
});
