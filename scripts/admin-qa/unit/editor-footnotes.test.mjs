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
      return next(s, c);
    }`),
);
const { noteText, deriveFootnotes, onlyEmptyParagraphsAfter } = await import(new URL("footnotes.js", root));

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
