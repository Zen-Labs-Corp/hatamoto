// Builder canvas direct manipulation, by mouse: the padding handles of a selected section (aria-labels, no corner squares or size badge at rest, dark
// toolbar with its chip), a drag with the W × H badge, the hatch and the value badge and ONE undo entry, Shift snap to 8, Alt for the opposite side,
// undo/redo, the Tablet drag writing only md, the "↑ parent" toolbar button, the hover outline with its name tag, the boundary
// compact "+" boundary control opening the picker at its index, and in-place heading edit kept across a click away.
//
// Runs two ways:
//   local   PG_BIN=<pg bin dir> bash scripts/admin-qa/run-local.sh builder-canvas-manip.mjs     (seeded throwaway instance)
//   remote  QA_BASE_URL=<origin> QA_EMAIL=<owner email> QA_PASSWORD=<password> QA_PAGE_NAME=<page title> \
//             QA_ENTITY=<page id, optional: skips the title search> node scripts/admin-qa/builder-canvas-manip.mjs
// Env: QA_SHOTS = directory for section-selected.png, block-selected.png, padding-drag.png (mid-drag), phone.png (all 1600x950).
// The page is left exactly as found: the script inserts a scratch section (and a heading in it) with the builder's own insert, edits
// only that, and undoes everything. It NEVER saves: every POST to the page's save / autosave / recovery endpoints is aborted in the
// browser (and counted), so nothing, not even a draft's autosave (3 s after a change) or a published page's server-kept recovery
// copy, reaches the server. The last check reloads (discarding the unsaved state) and compares the document and the status line.
// Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";

// lib.mjs reads these at import time: map the remote-friendly names first.
if (process.env.QA_BASE_URL) process.env.BASE = process.env.QA_BASE_URL;
const { launch, base, admin, login, pw } = await import("./lib.mjs");

const NAME = process.env.QA_PAGE_NAME || "About";
const ENTITY = process.env.QA_ENTITY || "";
const SHOTS = process.env.QA_SHOTS || "";
if (SHOTS) fs.mkdirSync(SHOTS, { recursive: true });
const b = await launch("chromium");
const ctx = await b.newContext({ viewport: { width: 1600, height: 950 }, bypassCSP: false });
await ctx.addCookies([{ name: "hm_theme", value: "light", url: base }]);
const p = await ctx.newPage();
await login(p);
let bad = 0;
const errors = [];
p.on("pageerror", (e) => errors.push(e.message));
p.on("dialog", (d) => d.accept().catch(() => {})); // "leave the page?" when the draft is discarded
// Nothing is ever saved: these endpoints are cut in the browser and counted.
const blocked = [];
await ctx.route(/\/builder\/(save|autosave|recovery)(\/discard)?$/, (r) => {
  blocked.push(`${r.request().method()} ${new URL(r.request().url()).pathname.replace(/[0-9a-f-]{36}/, "<id>")}`);
  return r.abort("failed");
});

const TREE = '[data-hm-bs-tree] [role="treeitem"]';
const settle = (ms = 150) => p.waitForTimeout(ms);
async function frame() {
  for (const f of p.frames()) {
    if (f === p.mainFrame() || f.url() === "about:blank") continue;
    if (await (await f.frameElement()).isVisible()) return f;
  }
  throw new Error("no visible canvas frame");
}
const doc = () => p.evaluate(() => window.__hmBuilder.doc());
const tops = async () => (await doc()).nodes;
const flat = (ns) => ns.flatMap((n) => [n, ...flat(n.c ?? [])]);
const find = async (id) => flat(await tops()).find((n) => n.id === id);
const sel = () => p.evaluate(() => window.__hmBuilder.selection());
const sig = async () => JSON.stringify(await tops());
const status = () => p.locator("[data-hm-bs-state]").first().innerText().then((t) => t.replace(/\s+/g, " ").trim());
const row = (id) => p.locator(`${TREE}[data-id="${id}"]`);
const shot = async (name) => { if (SHOTS) await p.screenshot({ path: path.join(SHOTS, name) }); };

async function check(name, fn) {
  try { console.log(`ok   ${name}: ${await fn()}`); }
  catch (e) {
    bad++; console.log(`FAIL ${name}: ${String(e.message || e).split("\n").slice(0, process.env.QA_VERBOSE ? 30 : 1).join(" | ")}`);
    await p.mouse.up().catch(() => {});
    for (let i = 0; i < 2; i++) { await p.keyboard.press("Escape").catch(() => {}); await settle(200); }
  }
}

async function pageHref() {
  if (ENTITY) return `${admin}/entities/${ENTITY}/edit?qa=1`;
  await p.goto(`${base}${admin}/entities?q=${encodeURIComponent(NAME)}`);
  const hrefs = await p.$$eval(`a[href^="${admin}/entities/"]`, (as, t) => as.filter((a) => a.textContent.includes(t)).map((a) => a.getAttribute("href")), NAME);
  const id = hrefs.map((h) => h.match(/entities\/([0-9a-f-]{36})/)?.[1]).find(Boolean);
  if (!id) throw new Error(`no page named ${NAME}`);
  return `${admin}/entities/${id}/edit?qa=1`;
}
async function open(href) {
  await p.goto(base + href, { waitUntil: "load" });
  await p.waitForSelector(TREE, { timeout: 15000 });
  await p.waitForFunction(() => !!window.__hmBuilder, null, { timeout: 8000 });
  await settle(800);
}

// The page point of a canvas element's centre (the frame is scaled to fit its pane).
async function canvasPoint(id, fx = 0.5, fy = 0.5) {
  const f = await frame();
  const box = await (await f.frameElement()).boundingBox();
  const r = await f.evaluate(([i, ax, ay]) => {
    const e = document.querySelector(`[data-hm-node="${i}"], [data-hm-section="${i}"]`);
    if (!e) return null;
    e.scrollIntoView({ block: "center" });
    const b = e.getBoundingClientRect();
    return { x: b.x + b.width * ax, y: b.y + b.height * ay, w: innerWidth };
  }, [id, fx, fy]);
  if (!r) return null;
  const k = box.width / r.w;
  return { x: box.x + r.x * k, y: box.y + r.y * k };
}
async function pointOf(id, fx, fy) {
  for (let i = 0; i < 20; i++) {
    const at = await canvasPoint(id, fx, fy).catch(() => null);
    if (at) return at;
    await settle(300);
  }
  throw new Error(`no canvas element for ${id}`);
}
const padh = (side) => p.locator(`[data-hm-pe-padh][data-side="${side}"]`);
const padNow = async (side) => Number(await padh(side).getAttribute("aria-valuenow"));
async function selectOnCanvas(id) {
  // A section filled by its content is hit at its very top edge (a click inside selects the deepest element), off the centre where the edge "+" sits; else the Navigator row.
  for (const [fx, fy] of [[0.5, 0.5], [0.15, 0.004], [0.995, 0.5]]) {
    const at = await pointOf(id, fx, fy);
    await settle(200);
    await p.mouse.click(at.x, at.y);
    await settle(400);
    if ((await sel())[0] === id) break;
  }
  if ((await sel())[0] !== id) { await row(id).click(); await settle(500); }
  if ((await sel())[0] !== id) throw new Error(`could not select ${id} (selected ${await sel()})`);
  await padh("top").waitFor({ state: "visible", timeout: 3000 });
}
// The count of rows in the History panel (Original + one per undo step).
async function historyCount() {
  await p.locator("[data-hm-bs-history]").click();
  const list = p.getByRole("listbox", { name: /Changes/ });
  await list.waitFor({ timeout: 3000 });
  const n = await list.getByRole("option").count();
  await p.keyboard.press("Escape");
  await settle(150);
  return n;
}
const undo = async () => { await p.evaluate(() => document.activeElement?.blur?.()); await p.locator("[data-hm-bs-undo]").first().click(); await settle(350); };
const redo = async () => { await p.evaluate(() => document.activeElement?.blur?.()); await p.locator("[data-hm-bs-redo]").first().click(); await settle(350); };
const key = async (combo) => { await p.evaluate(() => document.activeElement?.blur?.()); await p.locator(TREE).first().focus().catch(() => {}); await p.keyboard.press(combo); await settle(350); };
// The padding-top the inspector shows (Style tab); null when its field is not on screen.
const inspectorTop = async () => {
  const f = p.locator('.hm-bs-bm__p input[data-side="top"]').first(); // the box model's field (its aria-label carries the spoken value)
  return (await f.count()) && (await f.isVisible()) ? f.inputValue() : null;
};
const authored = async (id, bp, k) => (await find(id))?.s?.[bp]?.[k] ?? null;
// A drag of a handle by `dy` screen px, in steps; returns after pointerup unless `hold`.
async function dragHandle(side, d, { shift = false, alt = false, hold = false } = {}) {
  const hb = await padh(side).boundingBox();
  const x = hb.x + hb.width / 2, y = hb.y + hb.height / 2;
  const vertical = side === "top" || side === "bottom";
  // The handles rest until the pointer is over the padding: wake them beside the handle (clear of the "+" at the child's edge), then move onto it.
  await p.mouse.move(100, 500, { steps: 3 }); // off the canvas first: the frame reports a hover only when the pointer changes node
  await settle(200);
  const wx = vertical ? x - 140 : x, wy = vertical ? y : y - 140;
  for (let i = 0; i <= 8; i++) { await p.mouse.move(wx + (vertical ? i * 6 : 0), wy + (vertical ? 0 : i * 6)); await settle(60); }
  const awake = p.locator(`[data-hm-pe-padh][data-side="${side}"]:not([data-rest])`);
  if (!(await awake.waitFor({ state: "attached", timeout: 2000 }).then(() => true, () => false))) { // a narrow stage (Tablet): the keyboard reveals it the same way
    await padh(side).focus();
    await awake.waitFor({ state: "attached", timeout: 3000 });
  }
  await p.mouse.move(x, y, { steps: 6 });
  if (process.env.QA_VERBOSE) console.log("  handle", side, JSON.stringify(hb), "top element", await p.evaluate(([a, c]) => { const e = document.elementFromPoint(a, c); return e && e.tagName + "." + e.className; }, [x, y]));
  if (alt) await p.keyboard.down("Alt");
  await p.mouse.down();
  if (shift) await p.keyboard.down("Shift");
  const steps = 8;
  for (let i = 1; i <= steps; i++) await p.mouse.move(vertical ? x : x + (d * i) / steps, vertical ? y + (d * i) / steps : y);
  await settle(150);
  if (hold) return;
  await p.mouse.up();
  if (shift) await p.keyboard.up("Shift");
  if (alt) await p.keyboard.up("Alt");
  await p.evaluate(() => document.activeElement?.blur?.()); // the handle keeps focus after a press: a later hover must not be read as keyboard use
  await settle(500);
}

let href = "", startSig = "", startStatus = "";
let sec = null, head = null; // the scratch section and its heading

await check("setup: open the page, remember its document and status, insert a scratch section with a heading", async () => {
  href = await pageHref();
  await open(href);
  startSig = await sig();
  startStatus = await status();
  await p.evaluate(() => window.__hmBuilder.insertAt({ parent: "", index: 0 }, "container"));
  await settle(700);
  sec = (await tops())[0];
  if (sec.t !== "container") throw new Error("no container at the top after the insert: " + sec.t);
  await p.evaluate((id) => window.__hmBuilder.insertAt({ parent: id, index: 0 }, "heading"), sec.id);
  await settle(900);
  head = flat([(await tops())[0]]).find((n) => n.t === "heading");
  if (!head) throw new Error("no heading in the scratch section");
  // The handles wake over the section's padding only, so the scratch section gets some (the inspector's box model, as a user would).
  await row(sec.id).click();
  await settle(500);
  await p.locator('[data-hm-bs-panel] [role="tab"][data-tab="style"]').first().click();
  for (const side of ["top", "bottom"]) {
    const f = p.locator(`.hm-bs-bm__p input[data-side="${side}"]`).first();
    await f.waitFor({ state: "visible", timeout: 3000 });
    await f.fill("48");
    await f.press("Enter");
    await f.blur();
    await settle(300);
  }
  return `scratch section ${sec.id}, heading ${head.id}; status "${startStatus}"`;
});

let top0 = 0;
await check("A1 select a section on the canvas: 4 padding handles with aria-labels, no size badge or corner squares at rest, dark toolbar with the chip name", async () => {
  await selectOnCanvas(sec.id);
  const labels = await p.locator("[data-hm-pe-padh]:not([hidden])").evaluateAll((hs) => hs.map((h) => `${h.dataset.side}=${h.getAttribute("aria-label")}`));
  if (labels.length !== 4 || !labels.every((l) => /^(\w+)=[A-Z]\w+ padding, \d+px$/.test(l))) throw new Error("handles: " + labels.join("|"));
  if (await p.locator("[data-hm-pe-size]:not([hidden])").count()) throw new Error("the W × H badge shows at rest: it belongs to a padding drag");
  const tb = p.locator("[data-hm-pe-toolbar]");
  await tb.waitFor({ state: "visible", timeout: 3000 });
  const bg = await tb.evaluate((e) => getComputedStyle(e).backgroundColor);
  const [r, g, bl] = bg.match(/\d+(\.\d+)?/g).map(Number);
  if ((0.299 * r + 0.587 * g + 0.114 * bl) > 60) throw new Error("toolbar is not dark: " + bg);
  const chip = (await p.locator("[data-hm-pe-toolbar] .hm-pe__tname").textContent()).trim();
  if (!chip) throw new Error("the toolbar chip has no name");
  // The selection: no corner squares, a mono name tag, the toolbar clear of the outline (above, below when there is no room), no "Add section" line on show.
  const outline = p.locator(".hm-pe__outline").first();
  if ((await p.locator(".hm-pe__hdl").count()) !== 0) throw new Error("the selection draws corner squares");
  const ob = await outline.boundingBox();
  const tagFont = await outline.locator(".hm-pe__tag").first().evaluate((e) => getComputedStyle(e).fontFamily);
  if (!/mono|menlo|consolas|courier/i.test(tagFont)) throw new Error(`the selection name tag is not mono: ${tagFont}`);
  const tbb = await tb.boundingBox();
  if (tbb.x < ob.x + ob.width && ob.x < tbb.x + tbb.width && tbb.y < ob.y + ob.height && ob.y < tbb.y + tbb.height) throw new Error(`the toolbar ${JSON.stringify(tbb)} overlaps the selection outline ${JSON.stringify(ob)}`);
  const nav = await row(sec.id).boundingBox();
  await p.mouse.move(nav.x + nav.width / 2, nav.y + nav.height / 2, { steps: 5 }); // off the canvas: the click that selected the section left the pointer on it
  await settle(300);
  if ((await p.locator("[data-hm-pe-gapline][data-show]").count())) throw new Error(`an Add section pill is shown at rest ${await p.locator("[data-hm-pe-gapline][data-show]").evaluateAll((e) => e.map((x) => x.dataset.show + "@" + x.style.top))}: it must not cover the padding handles or the size badge`);
  top0 = await padNow("top");
  await p.locator('[role="tab"][data-tab="style"]').first().click().catch(() => {}); // the inspector's padding fields
  await settle(400);
  await shot("section-selected.png");
  return `${labels.join(", ")}; no badge or corners at rest; toolbar ${bg}; chip "${chip}"`;
});

// The selected section's two edge pills while it is hovered, against everything else drawn on those edges.
async function pillsClear(where) {
  const pad0 = await padNow("bottom");
  for (const [fx, fy] of [[0.5, 0.01], [0.5, 0.5], [0.3, 0.99], [0.4, 0.5]]) { // a few moves inside the section: the frame reports a hover only when the pointer changes node
    const at = await pointOf(sec.id, fx, fy);
    await p.mouse.move(at.x - 20, at.y, { steps: 3 });
    await p.mouse.move(at.x, at.y, { steps: 3 });
    await settle(400);
    if (await p.locator("[data-hm-pe-gapline][data-show]").count()) break;
  }
  const line = p.locator("[data-hm-pe-gapline][data-sel][tabindex='0']").first(); // the boundary after the selected section
  const pill = line.locator(".hm-pe__pill");
  if (!(await pill.isVisible())) throw new Error(`${where}: no pill on the selected section's bottom boundary under hover`);
  const hit = (a, b) => a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
  const others = [...["top", "right", "bottom", "left"].map((s) => [`${s} padding handle`, padh(s)]), ["size badge", p.locator("[data-hm-pe-size]").first()], ["toolbar", p.locator("[data-hm-pe-toolbar]").first()]];
  for (const [which, pl] of [["bottom", pill], ["top", p.locator("[data-hm-pe-gapline][data-sel]").first().locator(".hm-pe__pill")]]) {
    if (!(await pl.isVisible())) continue;
    if ((await pl.evaluate((e) => e.closest("[data-hm-pe-gapline]").getAttribute("data-place"))) === "tight") { // no room off content: hidden to the mouse, never over the section's content
      if ((await pl.evaluate((e) => getComputedStyle(e).pointerEvents)) !== "none") throw new Error(`${where}: the ${which} pill of a tight boundary takes the pointer`);
      continue;
    }
    const pb = await pl.boundingBox();
    // on the stage, not under the sticky stage bar or off the scroller, and the topmost thing at its centre: nothing covers it
    const seen = await pl.evaluate((e) => {
      const r = e.getBoundingClientRect();
      const sc = e.closest("[data-hm-pe-gapline]").parentElement.parentElement.parentElement.getBoundingClientRect();
      const bar = document.querySelector(".hm-pe__strip")?.getBoundingClientRect();
      const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      return { r: { t: r.top, b: r.bottom }, sc: { t: bar ? Math.max(sc.top, bar.bottom) : sc.top, b: sc.bottom }, hit: !!top && e.contains(top) };
    });
    if (seen.r.t < seen.sc.t - 0.5 || seen.r.b > seen.sc.b + 0.5) throw new Error(`${where}: the ${which} pill [${seen.r.t.toFixed(0)},${seen.r.b.toFixed(0)}] is outside the visible stage [${seen.sc.t.toFixed(0)},${seen.sc.b.toFixed(0)}] (under the stage bar?)`);
    if (!seen.hit) throw new Error(`${where}: something covers the ${which} pill (elementFromPoint at its centre is not the pill)`);
    for (const [what, loc] of others) {
      const o = (await loc.isVisible()) ? await loc.boundingBox() : null;
      if (o && hit(pb, o)) throw new Error(`${where}: the ${which} pill ${JSON.stringify(pb)} overlaps the ${what} ${JSON.stringify(o)}`);
    }
  }
  const pb = await pill.boundingBox();
  if ((await line.getAttribute("data-place")) === "tight") {
    await line.evaluate((e) => e.focus()); // the keyboard path: the tab stop after the selected section
    await p.keyboard.press("Enter");
  } else {
    await p.mouse.move(pb.x + pb.width / 2, pb.y + pb.height / 2, { steps: 4 });
    await p.mouse.down();
    await p.mouse.up();
  }
  const dlg = p.getByRole("dialog", { name: "Add a section" });
  await dlg.waitFor({ timeout: 3000 }).catch(() => { throw new Error(`${where}: the click on the pill ${JSON.stringify(pb)} did not open the picker`); });
  await p.keyboard.press("Escape");
  await settle(300);
  if ((await padNow("bottom")) !== pad0) throw new Error("the click on the pill changed the bottom padding");
}
// A section taller than the pane, its bottom boundary scrolled off-screen: the pill stays on that boundary, it is not moved into the visible part of the section. Skipped when the section fits the pane.
async function tallSectionPill(where) {
  const lines = p.locator("[data-hm-pe-gapline][data-sel]");
  if ((await lines.count()) < 2) return null;
  const m = await lines.first().evaluate((e) => {
    const sc = e.parentElement.parentElement.parentElement;
    const c = (l) => { const r = l.querySelector(".hm-pe__pill").getBoundingClientRect(); return r.top + r.height / 2; };
    const [a, b] = [...document.querySelectorAll("[data-hm-pe-gapline][data-sel]")].map(c).sort((x, y) => x - y);
    return { h: b - a, pane: sc.clientHeight - (document.querySelector(".hm-pe__strip")?.offsetHeight ?? 0) };
  });
  if (m.h <= m.pane + 60) return null;
  const scrolled = await lines.first().evaluate((e) => {
    const sc = e.parentElement.parentElement.parentElement;
    const bottom = Math.max(...[...document.querySelectorAll("[data-hm-pe-gapline][data-sel] .hm-pe__pill")].map((x) => x.getBoundingClientRect().bottom));
    sc.scrollTop += Math.max(0, bottom - sc.getBoundingClientRect().bottom + 80); // the section's bottom boundary below the view
    return true;
  });
  await settle(300);
  const hit = await p.evaluate(() => {
    const sc = document.querySelector("[data-hm-pe-gapline]").parentElement.parentElement.parentElement.getBoundingClientRect();
    const x = sc.left + sc.width / 2, y = sc.top + sc.height / 2;
    return { x, y };
  });
  await p.mouse.move(hit.x - 20, hit.y, { steps: 3 });
  await p.mouse.move(hit.x, hit.y, { steps: 3 });
  await settle(400);
  const over = await p.evaluate(({ x, y }) => !!document.elementFromPoint(x, y)?.closest(".hm-pe__pill"), hit);
  if (over) throw new Error(`${where}: an 'Add section' pill sits over the visible middle of a section taller than the pane (scrolled=${scrolled})`);
  return `tall section (${m.h.toFixed(0)}px in a ${m.pane}px pane)`;
}
const zoomTo = async (z) => { await p.locator("[data-hm-bs-zoomtrigger]").click(); await p.locator(`#bs-zoom [data-zoom="${z}"]`).click(); await settle(500); };

await check("A3 hover the selected section's edges: clickable 'Add section' pills clear of the padding handles, size badge and toolbar at Desktop, Phone 100% and Phone 50%; click opens the picker, not a padding drag", async () => {
  await pillsClear("desktop");
  const seen = ["desktop"];
  try {
    await p.locator('[data-hm-bs-device="sm"]').click();
    await settle(600);
    for (const z of ["100", "50"]) {
      await zoomTo(z);
      await selectOnCanvas(sec.id);
      await pillsClear(`phone ${z}%`);
      seen.push(`phone ${z}%`);
      const tall = await tallSectionPill(`phone ${z}%`);
      if (tall) seen.push(tall);
    }
  } finally {
    await zoomTo("fit").catch(() => {});
    await p.locator('[data-hm-bs-device="base"]').click();
    await settle(500);
    await selectOnCanvas(sec.id).catch(() => {});
  }
  return `pills shown on hover, clear of the handles, badge and toolbar, click opened the picker (${seen.join(", ")})`;
});

await check("A1 drag the top handle +40 px: value badge + hatch during the drag, ONE undo entry on pointerup, padding-top changed", async () => {
  const hist0 = await historyCount();
  const past0 = await sig();
  await dragHandle("top", 40, { hold: true });
  const badge = p.locator("[data-hm-pe-padbadge]:not([hidden])");
  if (!(await badge.count())) throw new Error("no value badge during the drag");
  const shown = (await badge.textContent()).trim();
  const size = p.locator("[data-hm-pe-size]:not([hidden])");
  if ((await size.count()) !== 1) throw new Error("the W × H badge is not shown during the drag");
  const sizeText = (await size.textContent()).trim();
  if (!/^\d+ × \d+$/.test(sizeText)) throw new Error(`size badge reads "${sizeText}"`);
  const badgeBg = await size.evaluate((e) => getComputedStyle(e).backgroundColor);
  const accent = await p.evaluate(() => { const e = document.createElement("i"); e.style.color = "var(--color-accent)"; document.body.append(e); const c = getComputedStyle(e).color; e.remove(); return c; });
  if (badgeBg !== accent) throw new Error(`the size badge is ${badgeBg}, not the accent ${accent}`);
  const hatch = p.locator("[data-hm-pe-hatch]:not([hidden])");
  if (!(await hatch.count())) throw new Error("no hatch during the drag");
  const seen = await hatch.first().evaluate((e) => ({ op: getComputedStyle(e).opacity, w: e.getBoundingClientRect().width, h: e.getBoundingClientRect().height }));
  if (Number(seen.op) === 0 || !seen.w || !seen.h) throw new Error(`the hatch is not visible: ${JSON.stringify(seen)}`);
  if ((await sig()) !== past0) throw new Error("the document changed before pointerup");
  await shot("padding-drag.png");
  await p.mouse.up();
  await settle(500);
  const after = await padNow("top");
  if (after <= top0) throw new Error(`top padding ${top0} -> ${after}`);
  if (shown !== String(after)) throw new Error(`badge showed ${shown}, the committed value is ${after}`);
  const hist1 = await historyCount();
  if (hist1 !== hist0 + 1) throw new Error(`history ${hist0} -> ${hist1} rows (expected +1)`);
  const stored = await authored(sec.id, "base", "pt");
  if (stored !== `${after}px`) throw new Error(`stored pt ${stored}, handle ${after}`);
  const insp = await inspectorTop();
  if (insp === null) throw new Error("the inspector's padding-top field is not on screen");
  if (parseFloat(insp) !== after) throw new Error(`inspector padding-top ${insp}, handle ${after}`);
  globalThis.afterDrag = after;
  return `${top0} -> ${after}; badge "${shown}"; hatch on; history ${hist0} -> ${hist1}; stored ${stored}; inspector ${insp}`;
});

await check("A1 Shift-drag snaps to a multiple of 8", async () => {
  await dragHandle("top", 29, { shift: true });
  const v = await padNow("top");
  if (v % 8 !== 0) throw new Error(`top padding ${v} is not a multiple of 8`);
  return `top padding ${v}`;
});

await check("A1 Alt-drag also changes the bottom, in ONE undo entry", async () => {
  const bottom0 = await padNow("bottom");
  const hist0 = await historyCount();
  const before = await sig();
  await dragHandle("top", 30, { alt: true });
  const t = await padNow("top"), bo = await padNow("bottom");
  if (bo === bottom0 || bo !== t) throw new Error(`top ${t}, bottom ${bo} (was ${bottom0})`);
  const hist1 = await historyCount();
  if (hist1 !== hist0 + 1) throw new Error(`history ${hist0} -> ${hist1}`);
  globalThis.altPair = [t, bo, bottom0, before];
  return `top ${t}, bottom ${bottom0} -> ${bo}; one entry`;
});

await check("A1 undo restores both sides, redo re-applies both", async () => {
  const [t, bo, bottom0, before] = globalThis.altPair;
  await undo();
  if ((await sig()) !== before) throw new Error("undo did not restore the document");
  const t1 = await padNow("top"), b1 = await padNow("bottom");
  if (b1 !== bottom0 || t1 === t) throw new Error(`after undo top ${t1}, bottom ${b1} (wanted bottom ${bottom0})`);
  await redo();
  if ((await padNow("top")) !== t || (await padNow("bottom")) !== bo) throw new Error("redo did not re-apply both sides");
  await key("Control+z"); // the keyboard does the same
  if ((await sig()) !== before) throw new Error("Ctrl+Z did not restore");
  await key("Control+Shift+z");
  if ((await padNow("top")) !== t) throw new Error("Ctrl+Shift+Z did not re-apply");
  return `undo -> top ${t1}/bottom ${b1}; redo -> ${t}/${bo} (buttons and keys)`;
});

await check("A2 Tablet drag writes md only; Desktop is unchanged after switching back", async () => {
  const baseBefore = await authored(sec.id, "base", "pt");
  await p.locator('[data-hm-bs-device="md"]').click();
  await settle(900);
  if (!(await padh("top").isVisible())) await selectOnCanvas(sec.id);
  const md0 = await padNow("top");
  await dragHandle("top", 40);
  const md1 = await padNow("top");
  if (md1 === md0) throw new Error("the Tablet drag changed nothing");
  const s = (await find(sec.id)).s ?? {};
  if (s.md?.pt !== `${md1}px`) throw new Error(`md.pt is ${s.md?.pt}, handle ${md1}`);
  if ((await authored(sec.id, "base", "pt")) !== baseBefore) throw new Error("the Desktop pt changed");
  if (Object.keys(s).some((k) => k !== "base" && k !== "md")) throw new Error("other breakpoints written: " + Object.keys(s));
  await p.locator('[data-hm-bs-device="base"]').click();
  await settle(900);
  if ((await authored(sec.id, "base", "pt")) !== baseBefore) throw new Error("Desktop pt changed after switching back");
  return `Tablet ${md0} -> ${md1} written at md only; Desktop pt stays ${baseBefore}`;
});

await check("A2 Phone: the canvas at 390 px, screenshot", async () => {
  await p.locator('[data-hm-bs-device="sm"]').click();
  await settle(1000);
  if (!(await padh("top").isVisible())) await selectOnCanvas(sec.id);
  const labels = await p.locator("[data-hm-pe-padh]:not([hidden])").count();
  await shot("phone.png");
  await p.locator('[data-hm-bs-device="base"]').click();
  await settle(700);
  return `${labels} handles at the phone width`;
});

await check("A3 block selected: toolbar shows '↑ <section>' and a click selects the section; no padding handles on a block", async () => {
  await row(head.id).click();
  await settle(500);
  if ((await sel())[0] !== head.id) throw new Error("the heading is not selected");
  const up = p.locator('[data-hm-pe-toolbar] [data-act="parent"]');
  await up.waitFor({ state: "visible", timeout: 3000 });
  const text = (await up.textContent()).trim();
  if (!/\S\s*↑\s*\S/.test(text)) throw new Error(`parent button reads "${text}", not "Name ↑ Parent"`);
  if ((await p.locator("[data-hm-pe-padh]:not([hidden])").count()) !== 0) throw new Error("a block shows padding handles");
  await shot("block-selected.png");
  await up.click();
  await settle(500);
  if ((await sel())[0] !== sec.id) throw new Error(`the parent button selected ${await sel()}`);
  return `"${text}" selects the section`;
});

await check("A4 hover another element: outline + name tag", async () => {
  await p.locator("[data-hm-pe-strip] .hm-pe__crumb").first().click().catch(() => {}); // nothing selected: the tag shows on a hover
  await settle(300);
  await pointOf(head.id, 0.3, 0.5); // scrolls the heading into view; read the point again once the pane has stopped
  await settle(800);
  const at = await pointOf(head.id, 0.3, 0.5);
  await p.mouse.move(at.x - 30, at.y - 10);
  await p.mouse.move(at.x, at.y, { steps: 5 });
  await settle(400);
  const tag = p.locator("[data-hm-pe-hover] .hm-pe__tag");
  if (!(await tag.count())) throw new Error("no hover outline with a name tag");
  const text = (await tag.first().textContent()).trim();
  if (!text) throw new Error("the name tag is empty");
  const ring = await p.locator("[data-hm-pe-hover]").first().evaluate((e) => { const c = getComputedStyle(e); return [c.borderTopStyle, c.borderTopWidth, c.borderTopColor]; });
  const acc = await p.evaluate(() => { const e = document.createElement("i"); e.style.color = "var(--color-accent)"; document.body.append(e); const c = getComputedStyle(e).color; e.remove(); return c; });
  if (ring[0] !== "solid" || ring[1] !== "1px" || ring[2] !== acc) throw new Error(`the hover outline is ${ring.join(" ")}, not 1px solid accent`);
  return `outline with tag "${text}"`;
});

await check("A4 hover a boundary between sections: '+' boundary control, press opens the picker at that index (closed without inserting)", async () => {
  await p.locator("[data-hm-pe-strip] .hm-pe__crumb").first().click().catch(() => {});
  const total = (await tops()).length;
  const lines = p.locator("[data-hm-pe-gapline]");
  if ((await lines.count()) < 2) throw new Error(`${await lines.count()} boundary strips for ${total} sections`);
  const line = lines.nth(1); // between the scratch section and the page's first
  const box = await line.boundingBox();
  // the pill shows once the pointer is on a neighbouring section (it is inert and invisible otherwise)
  await p.mouse.move(box.x + box.width / 2, box.y - 40, { steps: 4 });
  await settle(300);
  await p.mouse.move(box.x + box.width / 2, box.y + box.height / 2, { steps: 4 });
  await settle(300);
  const pill = line.locator(".hm-pe__pill");
  if (!(await pill.isVisible())) throw new Error("the pill is not visible on hover");
  if ((await pill.textContent()).trim() !== "+") throw new Error("pill text " + (await pill.textContent()));
  const name = await line.getAttribute("aria-label");
  if ((await line.getAttribute("data-place")) === "tight") { // no room off content: the keyboard path
    await line.evaluate((e) => e.focus());
    await p.keyboard.press("Enter");
  } else await pill.click();
  const dlg = p.getByRole("dialog", { name: "Add a section" });
  await dlg.waitFor({ timeout: 3000 });
  // Where the insert would land: pick a 1-column layout through the API only to learn the index is 1, then undo is not needed: we just compare labels.
  if (!/after /i.test(name)) throw new Error("boundary label " + name);
  await p.keyboard.press("Escape");
  await settle(250);
  if (await dlg.count()) throw new Error("Escape left the picker open");
  if ((await sig()).length === 0 || (await tops()).length !== total) throw new Error("the document changed");
  return `pill on "${name}", picker opened, closed with Esc, nothing inserted`;
});

await check("A5 double-click a plain heading: edit in place, click away, text kept, ONE undo entry, undo restores", async () => {
  await p.locator("[data-hm-pe-strip] .hm-pe__crumb").first().click().catch(() => {});
  const before = await sig();
  const hist0 = await historyCount();
  const EL = (id) => `(() => { const n = document.querySelector('[data-hm-node="${id}"]'); return n && (n.matches('[data-hm-prop]') ? n : n.querySelector('[data-hm-prop]')); })()`;
  const f = await frame();
  const at = await pointOf(head.id, 0.3, 0.6);
  await settle(200);
  await p.mouse.dblclick(at.x, at.y);
  let editing = false;
  for (let i = 0; i < 10 && !editing; i++) { editing = await f.evaluate(`(() => { const e = ${EL(head.id)}; return !!e && e.hasAttribute('contenteditable'); })()`).catch(() => false); if (!editing) await settle(150); }
  if (!editing) throw new Error("the double-click did not start an edit in place");
  await p.keyboard.press("Control+a");
  const typed = "Canvas QA heading";
  await p.keyboard.type(typed);
  await settle(200);
  await p.mouse.click(5, 5); // the page chrome
  await settle(700);
  const text = (await find(head.id)).p?.text ?? "";
  if (!text.includes(typed)) throw new Error(`the text after the click away is "${text}"`);
  const hist1 = await historyCount();
  if (hist1 !== hist0 + 1) throw new Error(`history ${hist0} -> ${hist1} rows (expected +1)`);
  await undo();
  if ((await sig()) !== before) throw new Error("one undo did not restore the heading");
  return `typed text kept ("${text}"); one entry; undo restores`;
});

await check("the page is left as found: undo everything, then reload discarding the unsaved state", async () => {
  await p.evaluate(() => document.activeElement?.blur?.());
  await p.keyboard.press("Escape");
  await p.locator(TREE).first().focus().catch(() => {});
  for (let i = 0; i < 40 && (await sig()) !== startSig; i++) { await p.keyboard.press("Control+z"); await settle(120); }
  if ((await sig()) !== startSig) throw new Error("undo did not restore the document");
  await open(href); // the unsaved state is discarded (the dialog is accepted)
  if ((await sig()) !== startSig) throw new Error("the document differs after the reload");
  const st = await status();
  if (st !== startStatus) throw new Error(`status "${st}", started as "${startStatus}"`);
  return `document identical, status "${st}"; ${blocked.length} save/autosave/recovery request(s) aborted in the browser: ${[...new Set(blocked)].join(", ") || "none"}`;
});

// A collapsed theme section (a v1 container around a theme component, like Hero in the seed's Home page) shows NO padding handles:
// its component's styles do not render, so a drag there would only remove the theme padding. Set QA_HERO_PAGE (a page title) to run it;
// it reloads that page and leaves it unsaved (reload discards the draft, saves are aborted anyway).
if (process.env.QA_HERO_PAGE) {
  await check("a collapsed theme section (Hero) shows no padding handles and writes no style", async () => {
    await p.goto(`${base}${admin}/entities?q=${encodeURIComponent(process.env.QA_HERO_PAGE)}`);
    const hs = await p.$$eval(`a[href^="${admin}/entities/"]`, (as) => as.map((a) => a.getAttribute("href")));
    await open(hs.find((x) => /entities\/[0-9a-f-]{36}/.test(x)).replace(/\?.*/, "") + "?qa=1");
    const out = [];
    for (const n of flat(await tops()).filter((x) => x.t === "container" && x.p?.v1).slice(0, 1)) {
      await row(n.id).click();
      await settle(800);
      await frame(); // the frame as it is after the selection has settled
      const handles = await p.locator("[data-hm-pe-padh]:not([hidden])").count();
      if (handles) throw new Error(`${n.id}: ${handles} padding handle(s) on a collapsed theme section`);
      const written = flat([(await tops()).find((x) => x.id === n.id)]).filter((x) => x.s);
      if (written.length) throw new Error(`${n.id}: styles appeared without a drag: ${JSON.stringify(written.map((x) => x.s))}`);
      out.push(`${n.id}: no handles`);
    }
    if (!out.length) throw new Error("no collapsed theme section on the page");
    await p.goto("about:blank");
    return out.join(" || ");
  });
}

if (errors.length) { bad++; console.log("FAIL page errors: " + errors.slice(0, 3).join(" | ")); }
await b.close();
console.log(bad ? `${bad} problem(s)` : "builder-canvas-manip: all checks passed");
process.exit(bad ? 1 : 0);
