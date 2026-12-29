// screen.js is wired to the DOM and has no unit harness: these are source guards for wiring that a review found wrong.
// The behaviour behind them is tested where it lives (palette docPos/posValid, store ownsText).
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { spawnSync } from "node:child_process";

const src = readFileSync(new URL("../../../backend/web/admin/js/builder/screen.js", import.meta.url), "utf8");

test("the formatting bar does not wait for the elementsettings chunk", () => {
  assert.doesNotMatch(src, /Promise\.all\(\[[^\]]*fmtbar[^\]]*elementsettings/);
  assert.match(src, /linkPages \? linkPages\(/);
});

test("Enter (edittext) goes through ownsText, and a '+' that cannot be placed is refused", () => {
  const i = src.indexOf('case "edittext"');
  assert.match(src.slice(i, i + 200), /ownsText\(n\)/);
  assert.match(src, /const pos = docPos\(st\.doc, pt\);\s*if \(pos\) addAt\(pos, btn\);\s*else announce\(/);
});

test("the canvas toolbar's moves act on the whole section (moveSubject via selectionInfo), and its parent goes through onCrumb", () => {
  assert.match(src, /moveOp\(st\.doc, selectionInfo\(st\.doc, selected\)\?\.subject \?\? selected, action/);
  assert.match(src, /moveOp\(st\.doc, info\.subject, a, boot\.kinds\)/);
  assert.match(src, /onCrumb: \(id\) => select\(/);
});

test("toolbar Delete, Duplicate and Hide act on the same node as Move: the collapsed section's container", () => {
  const body = (name) => src.slice(src.indexOf(`function ${name}(`), src.indexOf("\n  }\n", src.indexOf(`function ${name}(`)));
  assert.match(body("removeSelected"), /selectionInfo\(st\.doc, selected\)\?\.subject \?\? selected/);
  assert.match(body("duplicateSelected"), /selectionInfo\(st\.doc, selected\)\?\.subject \?\? selected/);
  assert.doesNotMatch(body("removeSelected") + body("duplicateSelected"), /moveSubject/);
  assert.match(src, /const isHiddenAt = \(id\) => \{\s*const n = find\(st\.doc, hideTarget\(st\.doc, id, device\) \?\? id\)/);
});

test("Insert after lives in the More menu: dispatch opens the picker at the selection's index + 1, and no dead onAddAfter handler is left", () => {
  assert.doesNotMatch(src, /onAddAfter/);
  const i = src.indexOf('case "addafter"');
  assert.ok(i > 0, "no addafter case in dispatch");
  assert.match(src.slice(i, i + 400), /locate\(st\.doc, selectionInfo\(st\.doc, selected\)\?\.subject \?\? selected\)[\s\S]*addAt\(\{ parent: l\.parentId, index: l\.index \+ 1 \}/);
});

test("builder-inline-blur.mjs (it saves and publishes) refuses a non-loopback BASE unless opted in", () => {
  const script = new URL("../builder-inline-blur.mjs", import.meta.url);
  const run = (env) => spawnSync(process.execPath, [script.pathname], { env: { ...process.env, BASE: "https://qa.example.invalid", ...env }, encoding: "utf8", timeout: 20000 });
  const r = run({ QA_ALLOW_REMOTE_SAVE: "" });
  assert.equal(r.status, 2, r.stderr);
  assert.match(r.stderr, /refusing to run against https:\/\/qa\.example\.invalid/);
  assert.doesNotMatch(readFileSync(script, "utf8"), /ws1/);
});

test("a refused Alt+Up/Down in the Navigator still reaches moveSelected, which announces why", () => {
  assert.match(src, /!acts\(action\) && !\(inTree && \(action === "moveup" \|\| action === "movedown"\)\)/);
  assert.match(src, /perform\(action, false, tr\)/);
  assert.match(src, /if \(!op\) return announce\(tx\(bsT\(\), "admin\.js\.bs_cannot_move", "It cannot move further that way"\)\)/);
});

test("the Fit menu drives the canvas zoom, the Shortcuts item closes ⋯ before the sheet opens, device buttons keep their icon", () => {
  assert.match(src, /#bs-zoom \[data-zoom\]/);
  assert.match(src, /canvas\.setZoom\(m === "fit" \? "fit" : Number\(m\)\)/);
  assert.match(src, /\[data-hm-bs-keys\]"\)\?\.addEventListener\("click", \(e\) => \{\s*e\.currentTarget\.closest\("\[popover\]"\)\?\.hidePopover\?\.\(\);[^\n]*\n\s*dispatch\("sheet"\)/);
  assert.match(src, /b\.append\(h\("span", \{ class: "hm-bs__dlong" \}/);
  assert.doesNotMatch(src, /b\.replaceChildren\(h\("span", \{ class: "hm-bs__dlong"/);
  assert.match(src, /nodeType === 3\)\.forEach\(\(n\) => n\.remove\(\)\)[^\n]*\n\s*b\.append\(h\("span", \{ class: "hm-bs__dlong"/); // the template's own label text goes: no doubled name
});

test('"/" opens the section popover with a selection and falls back to the Insert tab on a phone or with none', () => {
  const i = src.indexOf("function openSlash()");
  assert.match(src.slice(i, i + 200), /if \(dock\.stacked\(\) \|\| !selected\) return showAdd\(\);/);
  assert.match(src, /case "slash":\s*return openSlash\(\);/);
  assert.match(src, /case "palette":\s*return showAdd\(\);/);
  assert.match(src, /onPick: \(item\) => insertFrom\(item, \{\}\)/); // a section item lands after the selected section (sectionPoint)
});

test("inserting says Insert in history labels and announcements (the Add section line, pill and footer keep their name)", () => {
  assert.doesNotMatch(src, /label: "Add"|label: `Add |announce\(`Added |use Add after/);
  assert.match(src, /label: "Insert"/);
  assert.match(src, /label: tx\(bsT\(\), "admin\.js\.bs_hl_insert", "Insert \{name\}", \{ name: item\.name \}\)/);
});

test("a section insert opens its Content tab before select(): insertItem (component, not keepOpen) and drop (component)", () => {
  const ins = src.slice(src.indexOf("function insertItem("), src.indexOf("function drop("));
  assert.match(ins, /if \(item\.kind === "component" && !keepOpen\) inspector\.openContent\(node\.id\);[^\n]*\n\s*select\(node\.id\);/);
  const drp = src.slice(src.indexOf("function drop("), src.indexOf("function frameRef("));
  assert.match(drp, /if \(spec\.node\.t === "component"\) inspector\.openContent\(spec\.node\.id\);\s*select\(spec\.node\.id\);/);
});

test("quiet follows the edit that ended: a fresh pick elsewhere that ended it leaves single keys on", () => {
  const i = src.indexOf("onNodeTextEnd:");
  assert.match(src.slice(i, i + 120), /quiet = selected === id;/);
});

test("a split's programmatic select keeps quiet on, so keys that outrun the handover reach no shortcut", () => {
  assert.match(src, /mountInline\(\{[^}]*select: \(id\) => \(select\(id\), \(quiet = true\)\)/);
});

test("the post-insert edit keeps the reveal but never takes focus the user has moved or pressed away from (and does not need the clicked tile, which the palette repaint detaches)", () => {
  const i = src.indexOf("function afterInsert(");
  const body = src.slice(i, src.indexOf("\n  }\n", i));
  assert.doesNotMatch(body, /activeElement === from|const from =/);
  assert.match(body, /addEventListener\("pointerdown", touch, true\)/);
  assert.match(body, /addEventListener\("keydown", touch, true\)/);
  assert.match(body, /removeEventListener\("pointerdown", touch, true\)/);
  assert.match(body, /removeEventListener\("keydown", touch, true\)/);
  assert.match(body, /\.finally\(disarm\)/);
  assert.match(body, /a === document\.body \|\| !!a\.closest\("\[data-hm-bs-palette\]"\) \|\| !a\.closest\("input, textarea, select, button, \[contenteditable\]"\)/);
  assert.match(body, /canvas\.reveal\(key\);\s*if \(edit && !touched && focusFree\(\) && /);
});
