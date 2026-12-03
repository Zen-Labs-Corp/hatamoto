// D2/D3 of the editor Preview: on a draft it saves unsaved edits and opens a one-hour preview link with the banner;
// on a published page with unsaved edits it shows them in a new tab without saving; without edits it opens the live page.
// node scripts/admin-qa/builder-draft-preview.mjs   (run by run-local.sh; leaves the install as found: the QA page is deleted)
// It SAVES and publishes one QA page, so it refuses any BASE that is not loopback unless QA_ALLOW_REMOTE_SAVE=1.
import { launch, newSession, base, admin } from "./lib.mjs";

if (!["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname) && process.env.QA_ALLOW_REMOTE_SAVE !== "1") {
  console.error(`refusing to run against ${base}: this script saves and publishes. Use a local install, or set QA_ALLOW_REMOTE_SAVE=1 to accept that.`);
  process.exit(2);
}

const DRAFT_TEXT = "Draft preview QA 517";
const LIVE_TEXT = "Unsaved live edit 517";
const b = await launch("chromium");
const p = await newSession(b, { theme: "light", width: 1440, bypassCSP: true });
const errors = [];
p.on("pageerror", (e) => errors.push(e.message));
p.on("dialog", (d) => d.accept().catch(() => {}));
const settle = (ms = 300) => p.waitForTimeout(ms);
const flat = (ns) => ns.flatMap((n) => [n, ...flat(n.c ?? [])]);
const doc = () => p.evaluate(() => window.__hmBuilder.doc());
const nodes = async () => flat((await doc()).nodes);
const state = () => p.evaluate(() => document.querySelector("[data-hm-bs-state]")?.textContent?.trim() ?? "");
const csrf = () => p.evaluate(() => document.querySelector('meta[name="csrf-token"]')?.content ?? "");
async function frame() {
  for (const f of p.frames()) {
    if (f === p.mainFrame() || f.url() === "about:blank") continue;
    if (await (await f.frameElement()).isVisible()) return f;
  }
  throw new Error("no visible canvas frame");
}
async function openBuilder(id) {
  await p.goto(`${base}${admin}/entities/${id}/edit?qa=1`, { waitUntil: "load" });
  await p.waitForFunction(() => !!window.__hmBuilder, null, { timeout: 15000 });
  await settle(1200);
}
const bootVersion = () => p.evaluate(() => JSON.parse(document.getElementById("hm-builder-boot").textContent).version);
// Types `text` over the page's first Text node on the canvas (real key events, as a person would).
async function typeText(text) {
  const node = (await nodes()).find((n) => n.t === "text");
  if (!node) throw new Error("no text node on the page");
  const f = await frame();
  const at = await f.evaluate((id) => {
    const n = document.querySelector(`[data-hm-node="${id}"]`);
    const e = n.matches("[data-hm-prop]") ? n : n.querySelector("[data-hm-prop]");
    e.scrollIntoView({ block: "center" });
    const r = e.getBoundingClientRect();
    return { x: r.x + r.width / 2, y: r.y + r.height / 2, w: innerWidth };
  }, node.id);
  const box = await (await f.frameElement()).boundingBox();
  const k = box.width / at.w;
  await p.mouse.dblclick(box.x + at.x * k, box.y + at.y * k);
  await settle(500);
  await p.keyboard.press("ControlOrMeta+A");
  await p.keyboard.type(text);
  await p.evaluate(() => document.activeElement?.blur?.());
  await settle(300);
  if (!(await nodes()).some((n) => n.p?.text === text)) throw new Error(`the page doc does not hold "${text}"`);
}
async function previewTab(trigger) {
  const [tab] = await Promise.all([p.context().waitForEvent("page", { timeout: 15000 }), trigger()]);
  return tab;
}
const bodyOf = async (tab) => (await tab.waitForLoadState("load"), await tab.evaluate(() => document.body.innerText));
const sharePage = (id) => p.evaluate(async (u) => (await fetch(u, { credentials: "same-origin" })).text(), `${admin}/entities/${id}/share`);

let bad = 0;
async function check(name, fn) {
  try {
    console.log(`ok   ${name}: ${await fn()}`);
  } catch (e) {
    bad++;
    console.log(`FAIL ${name}: ${e.message}`);
  }
}

await p.goto(`${base}${admin}/entities`);
const token = await p.evaluate(() => document.querySelector("#create-menu input[name=_csrf]").value);
const created = await p.evaluate(async (t) => (await fetch("/admin/entities/drafts", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: t, type: "page" }) })).url, token);
const id = created.match(/entities\/([0-9a-f-]{36})/)?.[1];
if (!id) throw new Error(`no draft was created (${created})`);

try {
  await openBuilder(id);
  await p.locator('[data-hm-bs-ltab="add"]').first().click().catch(() => {});
  await settle(500);
  await p.locator('[data-hm-bs-palette] [data-pal="container"]').first().click();
  await settle(1200);
  await p.locator('[data-hm-bs-palette] [data-pal="text"]').first().click();
  await settle(1200);
  await typeText(DRAFT_TEXT);
  if (/saved/i.test(await state()) && !/unsaved|not saved/i.test(await state())) throw new Error(`the page reads "${await state()}" right after an edit`);

  await check("D1: Preview on a draft is an enabled button", async () => {
    const pv = await p.locator("[data-hm-bs-preview]").first().evaluate((e) => ({ hidden: e.hidden, disabled: e.getAttribute("aria-disabled"), title: e.getAttribute("title") }));
    if (pv.hidden || pv.disabled || pv.title === "Publish to view") throw new Error(JSON.stringify(pv));
    return pv.title;
  });

  let draftUrl = "";
  await check("D2: Preview saves the edit and opens a preview link with the banner", async () => {
    const tab = await previewTab(() => p.locator("[data-hm-bs-preview]").first().click());
    await tab.waitForURL(/\/preview\/[A-Za-z0-9_-]{43}$/, { timeout: 20000 });
    const text = await bodyOf(tab);
    draftUrl = tab.url();
    await tab.close();
    if (!text.includes(DRAFT_TEXT)) throw new Error(`the preview lacks the edited text: ${text.slice(0, 200)}`);
    if (!text.includes("Preview - this draft is not published.")) throw new Error("the preview lacks the draft banner");
    await settle(500);
    if (!/saved/i.test(await state())) throw new Error(`the editor reads "${await state()}" after Preview`);
    return draftUrl.replace(/[A-Za-z0-9_-]{43}$/, "<token>");
  });

  await check("D2: clicking Preview again rotates the link (one editor preview row)", async () => {
    for (let i = 0; i < 2; i++) {
      const tab = await previewTab(() => p.locator("[data-hm-bs-preview]").first().click());
      await tab.waitForURL(/\/preview\/[A-Za-z0-9_-]{43}$/, { timeout: 20000 });
      await tab.close();
    }
    const rows = (await sharePage(id)).split("(editor preview)").length - 1;
    if (rows !== 1) throw new Error(`${rows} editor preview rows on the Share page, want 1`);
    const old = await p.request.get(draftUrl);
    if (old.status() === 200) throw new Error("the first link still works after rotation");
    return "1 row, the first link is revoked";
  });

  await check("D2: a double click opens one preview tab", async () => {
    let opened = 0;
    const count = () => opened++;
    p.context().on("page", count);
    await p.locator("[data-hm-bs-preview]").first().dblclick();
    await settle(2500);
    p.context().off("page", count);
    for (const t of p.context().pages()) if (t !== p) await t.close();
    if (opened !== 1) throw new Error(`${opened} tabs opened, want 1`);
    return "1 tab";
  });

  // D3: a published page. A generated title and address are refused on publish, so give it a real name first.
  const name = "Draft preview QA " + Date.now();
  await p.locator("[data-hm-bs-title]").fill(name);
  await p.locator("[data-hm-bs-title]").blur();
  await p.locator('[data-hm-bs-save="publish"]').first().click();
  await p.waitForFunction(() => document.querySelector("[data-hm-bs-state]") && !document.querySelector('[data-hm-bs-save="publish"]'), null, { timeout: 20000 });
  await openBuilder(id);
  const view = await p.locator("[data-hm-bs-preview]").first().getAttribute("href");
  if (!view) throw new Error("the published page has no live Preview link");

  await check("D3: Preview on a clean published page opens the live page", async () => {
    const tab = await previewTab(() => p.locator("[data-hm-bs-preview]").first().click());
    await tab.waitForLoadState("load");
    const url = new URL(tab.url());
    await tab.close();
    if (url.pathname !== view) throw new Error(`opened ${url.pathname}, want ${view}`);
    return url.pathname;
  });

  await check("D3: Preview on a published page shows unsaved edits without saving", async () => {
    const version = await bootVersion();
    await typeText(LIVE_TEXT);
    const tab = await previewTab(() => p.locator("[data-hm-bs-preview]").first().click());
    await tab.waitForLoadState("load");
    const text = await bodyOf(tab);
    const path = new URL(tab.url()).pathname;
    await tab.close();
    if (!path.endsWith("/builder/preview")) throw new Error(`opened ${path}`);
    if (!text.includes(LIVE_TEXT)) throw new Error(`the preview lacks the unsaved text: ${text.slice(0, 200)}`);
    if (!text.includes("Preview - unsaved changes, not live yet.")) throw new Error("the preview lacks the unsaved banner");
    const live = await (await p.request.get(base + view)).text();
    if (live.includes(LIVE_TEXT)) throw new Error("the live page shows the unsaved edit");
    await openBuilder(id); // the edit is only in the browser: a reload keeps the stored page
    if ((await bootVersion()) !== version) throw new Error("the page version changed");
    if ((await nodes()).some((n) => n.p?.text === LIVE_TEXT)) throw new Error("the stored page holds the unsaved edit");
    return `version ${version} unchanged, live page lacks the edit`;
  });

  if (errors.length) throw new Error(`page errors: ${errors.join("; ")}`);
} catch (e) {
  bad++;
  console.log(`FAIL ${e.message}`);
} finally {
  await p.goto(`${base}${admin}/entities`).catch(() => {});
  const t = await csrf().catch(() => "");
  const status = await p.evaluate(async ([u, tok]) => (await fetch(u, { method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: tok }) })).status, [`${admin}/entities/${id}/delete`, t]).catch(() => "nothing");
  console.log(`teardown: delete answered ${status}`);
  await b.close();
}
console.log(bad ? `draft preview: ${bad} failed` : "draft preview: all passed");
process.exit(bad ? 1 : 0);
