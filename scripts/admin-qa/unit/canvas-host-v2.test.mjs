// The canvas host, v2 inline-text plumbing: selection reports reach the handler, text messages carry html or value,
// and format commands are posted to the active frame. Runs createCanvas against a stub DOM.
// Run: node --test scripts/admin-qa/unit/canvas-host-v2.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { installDOM } from "./canvas-host-stub.mjs";

const dom = installDOM();
const { createCanvas } = await import(new URL("../../../backend/web/admin/js/canvas/host.js", import.meta.url));

const rig = (handlers = {}) => {
  const host = document.createElement("div");
  const calls = [];
  const rec = (name) => (...a) => calls.push([name, ...a]);
  const canvas = createCanvas(host, { onSelect() {}, onNodeText: rec("text"), onNodeTextEnd: rec("end"), onSelection: rec("selection"), ...handlers }, { v2: true });
  dom.handshake(host, canvas);
  return { host, canvas, calls, frame: dom.frames(host)[1] };
};

test("a text message hands html or value to onNodeText by prop", () => {
  const { host, calls } = rig();
  dom.deliver(host, { hm: 2, type: "text", id: "a2", k: "n", prop: "html", html: "a <strong>b</strong>" });
  dom.deliver(host, { hm: 2, type: "text", id: "a2", k: "n", prop: "text", value: "plain" });
  dom.deliver(host, { hm: 2, type: "textend", id: "a2", k: "n", prop: "html" });
  assert.deepEqual(calls, [["text", "a2", "html", "a <strong>b</strong>"], ["text", "a2", "text", "plain"], ["end", "a2", "html"]]);
});

test("a selection report reaches onSelection with the validated fields only", () => {
  const { host, calls } = rig();
  const rect = { x: 10, y: 20, w: 30, h: 16 };
  dom.deliver(host, { hm: 2, type: "selection", id: "a2", k: "n", prop: "html", rect, marks: ["bold", "link"], junk: 1 });
  dom.deliver(host, { hm: 2, type: "selection", id: "a2", k: "n", prop: "html", rect: { x: 1, y: 1, w: NaN, h: 1 }, marks: [] }); // refused
  assert.equal(calls.length, 1);
  assert.deepEqual(calls[0], ["selection", { hm: 2, type: "selection", id: "a2", k: "n", prop: "html", rect, marks: ["bold", "link"] }]);
});

test("format posts a validated command to the active frame; a bad one is dropped", () => {
  const { canvas, frame } = rig();
  const before = frame.posted.length;
  canvas.format("a2", "link", { href: "https://example.com/", newTab: true });
  canvas.format("a2", "link"); // link needs an href
  canvas.format("a2", "explode");
  canvas.format("a2", "done");
  const sent = frame.posted.slice(before);
  assert.deepEqual(sent, [
    { hm: 2, type: "format", sel: "node", key: "a2", cmd: "link", href: "https://example.com/", newTab: true },
    { hm: 2, type: "format", sel: "node", key: "a2", cmd: "done" },
  ]);
});

test("the existing stage and scale getters serve the formatting bar", () => {
  const { canvas, host } = rig();
  assert.equal(canvas.stage, host.children[0]);
  assert.equal(typeof canvas.scale, "number");
});

test("a v1 select after a v2 select never replaces the deeper element (a field click of the same section still passes)", () => {
  const { host, calls } = rig({ onSelect: (...a) => calls.push(["select", ...a]), onSelectNode: (...a) => calls.push(["node", ...a]) });
  dom.deliver(host, { hm: 2, type: "select", id: "h1", k: "n", shift: false, ctrl: false });
  dom.deliver(host, { hm: 1, type: "hm:select", sectionId: "sec", path: "headline" }); // another section's field: ignored
  dom.deliver(host, { hm: 1, type: "hm:select", sectionId: "h1" }); // v2 reports selection itself: ignored without a field
  assert.deepEqual(calls, [["node", "h1", { shift: false, ctrl: false }]]);
  dom.deliver(host, { hm: 2, type: "select", id: "sec", k: "s", shift: false, ctrl: false });
  dom.deliver(host, { hm: 1, type: "hm:select", sectionId: "sec", path: "headline" }); // same section, a field click: focus the field
  assert.deepEqual(calls.slice(-1), [["select", "sec", "headline"]]);
});

test("an explicit zoom survives fit(); Fit follows the pane again; the scale never goes below 0.5", () => {
  const { canvas } = rig();
  canvas.setViewport(1280, 700);
  const fitted = canvas.scale;
  assert.ok(fitted >= 0.5 && fitted < 1);
  canvas.setZoom(75);
  canvas.fit(900);
  assert.equal(canvas.scale, 0.75);
  assert.equal(canvas.zoom, 75);
  canvas.setViewport(390, 900);
  assert.equal(canvas.scale, 0.75, "a device change keeps an explicit zoom");
  canvas.setZoom("fit");
  canvas.fit(100);
  assert.equal(canvas.scale, 0.5, "the floor");
});

test("the stage bar readout follows the viewport, the zoom and the pane", async () => {
  const { host, canvas } = rig();
  let strip = null;
  canvas.stage.parentElement = { insertBefore: (e) => (strip = e), addEventListener() {}, removeEventListener() {}, scrollTop: 0 }; // the stub has no parent links: catch the strip
  const box = { x: 0, y: 0, w: 10, h: 10 };
  dom.deliver(host, { hm: 2, type: "layout", docH: 100, main: box, nodes: [{ id: "s1", k: "s", t: "section", p: "", ...box }] });
  await new Promise((r) => setTimeout(r, 150)); // the strip is a lazy chunk
  const dims = () => strip.children.find((c) => c.attrs["data-hm-pe-dims"] !== undefined);
  assert.ok(dims(), "the readout is mounted in the strip");
  canvas.setViewport(1280, 2000);
  canvas.setZoom(75);
  assert.equal(dims().textContent, "1280px \u00b7 75%");
  canvas.setViewport(390, 2000);
  assert.equal(dims().textContent, "390px \u00b7 75%", "a device change");
  canvas.setZoom("fit");
  canvas.fit(195);
  assert.equal(dims().textContent, "390px \u00b7 50%", "a pane resize under Fit");
});

test("nodeChain reads the parent ids of the latest layout", () => {
  const { canvas, host } = rig();
  const box = { x: 0, y: 0, w: 10, h: 10 };
  dom.deliver(host, { hm: 2, type: "layout", docH: 100, main: box, nodes: [{ id: "s1", k: "s", t: "section", p: "", ...box }, { id: "n1", k: "n", t: "heading", p: "s1", ...box }] });
  assert.deepEqual(canvas.nodeChain("n1").map((c) => c.id), ["s1", "n1"]);
});

test("the toolbar is built once and survives mark redraws (hover, selection, layout)", async () => {
  const { host, canvas } = rig({ nodeLabel: (id, _k, t) => t, onAction() {} });
  const box = { x: 0, y: 0, w: 100, h: 20 };
  dom.deliver(host, { hm: 2, type: "layout", docH: 400, main: { x: 0, y: 0, w: 100, h: 400 }, nodes: [{ id: "s1", k: "s", t: "section", p: "", ...box }, { id: "h1", k: "n", t: "heading", p: "s1", ...box }] });
  dom.deliver(host, { hm: 2, type: "select", id: "h1", k: "n", shift: false, ctrl: false });
  await new Promise((r) => setTimeout(r, 150)); // the strip and toolbar are a lazy chunk
  const find = () => { let hit = null; const walk = (e) => { if (e.attrs?.["data-hm-pe-toolbar"] !== undefined) hit = e; (e.children ?? []).forEach(walk); }; walk(canvas.stage); return hit; };
  const bar = find();
  assert.ok(bar, "the toolbar is mounted in the stage");
  assert.equal(bar.attrs.role, "toolbar");
  dom.deliver(host, { hm: 2, type: "hover", id: "s1", k: "s" });
  dom.deliver(host, { hm: 2, type: "layout", docH: 420, main: { x: 0, y: 0, w: 100, h: 420 }, nodes: [{ id: "s1", k: "s", t: "section", p: "", ...box }, { id: "h1", k: "n", t: "heading", p: "s1", ...box }] });
  assert.equal(find(), bar, "same element after the redraws");
  assert.equal(bar.hidden, false);
});

test("the element toolbar is hidden while the selected node's text is edited, and the size badge until a padding drag", async () => {
  const { host, canvas } = rig({ nodeLabel: (id, _k, t) => t, onAction() {} });
  const box = { x: 0, y: 0, w: 100, h: 20 };
  dom.deliver(host, { hm: 2, type: "layout", docH: 400, main: { x: 0, y: 0, w: 100, h: 400 }, nodes: [{ id: "s1", k: "s", t: "section", p: "", ...box }, { id: "h1", k: "n", t: "heading", p: "s1", ...box }] });
  dom.deliver(host, { hm: 2, type: "select", id: "h1", k: "n", shift: false, ctrl: false });
  await new Promise((r) => setTimeout(r, 150)); // the toolbar is a lazy chunk
  const named = (attr) => { let hit = null; const walk = (e) => { if (e.attrs?.[attr] !== undefined) hit = e; (e.children ?? []).forEach(walk); }; walk(canvas.stage); return hit; };
  const bar = named("data-hm-pe-toolbar");
  assert.equal(bar.hidden, false, "shown on a selection");
  assert.equal(named("data-hm-pe-size").hidden, true, "no size badge at rest");
  dom.deliver(host, { hm: 2, type: "selection", id: "h1", k: "n", prop: "html", rect: { x: 1, y: 1, w: 5, h: 5 }, marks: [] });
  assert.equal(bar.hidden, true, "hidden while typing");
  dom.deliver(host, { hm: 2, type: "textend", id: "h1", k: "n", prop: "html" });
  assert.equal(bar.hidden, false, "back after the edit");
});

test("a k key reaches onKey with the edit state: in a text edit it is the link, otherwise the command palette", () => {
  const { host, calls } = rig({ onKey: (...a) => calls.push(["key", ...a]) });
  dom.deliver(host, { hm: 2, type: "key", key: "k", shift: false });
  dom.deliver(host, { hm: 2, type: "selection", id: "a2", k: "n", prop: "html", rect: { x: 1, y: 1, w: 5, h: 5 }, marks: [] });
  dom.deliver(host, { hm: 2, type: "key", key: "k", shift: false });
  dom.deliver(host, { hm: 2, type: "textend", id: "a2", k: "n", prop: "html" });
  dom.deliver(host, { hm: 2, type: "key", key: "k", shift: false });
  assert.deepEqual(calls.filter((c) => c[0] === "key").map((c) => c[3]), [{ editing: false }, { editing: true }, { editing: false }]);
});

test("a key's alt and mod flags reach onKey only when the frame sent them", () => {
  const { host, calls } = rig({ onKey: (...a) => calls.push(["key", ...a]) });
  dom.deliver(host, { hm: 2, type: "key", key: "ArrowUp", shift: false, alt: true, mod: false });
  dom.deliver(host, { hm: 2, type: "key", key: "/", shift: false, mod: false });
  dom.deliver(host, { hm: 2, type: "key", key: "z", shift: false });
  assert.deepEqual(calls.filter((c) => c[0] === "key").map((c) => c[3]), [
    { editing: false, alt: true, mod: false },
    { editing: false, mod: false },
    { editing: false },
  ]);
});

test("edit() posts the edit message for a node to the active frame", () => {
  const { canvas, frame } = rig();
  const before = frame.posted.length;
  canvas.edit("a2");
  canvas.edit("sec", "section");
  assert.deepEqual(frame.posted.slice(before), [{ hm: 2, type: "edit", sel: "node", key: "a2" }, { hm: 2, type: "edit", sel: "section", key: "sec" }]);
});

test("a swapped-in frame ends the old frame's edit: Ctrl+K is the palette again", () => {
  const { host, canvas } = rig();
  dom.deliver(host, { hm: 2, type: "selection", id: "a2", k: "n", prop: "html", rect: { x: 1, y: 1, w: 5, h: 5 }, marks: [] });
  assert.equal(canvas.editingId, "a2");
  canvas.load("/preview", 99);
  for (const fn of dom.frames(host)[0].listeners.load ?? []) fn();
  assert.equal(canvas.editingId, null);
});

test("a stale load into the hidden buffer leaves the active frame's edit alone", () => {
  const { host, canvas } = rig();
  dom.deliver(host, { hm: 2, type: "selection", id: "a2", k: "n", prop: "html", rect: { x: 1, y: 1, w: 5, h: 5 }, marks: [] });
  canvas.load("/preview", 99);
  canvas.load("/preview", 50); // overwrites the buffer's rev with an older one: this load is stale
  for (const fn of dom.frames(host)[0].listeners.load ?? []) fn();
  assert.equal(canvas.editingId, "a2");
});

test("the hover ring carries the Navigator's label as a tag, and none on the selected element", () => {
  const { host, canvas } = rig({ nodeLabel: (id, _k, t) => `Label ${t}` });
  const box = { x: 0, y: 0, w: 100, h: 20 };
  dom.deliver(host, { hm: 2, type: "layout", docH: 420, main: { x: 0, y: 0, w: 100, h: 420 }, nodes: [{ id: "s1", k: "s", t: "section", p: "", ...box }, { id: "h1", k: "n", t: "heading", p: "s1", ...box }, { id: "h2", k: "n", t: "text", p: "s1", ...box }] });
  const rings = () => {
    const out = [];
    const walk = (e) => { if (e.attrs?.["data-hm-pe-hover"] !== undefined) out.push(e); (e.children ?? []).forEach(walk); };
    walk(host);
    return out;
  };
  dom.deliver(host, { hm: 2, type: "hover", id: "h1", k: "n" });
  assert.equal(rings().length, 1, "a hover ring is drawn");
  assert.equal(rings()[0].children.length, 1);
  assert.equal(rings()[0].children[0].attrs.class, "hm-pe__tag");
  assert.equal(rings()[0].children[0].textContent, "Label heading");
  dom.deliver(host, { hm: 2, type: "select", id: "h2", k: "n", shift: false, ctrl: false });
  dom.deliver(host, { hm: 2, type: "hover", id: "h2", k: "n" }); // the selected one
  assert.equal(rings().length, 0, "no ring, so no tag, on the selection");
  assert.ok(canvas);
});

test("every '+' button is visible (data-show), so none is an invisible click-swallower; the layer hides while text is edited", async () => {
  globalThis.requestAnimationFrame = () => {};
  const { host, canvas } = rig({ nodeLabel: (id, _k, t) => t, onAdd() {} });
  const n = (id, p, y) => ({ id, k: "n", t: "container", p, x: 0, y, w: 100, h: 20, c: 1, dir: "column" });
  dom.deliver(host, { hm: 2, type: "layout", docH: 400, main: { x: 0, y: 0, w: 100, h: 400 }, nodes: [n("a", "", 0), n("b", "", 60), { id: "h", k: "n", t: "heading", p: "b", x: 0, y: 60, w: 100, h: 20 }] });
  dom.deliver(host, { hm: 2, type: "select", id: "h", k: "n", shift: false, ctrl: false });
  dom.deliver(host, { hm: 2, type: "hover", id: "a", k: "n" });
  await new Promise((r) => setTimeout(r, 150)); // the chrome is a lazy chunk
  const plus = [];
  let layer = null;
  const walk = (e) => { if (e.attrs?.["data-hm-pe-plus"] !== undefined) plus.push(e); if (e.attrs?.["data-hm-pe-pluses"] !== undefined) layer = e; (e.children ?? []).forEach(walk); };
  walk(canvas.stage);
  assert.ok(plus.length > 0, "there are '+' buttons");
  assert.ok(plus.every((b) => b._pt.parent !== ""), "no page-level '+': the Add section lines replace them");
  assert.ok(plus.every((b) => b.attrs["data-show"] === "sel" || b.attrs["data-show"] === "hover"), "all visible");
  dom.deliver(host, { hm: 2, type: "selection", id: "h", k: "n", prop: "html", rect: { x: 1, y: 1, w: 5, h: 5 }, marks: [] });
  assert.equal(layer.hidden, true, "no '+' layer while typing");
  delete globalThis.requestAnimationFrame;
});

test("a top-level container hugging its child keeps a '+' before and after it: page-level points never crowd them out", async () => {
  globalThis.requestAnimationFrame = () => {};
  const { host, canvas } = rig({ nodeLabel: (id, _k, t) => t, onAdd() {} });
  dom.deliver(host, { hm: 2, type: "layout", docH: 400, main: { x: 0, y: 0, w: 100, h: 400 }, nodes: [
    { id: "c", k: "n", t: "container", p: "", x: 0, y: 0, w: 100, h: 24, c: 1, dir: "column" },
    { id: "t", k: "n", t: "text", p: "c", x: 0, y: 0, w: 100, h: 24 },
  ] });
  dom.deliver(host, { hm: 2, type: "select", id: "t", k: "n", shift: false, ctrl: false });
  await new Promise((r) => setTimeout(r, 150)); // the chrome is a lazy chunk
  const plus = [];
  const walk = (e) => { if (e.attrs?.["data-hm-pe-plus"] !== undefined) plus.push(e); (e.children ?? []).forEach(walk); };
  walk(canvas.stage);
  const labels = plus.map((b) => b.attrs["aria-label"]);
  assert.ok(labels.includes("Add before text"), labels.join("|"));
  assert.ok(labels.includes("Add after text"), labels.join("|"));
  const top = (l) => plus.find((b) => b.attrs["aria-label"] === l).style.top;
  assert.equal(top("Add before text"), "0px");
  assert.equal(top("Add after text"), "24px");
  assert.ok(plus.every((b) => b._pt.parent !== ""));
  delete globalThis.requestAnimationFrame;
});

test("the toolbar: parent, move, duplicate, make component, hide, delete, more; the tab stop lands on the first enabled button; Hide turns into Show", async () => {
  globalThis.requestAnimationFrame = () => {};
  let hidden = false;
  const acted = [];
  const state = () => ({ name: "Columns", parentId: "", parentName: "", canUp: false, canDown: true, hidden });
  const { host, canvas } = rig({ nodeLabel: (id, _k, t) => t, onAction: (a) => acted.push(a), isHidden: () => hidden, toolbarState: state });
  dom.deliver(host, { hm: 2, type: "layout", docH: 400, main: { x: 0, y: 0, w: 100, h: 400 }, nodes: [{ id: "top", k: "n", t: "columns", p: "", x: 0, y: 0, w: 100, h: 20 }] });
  dom.deliver(host, { hm: 2, type: "select", id: "top", k: "n", shift: false, ctrl: false });
  await new Promise((r) => setTimeout(r, 150));
  const btn = {};
  let bar = null;
  const walk = (e) => { if (e.attrs?.["data-act"]) btn[e.attrs["data-act"]] = e; if (e.attrs?.["data-hm-pe-toolbar"] !== undefined) bar = e; (e.children ?? []).forEach(walk); };
  walk(canvas.stage);
  assert.deepEqual(Object.keys(btn).sort(), ["duplicate", "mkcomp", "more", "movedown", "moveup", "parent", "remove", "togglehide"]);
  assert.ok(btn.mkcomp.hidden || btn.mkcomp.hasAttribute("hidden"), "Make component is hidden without canMake");
  assert.ok(btn.moveup.hasAttribute("disabled"), "a first element cannot move up");
  assert.ok(btn.parent.hasAttribute("disabled"), "a top-level element has no parent to select");
  assert.equal(btn.parent.children.at(-1).hidden, true, "and the chip shows no parent");
  const stops = Object.values(btn).filter((b) => b.attrs.tabindex === "0");
  assert.equal(stops.length, 1, "one tab stop");
  assert.ok(!stops[0].hasAttribute("disabled"), "and it is not a disabled one");
  assert.equal(btn.movedown.attrs.tabindex, "0", "the first enabled button");
  assert.equal(btn.togglehide.attrs["aria-label"], "Hide on this device");
  for (const b of Object.values(btn).filter((x) => x.attrs["data-act"] !== "parent")) assert.equal(b.attrs.title, b.attrs["aria-label"], `${b.attrs["data-act"]}: an icon-only button names itself on hover`);
  bar.listeners.click[0]({ target: { closest: () => btn.duplicate } });
  assert.deepEqual(acted, ["duplicate"]);
  hidden = true;
  dom.deliver(host, { hm: 2, type: "hover", id: "top", k: "n" }); // any repaint
  dom.deliver(host, { hm: 2, type: "select", id: "top", k: "n", shift: false, ctrl: false });
  canvas.setDevice("md");
  assert.equal(btn.togglehide.attrs["aria-label"], "Show on this device");
  assert.equal(btn.togglehide.attrs.title, "Show on this device", "the title follows the label");
  delete globalThis.requestAnimationFrame;
});

test("the strip carries no device band label (the inspector context line shows the device)", async () => {
  const { mountStrip } = await import(new URL("../../../backend/web/admin/js/canvas/chrome.js", import.meta.url));
  let strip = null;
  const stage = { parentElement: { insertBefore: (e) => (strip = e) }, parentNode: null };
  const canvas = { device: "md", selectedId: null, nodeChain: () => [], zoom: "fit", viewport: 1280, scale: 1, setInset() {}, stage };
  mountStrip(canvas, {});
  assert.ok(!strip.children.some((c) => c.attrs.class === "hm-pe__bandlabel"), "no band label element");
});

test("a selected element carries its mono name tag and no corner squares; a field outline carries neither", () => {
  const { host, canvas } = rig({ nodeLabel: (_id, _k, t) => `Label ${t}`, sectionLabel: () => "Hero" });
  const box = { x: 0, y: 0, w: 100, h: 20 };
  const layout = (field) => ({ hm: 2, type: "layout", docH: 400, main: { x: 0, y: 0, w: 100, h: 400 }, nodes: [{ id: "s1", k: "s", t: "section", p: "", ...box }, { id: "h1", k: "n", t: "heading", p: "s1", ...box }], ...(field && { field }) });
  const outline = (cls) => { let hit = null; const walk = (e) => { if (e.attrs?.class === cls) hit = e; (e.children ?? []).forEach(walk); }; walk(host); return hit; };
  dom.deliver(host, layout());
  dom.deliver(host, { hm: 2, type: "select", id: "h1", k: "n", shift: false, ctrl: false });
  const kids = outline("hm-pe__outline").children;
  assert.equal(kids.filter((c) => c.attrs.class === "hm-pe__hdl").length, 0);
  const tag = kids.find((c) => c.attrs.class === "hm-pe__tag hm-pe__tag--sel");
  assert.equal(tag.textContent, "Label heading");
  canvas.setSelectedNode("s1", { sel: "section" });
  canvas.setSelectedField({ sel: "section", key: "s1", paths: ["eyebrow"] });
  dom.deliver(host, layout({ x: 5, y: 6, w: 40, h: 8 }));
  assert.equal(outline("hm-pe__outline hm-pe__outline--field").children.length, 0);
});

test("a selected field is outlined by its reported box in place of the section; no box keeps the section outline", () => {
  const { host, canvas, frame } = rig();
  const box = { x: 0, y: 0, w: 100, h: 20 };
  const layout = (field) => ({ hm: 2, type: "layout", docH: 400, main: { x: 0, y: 0, w: 100, h: 400 }, nodes: [{ id: "s1", k: "s", t: "section", p: "", ...box }], ...(field && { field }) });
  const outlines = () => {
    const out = [];
    const walk = (e) => { if (e.attrs?.["data-hm-pe-outline"] !== undefined) out.push(e); (e.children ?? []).forEach(walk); };
    walk(host);
    return out;
  };
  const classes = () => outlines().map((o) => o.attrs.class);
  canvas.setSelectedNode("s1", { sel: "section" });
  dom.deliver(host, layout());
  assert.deepEqual(classes(), ["hm-pe__outline"]);
  const before = frame.posted.length;
  canvas.setSelectedField({ sel: "section", key: "s1", paths: ["eyebrow", "kicker"] });
  assert.deepEqual(frame.posted.slice(before), [{ hm: 2, type: "field", sel: "section", key: "s1", paths: ["eyebrow", "kicker"] }]);
  dom.deliver(host, layout({ x: 5, y: 6, w: 40, h: 8 }));
  assert.deepEqual(classes(), ["hm-pe__outline hm-pe__outline--field"], "the field outline replaces the section's");
  dom.deliver(host, layout()); // the theme marks nothing for it
  assert.deepEqual(classes(), ["hm-pe__outline"], "fallback to the section outline");
  dom.deliver(host, layout({ x: 5, y: 6, w: 40, h: 8 }));
  canvas.setSelectedField(null);
  assert.deepEqual(frame.posted.at(-1), { hm: 2, type: "field", sel: "section", key: "s1", paths: null });
  assert.deepEqual(classes(), ["hm-pe__outline"], "cleared");
});

test("a split message reaches onSplit; edit() can ask for the caret at the start", () => {
  const calls = [];
  const { host, canvas, frame } = rig({ onSplit: (...a) => calls.push(a) });
  dom.deliver(host, { hm: 2, type: "split", id: "a2", k: "n", prop: "html", before: "a", after: "<em>b</em>" });
  assert.deepEqual(calls, [["a2", "html", "a", "<em>b</em>"]]);
  const before = frame.posted.length;
  canvas.edit("a2", "node", { caret: "start" });
  assert.deepEqual(frame.posted.slice(before), [{ hm: 2, type: "edit", sel: "node", key: "a2", caret: "start" }]);
});

test("clearing the selection tells the frame to deselect", () => {
  const { canvas, frame } = rig();
  canvas.setSelectedNode("a2", { sel: "node" });
  const before = frame.posted.length;
  canvas.setSelectedNode(null);
  assert.deepEqual(frame.posted.slice(before), [{ hm: 2, type: "deselect" }]);
});

test("reveal flashes a just-inserted node once, when a layout holds it", () => {
  const { host, canvas } = rig();
  const flashes = () => { const out = []; const walk = (e) => { if (e.attrs?.class === "hm-pe__flash") out.push(e); (e.children ?? []).forEach(walk); }; walk(host); return out; };
  const layoutWith = (...ids) => ({ hm: 2, type: "layout", docH: 400, main: { x: 0, y: 0, w: 100, h: 400 }, nodes: [{ id: "s1", k: "s", t: "section", p: "", x: 0, y: 0, w: 100, h: 400 }, ...ids.map((id, i) => ({ id, k: "n", t: "text", p: "s1", x: 10, y: 20 * (i + 1), w: 50, h: 18 }))] });
  dom.deliver(host, layoutWith());
  canvas.reveal("h9");
  assert.equal(flashes().length, 0, "the layout does not hold it yet");
  dom.deliver(host, layoutWith("h9"));
  assert.equal(flashes().length, 1);
  const s = flashes()[0].style.cssText;
  assert.match(s, new RegExp(`left:${10 * canvas.scale}px`));
  assert.match(s, new RegExp(`width:${50 * canvas.scale}px`));
  dom.deliver(host, layoutWith("h9"));
  assert.equal(flashes().length, 1, "once");
});

test("reveal scrolls smoothly, but jumps when the user prefers reduced motion", () => {
  const was = globalThis.matchMedia;
  try {
    const behaviours = [];
    for (const reduce of [false, true]) {
      globalThis.matchMedia = (q) => ({ matches: reduce && q.includes("prefers-reduced-motion") });
      const { host, canvas } = rig();
      host.clientHeight = 100;
      host.scrollTop = 0;
      host.scrollTo = (o) => behaviours.push(o.behavior);
      dom.deliver(host, { hm: 2, type: "layout", docH: 900, main: { x: 0, y: 0, w: 100, h: 900 }, nodes: [{ id: "s1", k: "s", t: "section", p: "", x: 0, y: 0, w: 100, h: 900 }, { id: "h9", k: "n", t: "text", p: "s1", x: 10, y: 700, w: 50, h: 18 }] });
      canvas.reveal("h9");
      dom.deliver(host, { hm: 2, type: "layout", docH: 900, main: { x: 0, y: 0, w: 100, h: 900 }, nodes: [{ id: "s1", k: "s", t: "section", p: "", x: 0, y: 0, w: 100, h: 900 }, { id: "h9", k: "n", t: "text", p: "s1", x: 10, y: 700, w: 50, h: 18 }] });
    }
    assert.deepEqual(behaviours, ["smooth", "auto"]);
  } finally {
    globalThis.matchMedia = was;
  }
});
