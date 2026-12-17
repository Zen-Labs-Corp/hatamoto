// The #520 journey on a fresh draft, by mouse and keyboard only: new page -> heading -> type -> Enter (ends the edit) -> Text from the Insert tab -> paragraph -> bold -> link -> preview.
// run-local.sh builder-journey.mjs   It saves one draft page and deletes it at the end. Exit 1 on any problem. Chromium.
// The page doc is only read (window.__hmBuilder.doc()); every change goes through the UI.
import { launch, newSession, base, admin, outDir } from "./lib.mjs";
import path from "node:path";

if (!["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname) && process.env.QA_ALLOW_REMOTE_SAVE !== "1") {
  console.error(`refusing to run against ${base}: this script saves a draft. Use a local install, or set QA_ALLOW_REMOTE_SAVE=1 to accept that.`);
  process.exit(2);
}

const TITLE = "My new page title";
const PARA = "Hello world from the journey check";
const b = await launch("chromium");
const p = await newSession(b, { theme: "light", width: 1440, bypassCSP: true });
const errors = [];
p.on("pageerror", (e) => errors.push(e.message));
p.on("dialog", (d) => d.accept().catch(() => {}));
const settle = (ms = 300) => p.waitForTimeout(ms);
// Polls a condition (up to 5 s); true when it held. Callers assert the value after, so a miss reports what was there.
async function until(fn) {
  for (let i = 0; i < 50; i++) { if (await fn()) return true; await settle(100); }
  return false;
}
const flat = (ns) => ns.flatMap((n) => [n, ...flat(n.c ?? [])]);
const doc = () => p.evaluate(() => window.__hmBuilder.doc());
const nodes = async () => flat((await doc()).nodes);
const byId = async (id) => (await nodes()).find((n) => n.id === id);

let bad = 0, n = 0, skipped = 0, broken = false, draftId = null;
// The steps form one chain: after a FAIL the rest are reported as skipped, so the output shows one root cause.
async function check(name, fn) {
  n++;
  if (broken) { skipped++; console.log(`FAIL ${name}: skipped (an earlier step failed)`); return; }
  try { console.log(`ok   ${name}: ${await fn()}`); }
  catch (e) {
    bad++; broken = true;
    console.log(`FAIL ${name}: ${String(e.message || e).split("\n").slice(0, process.env.QA_VERBOSE ? 30 : 1).join(" | ")}`);
    await p.screenshot({ path: path.join(outDir, "builder-journey-failed.png") }).catch(() => {}); // the CI artifact upload keeps outDir
    for (let i = 0; i < 2; i++) { await p.keyboard.press("Escape").catch(() => {}); await settle(300); }
  }
}
async function frame() {
  for (const f of p.frames()) {
    if (f === p.mainFrame() || f.url() === "about:blank") continue;
    if (await (await f.frameElement()).isVisible()) return f;
  }
  throw new Error("no visible canvas frame");
}
const EL = (id) => `(() => { const n = document.querySelector('[data-hm-node="${id}"]'); return n && (n.matches('[data-hm-prop]') ? n : n.querySelector('[data-hm-prop]')); })()`;
const st = async (id) => (await frame()).evaluate(`(() => { const e = ${EL(id)}; return e && { text: e.innerText, html: e.innerHTML, editing: e.hasAttribute('contenteditable') }; })()`);
const tile = (name) => p.locator(`[data-hm-bs-palette] [data-pal="${name.toLowerCase()}"]`).first();
// Waits for the edit to start. The Insert tab starts it on a pointer click of a Heading or Text tile, with the placeholder selected.
async function waitEditing(id) {
  if (await until(async () => (await st(id))?.editing === true)) return;
  const why = await (await frame()).evaluate(`(() => { const e = ${EL(id)}; return e ? e.outerHTML + ' active=' + document.activeElement?.tagName : 'no element'; })()`).catch((x) => String(x));
  throw new Error(`the tile click did not start the edit (Insert tab: afterInsert, canvas.edit caret "all"): ${why}`);
}
// A point at each end of a word of the node's text, in page coordinates (the frame is scaled to the stage).
async function wordSpan(id, word) {
  const f = await frame();
  const r = await f.evaluate(`((word) => { const e = ${EL(id)}; const w = document.createTreeWalker(e, 4); let n; while ((n = w.nextNode())) { const i = n.nodeValue.indexOf(word); if (i >= 0) { const a = document.createRange(); a.setStart(n, i); a.setEnd(n, i + word.length); const b = a.getBoundingClientRect(); return { l: b.left + 1, r: b.right - 1, y: b.top + b.height / 2 }; } } return null; })(${JSON.stringify(word)})`);
  if (!r) throw new Error(`no word ${word} in ${id}`);
  const box = await (await f.frameElement()).boundingBox();
  const k = box.width / (await f.evaluate(() => innerWidth));
  const pg = (x, y) => ({ x: box.x + x * k, y: box.y + y * k });
  return { a: pg(r.l, r.y), z: pg(r.r, r.y) };
}
const selection = async () => (await frame()).evaluate(() => String(getSelection()));
// Selects a word of the text being edited with a mouse drag.
async function dragSelect(id, word) {
  await p.keyboard.press("Home"); // pressing inside a selection would start a text drag, not a new selection
  const { a, z } = await wordSpan(id, word);
  await p.mouse.move(a.x, a.y); await p.mouse.down(); await p.mouse.move(z.x, z.y, { steps: 6 }); await p.mouse.up();
  await until(async () => (await selection()) === word);
  if ((await selection()) !== word) throw new Error(`the drag selected "${await selection()}", wanted "${word}"`);
}
const BAR = ".hm-pe__fmt";
// The text being edited: its html is committed to the doc when the edit ends, so the live element is read while editing.
const html = async (id) => (await st(id))?.html ?? "";
const strongs = (h) => [...h.matchAll(/<strong>(.*?)<\/strong>/g)].map((m) => m[1].trim());
// Clicks an Insert tab tile and returns the node it added.
async function add(kind) {
  // a click on the selected rail tab hides the panel, so click only while the tiles are not showing
  if (!(await tile(kind).isVisible())) await p.locator('[data-hm-bs-ltab="add"]').first().click();
  await tile(kind).waitFor({ state: "visible", timeout: 10000 });
  const had = new Set((await nodes()).map((x) => x.id));
  await tile(kind).click();
  await until(async () => (await nodes()).some((x) => !had.has(x.id)));
  const added = (await nodes()).find((x) => !had.has(x.id));
  if (!added) throw new Error(`the ${kind} tile added no node`);
  return added;
}
const parentOf = async (id) => flat((await doc()).nodes).find((x) => (x.c ?? []).some((k) => k.id === id));

try {
  await check("new draft page opened in the editor with the mouse (Create > Page)", async () => {
    await p.goto(`${base}${admin}/entities`, { timeout: 60000 });
    await p.locator('[popovertarget="create-menu"]').first().click();
    await Promise.all([
      p.waitForURL(/\/entities\/[0-9a-f-]{36}\/edit/, { timeout: 60000 }),
      p.locator("#create-menu button[role=menuitem]", { hasText: /^\s*Page\s*$/ }).first().click(),
    ]);
    draftId = p.url().match(/entities\/([0-9a-f-]{36})\/edit/)[1];
    // the read-only test hook exists only with ?qa=1: reopen the same editor page with it
    await p.goto(`${base}${admin}/entities/${draftId}/edit?qa=1`, { waitUntil: "load", timeout: 60000 });
    await p.waitForFunction(() => !!window.__hmBuilder, null, { timeout: 60000 });
    return draftId;
  });

  let cont, head, text;
  await check(`heading inserted from the Insert tab and typed: "${TITLE}"`, async () => {
    cont = await add("Container");
    head = await add("Heading");
    if ((await parentOf(head.id))?.id !== cont.id) throw new Error("the heading is not inside the container");
    await waitEditing(head.id);
    await p.keyboard.type(TITLE);
    await until(async () => (await byId(head.id))?.p?.text === TITLE);
    const got = (await byId(head.id))?.p?.text;
    if (got !== TITLE) throw new Error(`the heading text is ${JSON.stringify(got)}`);
    return got;
  });

  await check("Enter in the heading ends the edit and keeps it; a Text is then added from the Insert tab and typed", async () => {
    const before = (await byId(cont.id))?.c?.length;
    await p.keyboard.press("End");
    await p.keyboard.press("Enter");
    await until(async () => (await st(head.id))?.editing === false);
    if ((await st(head.id))?.editing) throw new Error("Enter did not end the heading edit");
    const k0 = ((await byId(cont.id))?.c ?? []).map((x) => ({ t: x.t, text: x.p?.text }));
    if (k0.length !== before || k0[0]?.text !== TITLE) throw new Error(`after Enter the container holds ${JSON.stringify(k0)}`);
    text = await add("Text");
    await waitEditing(text.id);
    await p.keyboard.type(PARA);
    await until(async () => (await byId(text.id))?.p?.text === PARA);
    const k = ((await byId(cont.id))?.c ?? []).map((x) => ({ t: x.t, text: x.p?.text }));
    if (k.length !== 2 || k[0].text !== TITLE || k[1].t !== "text" || k[1].text !== PARA) throw new Error(`the container holds ${JSON.stringify(k)}`);
    return JSON.stringify(k);
  });

  await check("one word bold with Ctrl+B", async () => {
    await p.keyboard.press("End");
    await p.keyboard.press("Control+Shift+ArrowLeft");
    const sel = (await selection()).trim();
    await p.keyboard.press("Control+b");
    await until(async () => strongs(await html(text.id)).includes("check"));
    const h = await html(text.id);
    if (sel !== "check" || !strongs(h).includes("check")) throw new Error(`selected "${sel}", doc html: ${h}`);
    return h;
  });

  await check("another word bold with the format bar's Bold button", async () => {
    await dragSelect(text.id, "world");
    await p.locator(`${BAR} button[data-cmd="bold"]`).first().click();
    await until(async () => strongs(await html(text.id)).includes("world"));
    const h = await html(text.id);
    if (strongs(h).length < 2 || !strongs(h).includes("world")) throw new Error(`doc html: ${h}`);
    return h;
  });

  await check("a word linked with the format bar's Link button, still editing", async () => {
    await dragSelect(text.id, "journey");
    await p.locator(`${BAR} button[data-cmd="link"]`).first().click();
    const input = p.locator("#hm-fmt-href");
    await input.waitFor({ state: "visible", timeout: 5000 });
    await input.fill("https://example.com/journey");
    await p.keyboard.press("Enter");
    await until(async () => (await html(text.id)).includes('<a href="https://example.com/journey"'));
    const h = await html(text.id);
    if (!h.includes('<a href="https://example.com/journey"')) throw new Error(`doc html: ${h}`);
    if (!(await st(text.id))?.editing) throw new Error("applying the link ended the edit");
    return h;
  });

  await check("Preview opens the draft in a new tab: heading, paragraph, bold, link and the banner", async () => {
    // no blur first: Preview is clicked mid-edit, with the Text still being edited and unsaved
    const [tab] = await Promise.all([p.context().waitForEvent("page", { timeout: 20000 }), p.locator("[data-hm-bs-preview]").first().click()]);
    await tab.waitForURL(/\/preview\/[A-Za-z0-9_-]{43}$/, { timeout: 20000 }); // set only after the draft is saved
    await tab.waitForLoadState("load");
    const r = await tab.evaluate((t) => ({
      heading: [...document.querySelectorAll("h1,h2,h3,h4,h5,h6")].some((e) => e.textContent.trim() === t),
      body: document.body.innerText,
      strong: [...document.querySelectorAll("strong")].map((e) => e.textContent.trim()),
      links: [...document.querySelectorAll("a[href]")].map((e) => e.getAttribute("href")),
    }), TITLE);
    await tab.close();
    if (!r.heading) throw new Error(`no heading reads "${TITLE}": ${r.body.slice(0, 200)}`);
    if (!r.body.includes(PARA)) throw new Error(`the preview lacks the paragraph: ${r.body.slice(0, 200)}`);
    for (const w of ["check", "world"]) if (!r.strong.includes(w)) throw new Error(`no <strong>${w}</strong>: ${JSON.stringify(r.strong)}`);
    if (!r.links.includes("https://example.com/journey")) throw new Error(`no link: ${JSON.stringify(r.links)}`);
    if (!r.body.includes("Preview - this draft is not published.")) throw new Error("the preview lacks the draft banner");
    return `strong ${JSON.stringify(r.strong)}`;
  });
} finally {
  await p.goto(`${base}${admin}/entities`).catch(() => {});
  if (draftId) {
    const t = await p.evaluate(() => document.querySelector("#create-menu input[name=_csrf]")?.value ?? "").catch(() => "");
    const status = await p.evaluate(async ([u, tok]) => (await fetch(u, { method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: tok }) })).status, [`${admin}/entities/${draftId}/delete`, t]).catch(() => "nothing");
    if (!(Number(status) < 400)) { bad++; console.log(`FAIL could not delete the draft: delete answered ${status}`); }
    else console.log(`teardown: delete answered ${status}`);
  }
  await b.close();
}
if (errors.length) { bad++; console.log("FAIL page errors: " + errors.join(" | ")); }
if (bad) { console.log(`builder-journey: ${bad} of ${n} failed${skipped ? `, ${skipped} skipped` : ""}`); process.exit(1); }
console.log(`PASS builder-journey (${n} checks)`);
