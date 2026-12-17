// chromemodel: toolbar contents, "Add section" boundaries and their doc index, size text, padding hatch.
// Run: node --test scripts/admin-qa/unit/canvas-chromemodel.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const root = new URL("../../../backend/web/admin/js/", import.meta.url).href;
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s.startsWith("@hm/")) return { url: ${JSON.stringify(root)} + s.slice(4) + ".js", shortCircuit: true };
      return next(s, c);
    }`),
);
const { toolbarModel, pillPoints, boundaryIndex, sizeText, hatchRects, sizeAnchor, keepInside, contentBox, stripPlace, PILL } = await import(new URL("canvas/chromemodel.js", root));
const { selectionInfo, sectionOf } = await import(new URL("builder/selinfo.js", root));

const comp = (id, c) => ({ id, t: "component", p: { type: "hero" }, ...(c ? { c } : {}) });
const sec = (id, c) => ({ id, t: "container", p: { tag: "section" }, c });
const head = (id) => ({ id, t: "heading", p: { text: id } });
const doc = { v: 2, nodes: [sec("s1", [comp("c1")]), { id: "hid", t: "container", p: { tag: "div" }, c: [head("x")] }, sec("s3", [head("h"), head("g")])] };

const base = { name: "Hero", kind: "container", parentId: null, parentName: "", canUp: true, canDown: true, hidden: false, editing: false };
const acts = (m) => m.buttons.map((b) => b.act);

test("a section has no way up; the buttons are in the toolbar's order", () => {
  const m = toolbarModel(base);
  assert.equal(m.up, null);
  assert.deepEqual(m.title, { icon: "container", name: "Hero" });
  assert.deepEqual(acts(m), ["mkcomp", "moveup", "movedown", "duplicate", "togglehide", "remove", "more"]);
  assert.ok(m.buttons.every((b) => b.icon && b.aria));
});

test("a block gets '↑ <parent name>' and its id; built from the real selection facts", () => {
  const info = selectionInfo(doc, "h");
  const m = toolbarModel({ ...base, name: "Heading", kind: info.kind, parentId: info.parentId, parentName: "Section" });
  assert.deepEqual(m.up, { id: "s3", text: "↑ Section", aria: "Heading ↑ Section, select parent", title: "Select parent, Section" }, "the accessible name holds the visible text and says what it does");
  assert.equal(toolbarModel({ ...base, parentId: "p", parentName: "" }).up.text, "↑ parent", "an unnamed parent still reads");
});

test("move up/down are disabled at the ends, the rest never", () => {
  const m = toolbarModel({ ...base, canUp: false, canDown: true });
  assert.equal(m.buttons.find((b) => b.act === "moveup").disabled, true);
  assert.equal(m.buttons.find((b) => b.act === "movedown").disabled, undefined);
  assert.deepEqual(m.buttons.filter((b) => b.disabled).map((b) => b.act), ["moveup"]);
});

test("hidden reads 'Show on this device'; shown reads 'Hide on this device'", () => {
  assert.equal(toolbarModel({ ...base, hidden: true }).buttons.find((b) => b.act === "togglehide").aria, "Show on this device");
  const shown = toolbarModel(base).buttons.find((b) => b.act === "togglehide");
  assert.equal(shown.aria, "Hide on this device");
  assert.notEqual(shown.icon, toolbarModel({ ...base, hidden: true }).buttons.find((b) => b.act === "togglehide").icon);
});

test("while text is edited the toolbar keeps its title and has no buttons", () => {
  const m = toolbarModel({ ...base, editing: true });
  assert.deepEqual(m.buttons, []);
  assert.equal(m.title.name, "Hero");
});

const box = (id, y, h, p = "") => ({ id, k: "s", t: "x", p, x: 0, y, w: 1280, h });

test("pillPoints: three sections make four boundaries with their neighbours", () => {
  const pts = pillPoints([box("c", 400, 100), box("a", 0, 200), box("b", 200, 200), box("in", 10, 20, "a")]);
  assert.deepEqual(pts, [
    { y: 0, before: null, after: "a" },
    { y: 200, before: "a", after: "b" },
    { y: 400, before: "b", after: "c" },
    { y: 500, before: "c", after: null },
  ]);
});

test("pillPoints: a gap puts the boundary in its middle; an empty page has one boundary", () => {
  assert.equal(pillPoints([box("a", 0, 100), box("b", 140, 100)])[1].y, 120);
  assert.deepEqual(pillPoints([box("in", 0, 10, "a")]), [{ y: 0, before: null, after: null }]);
});

test("boundaryIndex: 0 at the top, total at the bottom, the doc index of the element below between", () => {
  const indexOf = (id) => sectionOf(doc, id)?.index;
  const pts = pillPoints([box("c1", 0, 100), box("s3", 100, 100)]); // the frame renders s1 (as its component) and s3, not "hid"
  assert.deepEqual(pts.map((b) => boundaryIndex(b, indexOf, doc.nodes.length)), [0, 2, 3]);
});

test("boundaryIndex follows the doc, not the frame order, and refuses an unknown element", () => {
  const frameOrder = pillPoints([box("s3", 0, 100), box("s1", 100, 100)]); // a frame that lists them swapped
  const indexOf = (id) => sectionOf(doc, id)?.index;
  assert.equal(boundaryIndex(frameOrder[1], indexOf, 3), 0, "between s3 and s1 inserts where s1 is in the doc");
  assert.equal(boundaryIndex({ y: 0, before: "a", after: "gone" }, indexOf, 3), null);
});

test("sizeText rounds and ignores the zoom", () => {
  assert.equal(sizeText({ w: 1280, h: 411.6 }), "1280 × 412");
  assert.equal(sizeText({ w: 389.5, h: 72.2, x: 5, y: 9 }), "390 × 72");
});

test("hatchRects: the four bands add up to the padding box", () => {
  const bx = { w: 1280, h: 412 };
  const pd = [112, 40, 96, 24];
  const r = hatchRects(bx, pd);
  assert.deepEqual(r.map((x) => x.side), ["top", "right", "bottom", "left"]);
  const area = r.reduce((s, x) => s + x.w * x.h, 0);
  assert.equal(area, 1280 * 412 - (1280 - 40 - 24) * (412 - 112 - 96));
  assert.deepEqual(r[0], { side: "top", x: 0, y: 0, w: 1280, h: 112 });
  assert.deepEqual(r[1], { side: "right", x: 1240, y: 112, w: 40, h: 204 });
  assert.deepEqual(r[2], { side: "bottom", x: 0, y: 316, w: 1280, h: 96 });
  assert.deepEqual(r[3], { side: "left", x: 0, y: 112, w: 24, h: 204 });
});

test("hatchRects: no padding known is no area; padding larger than the box does not go negative", () => {
  assert.ok(hatchRects({ w: 100, h: 50 }, undefined).every((x) => x.w * x.h === 0));
  assert.ok(hatchRects({ w: 100, h: 50 }, [40, 0, 40, 0]).every((x) => x.h >= 0));
});

test("the size badge is centred under the selection, section or block", () => {
  assert.deepEqual(sizeAnchor({ x: 0, y: 100, w: 400, h: 200 }), { x: 200, align: "center", below: false });
  assert.deepEqual(sizeAnchor({ x: 50, y: 0, w: 100, h: 10 }), { x: 100, align: "center", below: false });
  assert.equal(sizeAnchor({ x: 0, y: 0, w: 400, h: 40 }, 60, 70).below, false, "a wide element keeps tag and badge side by side");
  assert.equal(sizeAnchor({ x: 0, y: 0, w: 120, h: 40 }, 60, 70).below, true, "a small element drops the badge under the tag");
});

test("a handle on the frame's edge is pulled inside by half its thickness; a short frame still gives a position", () => {
  assert.equal(keepInside(0, 12, 390), 12);
  assert.equal(keepInside(390, 12, 390), 378);
  assert.equal(keepInside(200, 12, 390), 200);
  assert.equal(keepInside(5, 12, 10), 12);
});

const sbox = (id, y, h, extra = {}) => ({ id, p: "", x: 0, y, w: 100, h, ...extra });

test("contentBox: the box less its padding, with or without pd", () => {
  assert.deepEqual(contentBox({ x: 10, y: 20, w: 100, h: 50 }), { x: 10, y: 20, w: 100, h: 50 });
  assert.deepEqual(contentBox({ x: 10, y: 20, w: 100, h: 50, pd: [5, 6, 7, 8] }), { x: 18, y: 25, w: 86, h: 38 });
  assert.equal(contentBox({ x: 0, y: 0, w: 10, h: 10, pd: [20, 20, 20, 20] }).w, 0);
});

test("stripPlace: touching hugging sections leave no room, the pill takes no pointer", () => {
  const nodes = [sbox("a", 0, 100), sbox("b", 100, 100)];
  const inner = stripPlace({ y: 100, before: "a", after: "b" }, nodes);
  assert.equal(inner.place, "tight");
  assert.equal(inner.y, 100);
  assert.equal(stripPlace({ y: 0, before: null, after: "a" }, nodes).place, "tight");
});

test("stripPlace: a real gap fits the pill, unless the zoom shrinks it below the pill size", () => {
  const nodes = [sbox("a", 0, 100), sbox("b", 140, 100)];
  const b = { y: 120, before: "a", after: "b" };
  const r = stripPlace(b, nodes);
  assert.equal(r.place, "gap");
  assert.equal(r.y, 120);
  assert.deepEqual(r.band, [100, 140]);
  assert.equal(stripPlace(b, nodes, { scale: 0.4 }).place, "tight"); // 16 px < PILL
  assert.equal(PILL, 24);
  const css = readFileSync(new URL("../../../backend/web/admin/css/pages/pageeditor.css", import.meta.url), "utf8");
  assert.match(css, new RegExp(`\\.hm-pe__pill \\{[^}]*inline-size: ${PILL}px; height: ${PILL}px`), "PILL is the CSS hit box");
});

test("stripPlace: the paddings of both neighbours count as free band", () => {
  const nodes = [sbox("a", 0, 100, { pd: [0, 0, 12, 0] }), sbox("b", 100, 100, { pd: [12, 0, 0, 0] })];
  const r = stripPlace({ y: 100, before: "a", after: "b" }, nodes);
  assert.equal(r.place, "gap");
  assert.equal(r.y, 100);
  assert.deepEqual(r.band, [88, 112]);
});

test("stripPlace: no band but room right of the content boxes is a side placement", () => {
  const nodes = [sbox("a", 0, 100, { w: 800, pd: [0, 40, 0, 40] }), sbox("b", 100, 100, { w: 800, pd: [0, 40, 0, 40] })];
  const b = { y: 100, before: "a", after: "b" };
  assert.equal(stripPlace(b, nodes, { stageW: 1280 }).place, "side");
  assert.equal(stripPlace(b, nodes, { stageW: 0 }).place, "tight");
});

test("stripPlace: side needs the owner's content to reach as far right as the other section's, else the pill would cover that section (#519)", () => {
  const narrow = sbox("a", 0, 100, { w: 800, pd: [0, 200, 0, 40] }), wide = sbox("b", 100, 100, { w: 800, pd: [0, 40, 0, 40] });
  const b = { y: 100, before: "a", after: "b" };
  assert.equal(stripPlace(b, [narrow, wide], { owner: "a", stageW: 1280 }).place, "tight", "owner narrower");
  assert.equal(stripPlace(b, [narrow, wide], { owner: "b", stageW: 1280 }).place, "side", "owner wider");
});

test("stripPlace: the row is the owner's content box when it borders the boundary, else the section above; an empty page has none", () => {
  const nodes = [sbox("a", 0, 100, { x: 10, w: 200, pd: [0, 20, 0, 20] }), sbox("b", 100, 100, { x: 50, w: 300 })];
  const b = { y: 100, before: "a", after: "b" };
  const own = stripPlace(b, nodes, { owner: "b" });
  assert.deepEqual([own.x, own.w], [50, 300]);
  const dflt = stripPlace(b, nodes, { owner: "zzz" });
  assert.deepEqual([dflt.x, dflt.w], [30, 160]);
  assert.deepEqual(stripPlace({ y: 0, before: null, after: null }, []), { place: "gap", y: 0, x: null, w: null, band: null });
});

test("stripPlace: a full-bleed section's row is its content column (the children's union), not the canvas (#516)", () => {
  const a = sbox("a", 0, 100, { w: 1280 }), b2 = sbox("b", 100, 100, { w: 1280 });
  const kid = (id, p, x, w) => ({ id, p, x, y: 10, w, h: 20 });
  const nodes = [a, b2, kid("k1", "a", 240, 800), kid("k2", "a", 300, 400), kid("k3", "b", 240, 800)];
  const r = stripPlace({ y: 100, before: "a", after: "b" }, nodes, { owner: "a" });
  assert.deepEqual([r.x, r.w], [240, 800]);
  const pad = sbox("p", 0, 100, { w: 1280, pd: [0, 100, 0, 100] });
  const clipped = stripPlace({ y: 100, before: "p", after: null }, [pad, kid("k", "p", 0, 1280)], { owner: "p" });
  assert.deepEqual([clipped.x, clipped.w], [100, 1080], "intersected with the padding box");
});

test("stripPlace: an empty section keeps the padding box", () => {
  const nodes = [sbox("a", 0, 100, { w: 1280, pd: [0, 40, 0, 40] }), sbox("b", 100, 100, { w: 1280 })];
  const r = stripPlace({ y: 100, before: "a", after: "b" }, nodes, { owner: "a" });
  assert.deepEqual([r.x, r.w], [40, 1200]);
});

test("stripPlace: the side test uses the column, so a narrow column leaves room right of it on a full-bleed section (#516)", () => {
  const nodes = [sbox("a", 0, 100, { w: 1280 }), sbox("b", 100, 100, { w: 1280 }), { id: "k1", p: "a", x: 240, y: 0, w: 800, h: 100 }, { id: "k2", p: "b", x: 240, y: 0, w: 800, h: 100 }];
  const r = stripPlace({ y: 100, before: "a", after: "b" }, nodes, { owner: "a", stageW: 1280 });
  assert.equal(r.place, "side");
});

test("Make component shows only when the element can be made one; no buttons while editing", () => {
  const find = (m) => m.buttons.find((b) => b.act === "mkcomp");
  assert.equal(find(toolbarModel({ ...base, canMake: true })).hidden, undefined);
  assert.equal(find(toolbarModel({ ...base, canMake: true })).icon, "component");
  assert.equal(find(toolbarModel({ ...base, canMake: false })).hidden, true);
  assert.equal(find(toolbarModel(base)).hidden, true);
  assert.deepEqual(toolbarModel({ ...base, canMake: true, editing: true }).buttons, []);
});
