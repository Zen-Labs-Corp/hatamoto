// The Insert tab on a fresh draft: click or drag hint, where a layout lands, the scroll and flash after a click, the click-to-edit
// start of a Text, and the light selection chrome (no corner handles, the toolbar clear of the outline and gone while typing,
// padding handles only over the padding, the size badge only mid-drag).
//   C1  every tile has a pointer cursor and the hint reads "Click to add, or drag onto the page"
//   C2  a Container click with a Text selected lands after its section, not inside it; inside an empty selected container
//   C3  an insert below the fold scrolls into view and flashes; C3-edit: a clicked Text starts editing with "Text" selected
//   C4  no corner handles or size badge at rest, the toolbar clear of the outline and hidden while typing, padding handles
//       resting until the pointer is over the padding, the badge only during a padding drag, Escape cancels it
// Local only (run-local.sh builds a throwaway instance; the draft is deleted at the end, nothing else is saved):
//   PG_BIN=<pg bin dir> bash scripts/admin-qa/run-local.sh builder-insert-tab.mjs
// Env: QA_SHOTS = directory for screenshots (optional). Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";
import { launch, newSession, base, admin } from "./lib.mjs";

const SHOTS = process.env.QA_SHOTS || "";
if (SHOTS) fs.mkdirSync(SHOTS, { recursive: true });
const b = await launch("chromium");
const p = await newSession(b, { theme: "light", width: 1440, bypassCSP: true });
const settle = (ms = 300) => p.waitForTimeout(ms);
let bad = 0;
const errors = [];
p.on("pageerror", (e) => errors.push(e.message));
p.on("dialog", (d) => d.accept().catch(() => {}));
const shot = async (name) => { if (SHOTS) await p.screenshot({ path: path.join(SHOTS, name) }); };

async function check(name, fn) {
  try { console.log(`ok   ${name}: ${await fn()}`); }
  catch (e) {
    bad++; console.log(`FAIL ${name}: ${String(e.message || e).split("\n").slice(0, process.env.QA_VERBOSE ? 30 : 1).join(" | ")}`);
    await p.mouse.up().catch(() => {});
    for (let i = 0; i < 2; i++) { await p.keyboard.press("Escape").catch(() => {}); await settle(200); }
  }
}
const need = (ok, msg) => { if (!ok) throw new Error(msg); };

const TREE = '[data-hm-bs-tree] [role="treeitem"]';
const doc = () => p.evaluate(() => window.__hmBuilder.doc());
const tops = async () => (await doc()).nodes;
const flat = (ns) => ns.flatMap((n) => [n, ...flat(n.c ?? [])]);
const all = async () => flat(await tops());
const selected = () => p.evaluate(() => window.__hmBuilder.selected());
const row = (id) => p.locator(`${TREE}[data-id="${id}"]`);
const tile = (k) => p.locator(`[data-hm-bs-palette] [data-pal="${k}"]`).first();
const showTab = async (t) => { await p.locator(`[data-hm-bs-ltab="${t}"]`).first().click(); await settle(300); };
async function frame() {
  for (const f of p.frames()) {
    if (f === p.mainFrame() || f.url() === "about:blank") continue;
    if (await (await f.frameElement()).isVisible()) return f;
  }
  throw new Error("no visible canvas frame");
}
// The canvas pane that scrolls: the nearest scrollable ancestor of the frame.
const scrollerOf = async () => {
  const fe = await (await frame()).frameElement();
  return fe.evaluateHandle((e) => { for (let n = e.parentElement; n; n = n.parentElement) { const o = getComputedStyle(n).overflowY; if ((o === "auto" || o === "scroll") && n.scrollHeight > n.clientHeight) return n; } return document.scrollingElement; });
};
const paneRect = async () => (await scrollerOf()).evaluate((e) => { const r = e.getBoundingClientRect(); return { y: r.y, h: r.height, x: r.x, w: r.width }; });
const paneTop = async () => { await (await scrollerOf()).evaluate((e) => { e.scrollTop = 0; }); await settle(300); };
// A node's element box, in page coordinates (no scrolling: the point is where it already is).
async function boxOf(id, self = false) {
  const f = await frame();
  const r = await f.evaluate(([nid, own]) => {
    const n = document.querySelector(`[data-hm-node="${nid}"]`);
    if (!n) return null;
    const e = own || n.matches("[data-hm-prop]") ? n : n.querySelector("[data-hm-prop]") || n;
    const bb = e.getBoundingClientRect(), c = getComputedStyle(n);
    return { x: bb.x, y: bb.y, w: bb.width, h: bb.height, pt: parseFloat(c.paddingTop) || 0, innerW: innerWidth };
  }, [id, self]);
  if (!r) return null;
  const box = await (await f.frameElement()).boundingBox();
  const k = box.width / r.innerW;
  return { x: box.x + r.x * k, y: box.y + r.y * k, w: r.w * k, h: r.h * k, pt: r.pt * k };
}
const inside = (bx, pr) => bx.y >= pr.y - 1 && bx.y + bx.h <= pr.y + pr.h + 1;
const rect = (loc) => loc.first().evaluate((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; });
const overlap = (a, c) => a.x < c.x + c.w && c.x < a.x + a.w && a.y < c.y + c.h && c.y < a.y + a.h;
const editable = async (id) => (await frame()).evaluate((nid) => { const n = document.querySelector(`[data-hm-node="${nid}"]`); const e = n && (n.matches("[data-hm-prop]") ? n : n.querySelector("[data-hm-prop]")); return !!e && e.hasAttribute("contenteditable"); }, id);
const pick = async (id) => { await showTab("nav"); await row(id).click(); await settle(600); need((await selected()) === id, `could not select ${id}`); };
const insertAt = (pos, what) => p.evaluate(([a, w]) => window.__hmBuilder.insertAt(a, w), [pos, what]);

// A fresh draft through the real form route; deleted at the end.
await p.goto(`${base}${admin}/entities`);
const token = await p.evaluate(() => document.querySelector("#create-menu input[name=_csrf]").value);
const durl = await p.evaluate(async ([a, t]) => (await fetch(`${a}/entities/drafts`, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: t, type: "page" }) })).url, [admin, token]);
const draft = durl.match(/entities\/([0-9a-f-]{36})/)?.[1];
if (!draft) { console.log(`FAIL no draft made: ${durl}`); process.exit(1); }
async function cleanup() {
  await p.goto(`${base}${admin}/entities`).catch(() => {});
  const t = await p.evaluate(() => document.querySelector("#create-menu input[name=_csrf]")?.value).catch(() => null);
  if (t) await p.evaluate(async ([a, i, c]) => { await fetch(`${a}/entities/${i}/delete`, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: c }) }); }, [admin, draft, t]).catch(() => {});
}
try {
  await p.goto(`${base}${admin}/entities/${draft}/edit?qa=1`, { waitUntil: "load" });
  await p.waitForFunction(() => !!window.__hmBuilder, null, { timeout: 15000 });
  await settle(1500);
  await showTab("add");

  await check("C1: tiles show a pointer cursor and the hint says click or drag", async () => {
    const cursors = await p.locator("[data-hm-bs-palette] .hm-bs-pal__item").evaluateAll((es) => es.map((e) => getComputedStyle(e).cursor));
    need(cursors.length > 0, "no tiles");
    need(cursors.every((c) => c === "pointer"), `cursors ${[...new Set(cursors)]}`);
    const hint = p.locator("[data-hm-bs-pal-hint]").first();
    need(await hint.isVisible(), "the hint is not visible");
    const text = (await hint.textContent()).trim();
    need(text === "Click to add, or drag onto the page", `hint "${text}"`);
    return `${cursors.length} tiles, "${text}"`;
  });

  let A, B;
  await check("C2: a layout lands after the selected section, inside only an empty selected container", async () => {
    await tile("container").click(); await settle(1200);
    A = (await tops()).find((n) => n.t === "container");
    need(A, "no container inserted");
    await showTab("add");
    await tile("text").click(); await settle(1200);
    await showTab("nav"); // a click on a Text tile may leave the frame editing: a host click ends it
    need((await all()).filter((n) => n.t === "text").length === 1, "no text inserted");
    need(((await tops()).find((n) => n.id === A.id).c ?? []).some((n) => n.t === "text"), "the Text did not go into the container");
    const inner = JSON.stringify((await tops()).find((n) => n.id === A.id));
    await pick(A.id);
    await showTab("add");
    await tile("container").click(); await settle(1200);
    const ts = (await tops()).filter((n) => n.t === "container");
    need(ts.length === 2, `${ts.length} top-level containers, want 2`);
    need(JSON.stringify(ts.find((n) => n.id === A.id)) === inner, "the first container changed");
    B = ts.find((n) => n.id !== A.id);
    need((await selected()) === B.id, "the new container is not selected");
    need(!(B.c ?? []).length, "the new container is not empty");
    await showTab("add");
    await tile("container").click(); await settle(1200);
    const nb = (await tops()).find((n) => n.id === B.id);
    need((nb.c ?? []).some((n) => n.t === "container") && (await tops()).filter((n) => n.t === "container").length === 2, "an empty selected container did not take the new container");
    return "after the section, then nested in the empty one";
  });

  let longIds = [];
  await check("C3: a click below the fold scrolls the new node into view and flashes it", async () => {
    // A long page by the builder's own insert (no reveal, no edit): headings, then a Text last.
    const last = (await tops())[0];
    const n0 = (last.c ?? []).length;
    for (let i = 0; i < 22; i++) await insertAt({ parent: A.id, index: n0 + i }, "heading");
    await insertAt({ parent: A.id, index: n0 + 22 }, "text");
    await settle(2000);
    const A2 = (await tops()).find((n) => n.id === A.id);
    const lastText = A2.c[A2.c.length - 1];
    need(lastText.t === "text", "the last child is not a Text");
    longIds = A2.c.map((n) => n.id);
    await pick(lastText.id);
    await paneTop();
    const pr = await paneRect();
    const bx = await boxOf(lastText.id);
    need(bx && !inside(bx, pr), `precondition: the selected block is already in view (${JSON.stringify(bx)} in ${JSON.stringify(pr)})`);
    await p.evaluate(() => { window.__flashSeen = 0; new MutationObserver((ms) => { for (const m of ms) for (const n of m.addedNodes) if (n.nodeType === 1 && (n.hasAttribute("data-hm-pe-flash") || n.querySelector?.("[data-hm-pe-flash]"))) window.__flashSeen++; }).observe(document.body, { childList: true, subtree: true }); });
    await showTab("add");
    await tile("text").click();
    await p.waitForFunction((n) => window.__hmBuilder.doc().nodes && JSON.stringify(window.__hmBuilder.doc()).split('"t":"text"').length - 1 > n, 1, { timeout: 5000 });
    const sib = (await tops()).find((n) => n.id === A.id).c;
    const at = sib.findIndex((n) => n.id === lastText.id);
    const added = sib[at + 1];
    need(added && added.t === "text" && added.id !== lastText.id, "the new Text is not the next sibling of the selection");
    need((await selected()) === added.id, "the new Text is not selected");
    let seen = false;
    for (let t = 0; t < 30 && !seen; t++) { await settle(100); const bb = await boxOf(added.id); seen = !!bb && inside(bb, await paneRect()); }
    need(seen, "the new node never came into view");
    need((await p.evaluate(() => window.__flashSeen)) > 0, "no flash was shown");
    await shot("insert-reveal.png");
    return "in view within 3 s, flash seen";
  });

  await check("C3-edit: a clicked Text starts editing with its placeholder selected", async () => {
    const id = await selected();
    const n = (await all()).find((x) => x.id === id);
    need(n && n.t === "text", "the selection is not the new Text");
    for (let t = 0; t < 20 && !(await editable(id)); t++) await settle(150);
    need(await editable(id), "the frame is not editing the new Text");
    const f = await frame();
    const selText = await f.evaluate(() => document.getSelection().toString());
    need(selText === "Text", `frame selection "${selText}"`);
    await p.keyboard.type("Hello");
    await settle(300);
    await showTab("nav"); // a host click ends the edit
    await settle(800);
    const after = (await all()).find((x) => x.id === id);
    need(after.p?.text === "Hello", `text is "${after.p?.text}"`);
    return 'typed over "Text": Hello';
  });

  await check("C4: light selection chrome", async () => {
    const out = [];
    const barOn = p.locator("[data-hm-pe-toolbar]:not([hidden])");
    // A Text mid-page, then one at the top of the pane.
    const mid = longIds[Math.floor(longIds.length / 2)];
    for (const [label, id, top] of [["mid-page", mid, false], ["pane top", longIds[0], true]]) {
      await pick(id);
      if (top) { await paneTop(); await p.keyboard.press("Escape"); await settle(300); await pick(id).catch(() => {}); await paneTop(); }
      await settle(500);
      need((await p.locator(".hm-pe__hdl").count()) === 0, `${label}: corner handles are drawn`);
      need((await p.locator("[data-hm-pe-size]:not([hidden])").count()) === 0, `${label}: the size badge shows at rest`);
      need((await barOn.count()) === 1, `${label}: the toolbar is not visible`);
      const tb = await rect(barOn), ol = await rect(p.locator("[data-hm-pe-outline]:not(.hm-pe__outline--member)"));
      need(!overlap(tb, ol), `${label}: the toolbar (${JSON.stringify(tb)}) overlaps the outline (${JSON.stringify(ol)})`);
      out.push(label + (top ? ` (toolbar ${tb.y > ol.y ? "below" : "above"})` : ""));
    }
    // Typing hides the toolbar.
    await pick(longIds[longIds.indexOf(mid) - 1]); // a click on an already selected text would start the edit: select the one above first (its toolbar floats over the one before it)
    let mb = await boxOf(mid); // the pane scrolls smoothly to the selection: click once it has stopped
    for (let t = 0; t < 20; t++) { await settle(250); const nb = await boxOf(mid); const still = Math.abs(nb.y - mb.y) < 0.5; mb = nb; if (still) break; }
    const tr = await (await frame()).evaluate((i) => { const n = document.querySelector(`[data-hm-node="${i}"]`); const e = n.matches("[data-hm-prop]") ? n : n.querySelector("[data-hm-prop]"); const g = document.createRange(); g.selectNodeContents(e); const r = g.getBoundingClientRect(); return { x: r.x + r.width / 2, y: r.y + r.height / 2, w: innerWidth }; }, mid);
    const fb = await (await (await frame()).frameElement()).boundingBox();
    await p.mouse.click(fb.x + tr.x * (fb.width / tr.w), fb.y + tr.y * (fb.width / tr.w)); // a click on the frame selects; Enter there starts the edit
    await settle(400);
    await p.keyboard.press("Enter");
    for (let t = 0; t < 20 && !(await editable(mid)); t++) await settle(150);
    need(await editable(mid), "Enter did not start editing");
    await settle(300);
    need((await barOn.count()) === 0, "the element toolbar shows while typing");
    await p.keyboard.press("Escape");
    await settle(400);
    out.push("hidden while typing");
    return out.join("; ");
  });

  await check("C4: padding handles rest until the pointer is over the padding; the badge shows only mid-drag", async () => {
    // A section of its own, short enough to hover: a Container at the end with a Text.
    const idx = (await tops()).length;
    await insertAt({ parent: "", index: idx }, "container");
    await settle(1000);
    const sec = (await tops())[idx];
    await insertAt({ parent: sec.id, index: 0 }, "text");
    await settle(1500);
    await pick(sec.id);
    await p.locator('[data-hm-bs-panel] [role="tab"]', { hasText: "Design" }).click();
    const field = p.locator('.hm-bs-bm__p input[data-side="top"]').first();
    await field.waitFor({ state: "visible", timeout: 3000 });
    await field.fill("48");
    await field.press("Enter");
    await field.blur(); // a focused or hovered padding field reveals its handle on purpose
    await settle(1200);
    const padh = (side) => p.locator(`[data-hm-pe-padh][data-side="${side}"]`);
    const resting = () => p.locator("[data-hm-pe-padh][data-rest]").count();
    await padh("top").waitFor({ state: "attached", timeout: 3000 });
    await p.mouse.move(5, 5); // off the canvas
    await settle(400);
    need((await resting()) === 4, `${await resting()} of 4 padding handles rest with the pointer off the canvas`);
    for (const side of ["top", "right", "bottom", "left"]) {
      const op = await padh(side).evaluate((e) => getComputedStyle(e).opacity);
      need(op === "0", `the ${side} handle has opacity ${op} at rest`);
    }
    const bx = await boxOf(sec.id, true);
    need(bx && bx.pt > 4, `the section has no top padding to hover (${bx && bx.pt})`);
    const hx = bx.x + bx.w / 2, hy = bx.y + Math.min(bx.pt / 2, bx.h / 4);
    await p.mouse.move(hx - 40, hy + 2);
    for (let i = 0; i < 4; i++) { await p.mouse.move(hx + i * 3, hy); await settle(120); }
    await p.locator("[data-hm-pe-padh]:not([data-rest])").first().waitFor({ state: "attached", timeout: 3000 });
    need((await padh("top").getAttribute("data-rest")) === null, "the top handle still rests over the top padding");
    need((await p.locator("[data-hm-pe-size]:not([hidden])").count()) === 0, "the size badge shows before a drag");
    // Press the top handle and drag 16 px: the badge shows; Escape cancels without a commit.
    const before = JSON.stringify(await tops());
    const hb = await padh("top").boundingBox();
    const x = hb.x + hb.width / 2, y = hb.y + hb.height / 2;
    await p.mouse.move(x, y);
    await p.mouse.down();
    for (let i = 1; i <= 8; i++) await p.mouse.move(x, y + (16 * i) / 8);
    await settle(200);
    need((await p.locator("[data-hm-pe-size]:not([hidden])").count()) === 1, "the size badge is not shown mid-drag");
    await shot("padding-drag.png");
    await p.keyboard.press("Escape");
    await p.mouse.up();
    await settle(400);
    need(JSON.stringify(await tops()) === before, "Escape did not cancel the padding drag");
    need((await p.locator("[data-hm-pe-size]:not([hidden])").count()) === 0, "the size badge stays after Escape");
    return "resting at 0 opacity, awake over the padding, badge only mid-drag, Escape cancels";
  });
} finally {
  await cleanup();
}

if (errors.length) { bad++; console.log("FAIL page errors: " + errors.slice(0, 3).join(" | ")); }
await b.close();
if (bad) { console.log(`builder-insert-tab: ${bad} failed`); process.exit(1); }
console.log("builder-insert-tab: all checks passed");
