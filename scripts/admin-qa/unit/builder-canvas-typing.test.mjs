// Text typed on the canvas: a theme section's field set by path (fieldjump.setField), the section form told in place
// (fields.textChanges, inspector.sameButContent), no re-render for the inline commit (bridge.planCommit), and the
// navigator's h key left to the text of a heading, text or button row.
// Run: node --test scripts/admin-qa/unit/builder-canvas-typing.test.mjs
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
const { setField } = await import(new URL("builder/fieldjump.js", root));
const { textChanges } = await import(new URL("builder/fields.js", root));
const { sameButContent } = await import(new URL("builder/inspector.js", root));
const S = await import(new URL("builder/store.js", root));
const { planCommit } = await import(new URL("builder/bridge.js", root));

const content = () => ({ heading: "Hi", faqs: [{ question: "Q1", answer: "<p>A1</p>" }, { question: "Q2" }], count: 3 });

test("setField sets an existing string by path and copies, never mutates", () => {
  const c = content();
  const out = setField(c, "faqs.1.question", "Q2 edited");
  assert.equal(out.faqs[1].question, "Q2 edited");
  assert.equal(c.faqs[1].question, "Q2");
  assert.equal(setField(c, "heading", "").heading, "");
});

test("setField refuses what does not already hold a string", () => {
  const c = content();
  for (const path of ["missing", "faqs.1.answer", "count", "faqs", "faqs.9.question", "faqs.x.question", "faqs.01.question", "", "a..b", "__proto__.x", "faqs.0.question.deeper"]) {
    assert.equal(setField(c, path, "v"), null, path);
  }
  assert.equal(setField(c, "heading", 5), null);
  assert.equal(setField(null, "heading", "v"), null);
});

test("textChanges lists changed string leaves, null for any other change", () => {
  const a = content();
  assert.deepEqual(textChanges(a, structuredClone(a)), []);
  assert.deepEqual(textChanges(a, setField(a, "faqs.0.answer", "<p>B</p>")), [["faqs.0.answer", "<p>B</p>"]]);
  assert.equal(textChanges(a, { ...a, count: 4 }), null);
  assert.equal(textChanges(a, { ...a, extra: "x" }), null);
  assert.equal(textChanges(a, { ...a, faqs: a.faqs.slice(0, 1) }), null);
});

test("sameButContent: only a component whose content alone changed", () => {
  const n = { id: "c1", t: "component", p: { type: "hero", content: content() } };
  assert.ok(sameButContent({ ...n, p: { ...n.p, content: { heading: "x" } } }, n));
  assert.ok(!sameButContent({ ...n, p: { ...n.p, type: "faq" } }, n));
  assert.ok(!sameButContent({ ...n, s: { base: {} } }, n));
  assert.ok(!sameButContent({ id: "h", t: "heading", p: { text: "a" } }, { id: "h", t: "heading", p: { text: "b" } }));
});

test("planCommit: content typed into a theme section on the canvas needs no message; the same change from elsewhere re-renders it", () => {
  const doc = { v: 2, nodes: [{ id: "c1", t: "component", p: { type: "hero", content: content() } }] };
  const ops = [{ op: "setProp", id: "c1", key: "content", value: setField(content(), "heading", "Typed") }];
  const after = S.commit(S.createStore(doc), ops).doc;
  const inline = planCommit(doc, after, ops, { inline: true });
  assert.deepEqual([inline.messages, inline.render, inline.reload], [[], [], false]);
  const other = planCommit(doc, after, ops, {});
  assert.deepEqual(other.render, ["c1"]);
});
