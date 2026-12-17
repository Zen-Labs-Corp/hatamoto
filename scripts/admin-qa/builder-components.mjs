// Components in the builder, end to end at 1440, 1024 and 390: Make component (toolbar and inspector card), the dialog with
// Replace similar, the Components tab, per-use Props, Reset, Detach, the master banner and the Theme > Components list.
// Scratch pages and the scratch component are made through the Create menu and the builder, and deleted at the end.
// Run: scripts/admin-qa/run-local.sh builder-components.mjs   Output: SHOTS_OUT (default results/shots-components)
import fs from "node:fs";
import path from "node:path";
import { launch, newSession, base, admin, here } from "./lib.mjs";

const OUT = process.env.SHOTS_OUT || path.join(here, "results", "shots-components");
fs.mkdirSync(OUT, { recursive: true });
const WIDTHS = [[1440, 900], [1024, 768], [390, 844]];
const b = await launch("chromium");
const made = [];
const wait = (p, ms = 400) => p.waitForTimeout(ms);
const shot = async (p, name) => { await p.screenshot({ path: path.join(OUT, name + ".png") }); console.log("shot", name); };
const need = (ok, msg) => { if (!ok) throw new Error(msg); };
const flat = (ns) => ns.flatMap((n) => [n, ...flat(n.c ?? [])]);
const doc = (p) => p.evaluate(() => window.__hmBuilder.doc());
const nodes = async (p) => flat((await doc(p)).nodes);
const refs = async (p) => (await nodes(p)).filter((n) => n.t === "ref");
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
async function open(p, url) {
  await p.goto(url.startsWith("http") ? url : `${base}${url}`);
  await p.waitForFunction(() => !!window.__hmBuilder && document.querySelector("[data-hm-bs-tree]"));
  await wait(p, 800);
  for (const g of await p.getByRole("button", { name: "Dismiss hints" }).all()) await g.click().catch(() => {});
}
const openPage = (p, id) => open(p, `${admin}/entities/${id}/edit?qa=1`);
const saved = (p) => p.waitForFunction(() => /\bSaved\b|\bDraft saved\b/.test(document.querySelector("[data-hm-bs-state]")?.textContent ?? ""), null, { timeout: 20000 });
async function drop(p, id) {
  await p.goto(`${base}${admin}/entities`);
  const t = await csrf(p);
  await p.evaluate(async ([a, i, x]) => { await fetch(`${a}/entities/${i}/delete`, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: x }) }); }, [admin, id, t]);
}
const insert = (p, parent, index, kind) => p.evaluate(([a, i, k]) => window.__hmBuilder.insertAt({ parent: a, index: i }, k), [parent, index, kind]);
const rail = (w) => w >= 960; // the icon rail shows from 960px; under that the dock is the way in
async function left(p, w, tab) {
  if (rail(w)) {
    const t = p.locator(`[data-hm-bs-ltab="${tab}"]`);
    if ((await t.getAttribute("aria-selected")) !== "true") await t.click();
  } else await p.locator(`[data-hm-bs-dock="${tab === "nav" ? "nav" : "add"}"]`).click();
  await wait(p, 500);
}
async function inspector(p, w) {
  if (w < 640 && (await p.evaluate(() => document.querySelector("[data-hm-builder]").dataset.hmBsTab)) !== "insp") await p.locator('[data-hm-bs-dock="insp"]').click();
  await wait(p, 500);
}
async function pick(p, w, id) {
  await left(p, w, "nav");
  await p.locator(`${TREE}[data-id="${id}"]`).click();
  await wait(p, 500);
}
const panel = (p) => p.locator("[data-hm-bs-panel]");

async function run(w, h) {
  const p = await newSession(b, { theme: "light", width: w === 390 ? 390 : 1440 });
  await p.setViewportSize({ width: w, height: h });
  p.on("dialog", (d) => d.accept().catch(() => {}));
  const id = await draft(p);
  await openPage(p, id);
  for (let i = 0; i < 3; i++) {
    await insert(p, "", i, "container"); // three similar cards: heading, text, button
    await wait(p, 400);
    const card = (await doc(p)).nodes[i];
    await insert(p, card.id, 0, "heading");
    await insert(p, card.id, 1, "text");
    await insert(p, card.id, 2, "button");
  }
  await wait(p, 800);
  await saved(p);
  const row = (await doc(p)).nodes[0];

  // 1. Make component in the toolbar and the inspector card
  await pick(p, w, row.id);
  const tb = p.locator('[data-hm-pe-toolbar] [data-act="mkcomp"]');
  need(await tb.isVisible().catch(() => false) || w < 640, "no Make component in the toolbar");
  await shot(p, `toolbar-make-${w}`);
  await inspector(p, w);
  need((await p.locator(".hm-bs-mkcta").count()) === 1, "no Make component card in the inspector");
  await shot(p, `inspector-mkcta-${w}`);

  // 2. the empty Components tab
  if (rail(w)) await left(p, w, "comps");
  else await left(p, w, "add");
  await shot(p, `components-empty-${w}`);
  if (rail(w)) need(/No components yet/.test(await p.locator("[data-hm-bs-comps]").innerText()), "no empty state in the Components tab");
  await pick(p, w, row.id);

  // 3. the dialog; Create component with Replace similar: one undo step
  if (await tb.isVisible().catch(() => false)) await tb.click();
  else { await inspector(p, w); await p.locator(".hm-bs-mkcta").click(); }
  const dlg = p.getByRole("dialog");
  await dlg.waitFor({ timeout: 4000 });
  await dlg.locator("#hm-bs-comp-name").fill(`QA card ${w}`);
  need((await dlg.locator(".hm-bs-proppick__row").count()) > 0, "the dialog lists no props");
  await shot(p, `dialog-${w}`);
  const replace = dlg.locator("#hm-bs-comp-replace");
  if (await replace.count()) await replace.check();
  await dlg.getByRole("button", { name: "Create component" }).click();
  await p.waitForFunction(() => window.__hmBuilder.doc().nodes.some((n) => n.t === "ref" && n.p?.block), null, { timeout: 10000 });
  const refs1 = await refs(p);
  need(refs1.length === 3, `expected 3 instances after Replace similar, got ${refs1.length}`);
  const blockId = refs1[0].p.block;
  made.push(blockId);
  await p.keyboard.press("Control+z");
  await wait(p, 400);
  need((await refs(p)).length === 0, "Create component was more than one undo step");
  await p.keyboard.press("Control+Shift+z");
  await wait(p, 400);
  need((await refs(p)).length === refs1.length, "redo did not bring the instances back");
  console.log(`${w}: ${refs1.length} instance(s)`);

  // 4. the Components tab inserts one more
  await left(p, w, rail(w) ? "comps" : "add");
  await shot(p, `components-tab-${w}`);
  const n0 = (await refs(p)).length;
  await p.locator("[data-hm-bs-comps] button:visible, [data-hm-bs-palette] button:visible, [data-hm-bs-reuse] button:visible").filter({ hasText: `QA card ${w}` }).first().click();
  await p.waitForFunction((n) => window.__hmBuilder.doc().nodes && JSON.stringify(window.__hmBuilder.doc()).split('"t":"ref"').length - 1 > n, n0, { timeout: 8000 });
  const all = await refs(p);
  need(all.length === n0 + 1, `expected ${n0 + 1} instances, got ${all.length}`);

  // 5. per-use props, Reset, Detach
  const [first, second] = all;
  await pick(p, w, second.id);
  await inspector(p, w);
  const input = panel(p).locator(".hm-bs-compprops [data-prop] input[type=text], .hm-bs-compprops [data-prop] input[type=url]").first();
  await input.waitFor({ timeout: 8000 });
  await input.fill("QA changed");
  await wait(p, 600);
  await shot(p, `instance-${w}`);
  const withProps = (await refs(p)).filter((r) => r.p?.props);
  need(withProps.length === 1 && withProps[0].id === second.id, "the change did not stay on the one instance");
  await saved(p);
  await panel(p).getByRole("button", { name: "Reset" }).click();
  await wait(p, 400);
  need((await refs(p)).every((r) => !r.p?.props), "Reset left overrides");
  await pick(p, w, first.id);
  await inspector(p, w);
  const input2 = panel(p).locator(".hm-bs-compprops [data-prop] input[type=text], .hm-bs-compprops [data-prop] input[type=url]").first();
  await input2.waitFor({ timeout: 8000 });
  await input2.fill("QA detached");
  await wait(p, 400);
  const before2 = (await refs(p)).length;
  await panel(p).getByRole("button", { name: "Detach" }).click();
  await p.waitForFunction((n) => JSON.stringify(window.__hmBuilder.doc()).split('"t":"ref"').length - 1 < n, before2, { timeout: 10000 });
  need(JSON.stringify(await doc(p)).includes("QA detached"), "Detach lost this use's value");
  need(!(await refs(p)).some((r) => r.id === first.id), "the detached instance is still a component");
  await saved(p);

  // 6. the master builder: banner, editable bound field
  const href = await (async () => {
    await pick(p, w, (await refs(p))[0].id);
    await inspector(p, w);
    return panel(p).getByRole("link", { name: /Edit component/ }).getAttribute("href");
  })();
  await open(p, href + (href.includes("?") ? "&" : "?") + "qa=1");
  need(/Editing component/.test(await p.locator('[data-banner="master"]').innerText()), "no master banner");
  await shot(p, `master-banner-${w}`);
  const heading = (await nodes(p)).find((n) => n.b && Object.values(n.b).some((s) => String(s).startsWith("prop.")));
  need(!!heading, "the master has no prop-bound element");
  await pick(p, w, heading.id);
  await inspector(p, w);
  const bound = panel(p).locator("[data-prop] .hm-field__control").first();
  need(!(await bound.isDisabled()), "the prop-bound field is disabled in the master");
  need(/Prop: /.test(await panel(p).innerText()), "the chip does not name the prop");

  // 7. Theme > Components
  await p.goto(`${base}${admin}/theme/blocks`);
  need(/Components/.test(await p.locator("h1").first().innerText()), "the theme page is not called Components");
  await shot(p, `theme-components-${w}`);
  await drop(p, id); // the next width starts with no component, so its Components tab is empty again
  await drop(p, blockId);
  await p.context().close();
}

try {
  for (const [w, h] of WIDTHS) await run(w, h);
} finally {
  const p = await newSession(b, { theme: "light", width: 1440 });
  for (const id of made.reverse()) await drop(p, id).catch((e) => console.error("cleanup", id, e.message));
  await b.close();
}
console.log("components QA done");
