// Screenshots of the redesigned builder chrome (icon rail, canvas dock, ruler, tabless inspector) at 1440, 1024 and 390:
// default, selected, panel-hidden, device-menu, tablet-device and, on the phone, the Layers and Inspector sheets, plus one dark shot.
// Scratch pages are made through the Create menu route and deleted.
// Run: scripts/admin-qa/run-local.sh builder-chrome-redesign-shots.mjs   Output: SHOTS_OUT (default results/shots-chrome-redesign), <state>-<width>.png
import fs from "node:fs";
import path from "node:path";
import { launch, newSession, base, admin, here } from "./lib.mjs";

const OUT = process.env.SHOTS_OUT || path.join(here, "results", "shots-chrome-redesign");
fs.mkdirSync(OUT, { recursive: true });
const b = await launch("chromium");
const made = [];
const wait = (p, ms = 400) => p.waitForTimeout(ms);
const shot = async (p, name, o = {}) => { await p.screenshot({ path: path.join(OUT, name + ".png"), ...o }); console.log("shot", name); };
const flat = (ns) => ns.flatMap((n) => [n, ...flat(n.c ?? [])]);
const nodes = async (p) => flat((await p.evaluate(() => window.__hmBuilder.doc())).nodes);
const TREE = '[data-hm-bs-tree] [role="treeitem"]';

async function csrf(p) {
  if (!p.url().endsWith(`${admin}/entities`)) await p.goto(`${base}${admin}/entities`);
  return p.evaluate(() => document.querySelector("#create-menu input[name=_csrf]").value);
}
async function draft(p) {
  const t = await csrf(p);
  const url = await p.evaluate(async ([a, x]) => (await fetch(a + "/entities/drafts", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: x, type: "page" }) })).url, [admin, t]);
  const id = url.match(/entities\/([0-9a-f-]{36})/)[1];
  made.push(id);
  return id;
}
async function open(p, id) {
  await p.goto(`${base}${admin}/entities/${id}/edit?qa=1`);
  await p.waitForFunction(() => !!window.__hmBuilder && document.querySelector("[data-hm-bs-tree]"));
  await wait(p, 800);
  for (const g of await p.getByRole("button", { name: "Dismiss hints" }).all()) await g.click().catch(() => {}); // the hint bar covers the canvas
}
const saved = (p) => p.waitForFunction(() => /\bSaved\b|\bDraft saved\b/.test(document.querySelector("[data-hm-bs-state]")?.textContent ?? ""), null, { timeout: 20000 });
async function drop(p, id) {
  await p.goto(`${base}${admin}/entities`);
  const t = await csrf(p);
  await p.evaluate(async ([a, i, x]) => { await fetch(`${a}/entities/${i}/delete`, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: x }) }); }, [admin, id, t]);
}
const insert = (p, parent, index, kind) => p.evaluate(([a, i, k]) => window.__hmBuilder.insertAt({ parent: a, index: i, }, k), [parent, index, kind]);
async function nav(p) {
  if ((await p.locator('[data-hm-bs-ltab="nav"]').getAttribute("aria-selected")) !== "true") await p.locator('[data-hm-bs-ltab="nav"]').click();
}
async function pickRow(p, kind, n = 0) {
  await nav(p);
  const id = (await nodes(p)).filter((x) => x.t === kind)[n].id;
  await p.locator(`${TREE}[data-id="${id}"]`).click();
  await wait(p, 500);
  return id;
}
async function frame(p) {
  for (const f of p.frames()) if (f !== p.mainFrame() && f.url() !== "about:blank" && (await (await f.frameElement()).isVisible())) return f;
  throw new Error("no canvas frame");
}
async function canvasPoint(p, id) {
  const f = await frame(p);
  const box = await (await f.frameElement()).boundingBox();
  const r = await f.evaluate((i) => { const e = document.querySelector(`[data-hm-node="${i}"] [data-hm-prop], [data-hm-node="${i}"][data-hm-prop], [data-hm-node="${i}"]`); e.scrollIntoView({ block: "center" }); const g = e.getBoundingClientRect(); return { x: g.x + Math.min(g.width / 2, 40), y: g.y + g.height / 2, w: innerWidth }; }, id);
  const k = box.width / r.w;
  return { x: box.x + r.x * k, y: box.y + r.y * k };
}
// Scroll the inspector (its aside) to the top, or to `sel` when given. A focused control scrolls itself into view a moment after
// a commit, so this waits first; Element.scrollIntoView is not used: it would also scroll the page, whose body is overflow-hidden.
const scrollInspector = async (p, sel = null) => {
  await wait(p, 800);
  await p.evaluate((q) => {
    const aside = document.querySelector("aside.hm-bs__inspector");
    const el = q && document.querySelector(q);
    aside.scrollTop = el ? Math.max(0, el.getBoundingClientRect().top - aside.getBoundingClientRect().top + aside.scrollTop - 260) : 0;
  }, sel);
  await wait(p, 200);
};

const inspector = (p) => p.locator("[data-hm-bs-panel]");
const WIDTHS = [[1440, 900], [1024, 768], [390, 844]];
async function session(theme, w, h) {
  const p = await newSession(b, { theme, width: w === 390 ? 390 : 1440 });
  await p.setViewportSize({ width: w, height: h });
  p.on("dialog", (d) => d.accept().catch(() => {}));
  return p;
}

// ---- the page: a heading, a text, a button and a 3-column section ----
const seed = await session("light", 1440, 900);
const id = await draft(seed);
await open(seed, id);
await insert(seed, "", 0, "heading");
await insert(seed, "", 1, "text");
await insert(seed, "", 2, "button");
await insert(seed, "", 3, "columns");
await wait(seed, 800);
const cols = (await nodes(seed)).find((n) => n.t === "columns");
for (let i = 0; i < Math.max(0, 3 - cols.c.length); i++) await insert(seed, cols.id, cols.c.length + i, "container");
await wait(seed, 900);
await saved(seed);

async function states(p, w, theme) {
  const sfx = theme === "dark" ? `${w}-dark` : `${w}`;
  const phone = w < 640;
  await open(p, id);
  if (theme === "dark") {
    await pickRow(p, "heading", 0);
    await shot(p, `selected-${sfx}`);
    return;
  }
  await shot(p, `default-${sfx}`);
  if (phone) {
    await p.locator('[data-hm-bs-dock="nav"]').click();
    await wait(p, 600);
    await shot(p, `sheet-layers-${sfx}`);
    await pickRow(p, "heading", 0).catch(() => {});
    await wait(p, 500);
    if ((await p.evaluate(() => document.querySelector("[data-hm-builder]").dataset.hmBsTab)) !== "insp") await p.locator('[data-hm-bs-dock="insp"]').click();
    await wait(p, 600);
    await shot(p, `sheet-inspector-${sfx}`);
    return;
  }
  await pickRow(p, "heading", 0);
  await shot(p, `selected-${sfx}`);
  if (w >= 1440) {
    await wait(p, 1500); // the per-property menus are added when their lazy chunk has loaded
    console.log("property menus", await p.locator(".hm-bs-pm").count());
    const menu = p.locator(".hm-bs-pm:visible").first();
    await menu.hover({ timeout: 5000 });
    await menu.click({ timeout: 5000 });
    await wait(p, 500);
    await shot(p, `device-menu-${sfx}`);
    await p.keyboard.press("Escape");
    await p.locator('[data-hm-bs-device="md"]').click();
    await wait(p, 700);
    await shot(p, `tablet-device-${sfx}`);
    await p.locator('[data-hm-bs-device="base"]').click();
    await wait(p, 400);
  }
  await p.locator('[data-hm-bs-ltab][aria-selected="true"]').click();
  await wait(p, 600);
  await shot(p, `panel-hidden-${sfx}`);
}

for (const [w, h] of WIDTHS) {
  const p = w === 1440 ? seed : await session("light", w, h);
  await states(p, w, "light");
  if (p !== seed) await p.context().close();
}
const dk = await session("dark", 1440, 900);
await states(dk, 1440, "dark");
await drop(seed, id);
await b.close();
console.log("done", OUT);
