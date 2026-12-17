// Component helpers: candidates, similar siblings, per-use values, set and reset ops.
// Run: node --test scripts/admin-qa/unit/builder-components.test.mjs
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
const C = await import(new URL("../../../backend/web/admin/js/builder/componentops.js", import.meta.url));
const S = await import(new URL("../../../backend/web/admin/js/builder/store.js", import.meta.url));

const hidden = { key: "hidden", type: "boolean" };
const kinds = [
  { kind: "container", children: true, props: [hidden] },
  { kind: "heading", props: [{ key: "text", type: "string", bind: "text" }, { key: "html", type: "string" }, hidden] },
  { kind: "button", props: [{ key: "label", bind: "text" }, { key: "href", bind: "url" }, hidden] },
  { kind: "image", props: [{ key: "src", bind: "image" }] },
  { kind: "details", props: [{ key: "open", type: "boolean" }] },
  { kind: "slot" },
  { kind: "ref" },
];
S.setChildKinds(kinds);
const BLK = "11111111-1111-4111-8111-111111111111";
const card = (id, title, href) => ({ id, t: "container", c: [{ id: id + "h", t: "heading", p: { text: title } }, { id: id + "b", t: "button", p: { label: "Go", href } }] });
const doc = () => ({ v: 2, nodes: [card("a", "One", "/1"), card("b", "Two", "/2"), card("c", "Three", "/3"), { id: "d", t: "container", c: [{ id: "dh", t: "heading", p: { text: "x" } }] }, { id: "r", t: "ref", p: { block: BLK } }] });

test("constants and helpers", () => {
  assert.equal(C.bindOf("title"), "prop.title");
  assert.equal(C.keyOf("prop.title"), "title");
  assert.equal(C.keyOf("source.x"), null);
  assert.equal(C.keyOk("Bad"), false);
  assert.equal(C.detachURL({ blocks: "/b" }, "x y"), "/b/x%20y/detach");
  assert.deepEqual(C.defaultsOf([{ key: "t", default: "A" }]), { t: "A" });
});

test("propCandidates: bound classes and the hidden toggle, with samples", () => {
  const c = C.propCandidates(doc(), "a", kinds);
  assert.deepEqual(c.map((x) => [x.node, x.path.join("."), x.field, x.type, x.key, x.label, x.sample]), [
    ["a", "", "hidden", "toggle", "show", "Show: Container", "Shown"],
    ["ah", "0", "text", "text", "text", "Text", "One"],
    ["ah", "0", "hidden", "toggle", "show_2", "Show: Heading", "Shown"],
    ["ab", "1", "label", "text", "label", "Label", "Go"],
    ["ab", "1", "href", "link", "href", "Href", "/1"],
    ["ab", "1", "hidden", "toggle", "show_3", "Show: Button", "Shown"],
  ]);
  assert.ok(c.every((x) => C.keyOk(x.key) && x.label.length <= C.LABEL_MAX));
});

test("propCandidates: html-only text, repeated keys, bound fields, other booleans", () => {
  const d = { v: 2, nodes: [{ id: "x", t: "container", c: [{ id: "h1", t: "heading", p: { html: "<b>Hi</b> &amp; bye" } }, { id: "h2", t: "heading", p: { text: "Two" }, b: { text: "source.title" } }, { id: "h3", t: "heading", p: { text: "Three" } }, { id: "dt", t: "details", p: { open: true } }, { id: "im", t: "image", p: { src: "/a.png" } }] }] };
  const c = C.propCandidates(d, "x", kinds).filter((x) => x.type !== "toggle");
  assert.deepEqual(c.map((x) => [x.node, x.key, x.sample]), [["h1", "text", "Hi & bye"], ["h3", "text_2", "Three"], ["im", "src", "/a.png"]]);
  assert.ok(!C.propCandidates(d, "x", kinds).some((x) => x.field === "open"));
  assert.deepEqual(C.propCandidates(d, "nope", kinds), []);
});

test("propCandidates: capped at MAX_PROPS", () => {
  const d = { v: 2, nodes: [{ id: "x", t: "container", c: Array.from({ length: 40 }, (_, i) => ({ id: "h" + i, t: "heading", p: { text: "t" + i } })) }] };
  assert.equal(C.propCandidates(d, "x", kinds).length, C.MAX_PROPS);
});

test("similarNodes: same shape siblings only, never itself, refs or slots", () => {
  const picks = [{ path: [0], field: "text" }, { path: [1], field: "href" }];
  assert.deepEqual(C.similarNodes(doc(), "a", picks), ["b", "c"]);
  assert.deepEqual(C.similarNodes(doc(), "a"), [], "values that are not picked must match");
  assert.deepEqual(C.similarNodes(doc(), "d", picks), []);
  assert.deepEqual(C.similarNodes(doc(), "r"), []);
  const d = doc();
  d.nodes.push({ id: "s", t: "container", c: [{ id: "sl", t: "slot" }] });
  assert.deepEqual(C.similarNodes(d, "s"), []);
});

test("similarNodes: unpicked p, s and b differences, code and theme sections are not similar", () => {
  const picks = [{ path: [0], field: "text" }];
  const mk = (id, extra) => ({ id, t: "container", ...extra, c: [{ id: id + "h", t: "heading", p: { text: id } }, { id: id + "i", t: "image", p: { src: "/" + id + ".png" } }] });
  const d = { v: 2, nodes: [mk("a"), mk("b"), mk("c", { s: { color: "red" } }), mk("e", { b: { x: "y" } })] };
  assert.deepEqual(C.similarNodes(d, "a", picks), [], "different unpicked images");
  const same = { v: 2, nodes: [mk("a"), { ...mk("b"), c: [{ id: "bh", t: "heading", p: { text: "B" } }, { id: "bi", t: "image", p: { src: "/a.png" } }] }, mk("c", { s: { color: "red" } })] };
  assert.deepEqual(C.similarNodes(same, "a", picks), ["b"], "styles must match too");
  const code = (id, v) => ({ id, t: "code", p: { code: v } });
  const dc = { v: 2, nodes: [code("x", "1"), code("y", "2"), code("z", "1")] };
  assert.deepEqual(C.similarNodes(dc, "x", [{ path: [], field: "code" }]), ["z"], "code only when identical");
  const sec = (id, type) => ({ id, t: "component", p: { type } });
  const ds = { v: 2, nodes: [sec("s1", "hero"), sec("s2", "faq"), sec("s3", "hero")] };
  assert.deepEqual(C.similarNodes(ds, "s1"), ["s3"], "same section type only");
});

test("valuesAt: text, link, html-only text and toggle", () => {
  const picks = [{ path: [0], field: "text", type: "text", key: "title" }, { path: [1], field: "href", type: "link", key: "link" }, { path: [], field: "hidden", type: "toggle", key: "show" }];
  assert.deepEqual(C.valuesAt(doc().nodes[1], picks), { title: "Two", link: "/2", show: true });
  const n = { id: "z", t: "container", p: { hidden: true }, c: [{ id: "zh", t: "heading", p: { html: "<i>Hey</i>" } }] };
  assert.deepEqual(C.valuesAt(n, picks), { title: "Hey", show: false });
});

test("replaceSimilarOps: one undo step, own values, default-equal omitted", () => {
  const d = doc();
  const picks = [{ path: [0], field: "text", type: "text", key: "title" }];
  const ops = C.replaceSimilarOps(d, ["b", "c"], BLK, picks, { title: "Two" });
  const st = S.commit(S.createStore(d), ops, { label: "Make component" });
  assert.deepEqual(st.doc.nodes.map((n) => n.t), ["container", "ref", "ref", "container", "ref"]);
  assert.equal(st.doc.nodes[1].p.props, undefined, "equal to the default");
  assert.deepEqual(st.doc.nodes[2].p, { block: BLK, props: { title: "Three" } });
  assert.deepEqual(S.undo(st).doc, d);
  assert.equal(S.canUndo(S.undo(st)), false, "a single history entry");
});

test("setValueOps, hasOverrides, resetOps, requestProps", () => {
  const ref = { id: "r", t: "ref", p: { block: BLK } };
  assert.deepEqual(C.setValueOps(ref, "t", "X", "A"), [{ op: "setProp", id: "r", key: "props", value: { t: "X" } }]);
  const set = { ...ref, p: { block: BLK, props: { t: "X", u: "Y" } } };
  assert.deepEqual(C.setValueOps(set, "t", "A", "A")[0].value, { u: "Y" });
  assert.equal(C.setValueOps({ ...ref, p: { block: BLK, props: { t: "X" } } }, "t", "A", "A")[0].value, null);
  assert.equal(C.hasOverrides(ref), false);
  assert.equal(C.hasOverrides(set), true);
  assert.deepEqual(C.resetOps("r"), [{ op: "setProp", id: "r", key: "props", value: null }]);
  assert.deepEqual(C.requestProps([{ key: "t", type: "text", label: "", node: "n", field: "text", sample: "s" }]), [{ key: "t", type: "text", label: "t", node: "n", field: "text" }]);
});
