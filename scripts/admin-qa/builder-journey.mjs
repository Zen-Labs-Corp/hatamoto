// The #520 journey on a fresh draft, by mouse and keyboard only: new page -> heading -> type -> Enter -> paragraph.
// run-local.sh builder-journey.mjs   It saves one draft page and deletes it at the end. Exit 1 on any problem. Chromium.
// The page doc is only read (window.__hmBuilder.doc()); every change goes through the UI.
import { launch, newSession, base, admin } from "./lib.mjs";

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

let bad = 0, n = 0, broken = false, draftId = null;
// The steps form one chain: after a FAIL the rest are reported as skipped, so the output shows one root cause.
async function check(name, fn) {
  n++;
  if (broken) { bad++; console.log(`FAIL ${name}: skipped (an earlier step failed)`); return; }
  try { console.log(`ok   ${name}: ${await fn()}`); }
  catch (e) {
    bad++; broken = true;
    console.log(`FAIL ${name}: ${String(e.message || e).split("\n").slice(0, process.env.QA_VERBOSE ? 30 : 1).join(" | ")}`);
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
// Clicks an Insert tab tile and returns the node it added.
async function add(kind) {
  await p.locator('[data-hm-bs-ltab="add"]').first().click();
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
    await p.goto(`${base}${admin}/entities`);
    await p.locator('[popovertarget="create-menu"]').first().click();
    await Promise.all([
      p.waitForURL(/\/entities\/[0-9a-f-]{36}\/edit/, { timeout: 60000 }),
      p.locator("#create-menu button[role=menuitem]", { hasText: /^\s*Page\s*$/ }).first().click(),
    ]);
    draftId = p.url().match(/entities\/([0-9a-f-]{36})\/edit/)[1];
    // the read-only test hook exists only with ?qa=1: reopen the same editor page with it
    await p.goto(`${base}${admin}/entities/${draftId}/edit?qa=1`, { waitUntil: "load" });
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

  await check("Enter at the end of the heading makes a new Text right after it", async () => {
    await p.keyboard.press("End");
    await p.keyboard.press("Enter");
    // the paragraph is typed at once: the frame buffers the keys until the new block is editing
    await p.keyboard.type(PARA);
    await until(async () => (await byId(cont.id))?.c?.length === 2 && (await byId(cont.id)).c[1].p?.text === PARA);
    const k = ((await byId(cont.id))?.c ?? []).map((x) => ({ t: x.t, text: x.p?.text }));
    if (k.length !== 2 || k[0].text !== TITLE || k[1].t !== "text" || k[1].text !== PARA) throw new Error(`the container holds ${JSON.stringify(k)}`);
    text = (await byId(cont.id)).c[1];
    await until(async () => (await st(text.id))?.editing === true);
    if (!(await st(text.id))?.editing) throw new Error("the new Text is not being edited");
    return JSON.stringify(k);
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
if (bad) { console.log(`builder-journey: ${bad} of ${n} failed`); process.exit(1); }
console.log(`PASS builder-journey (${n} checks)`);
