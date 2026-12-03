// Text editing on the builder canvas: Enter splits a Text or Heading at the caret (the keys typed right after
// Enter land in the new block), one undo step, Shift+Enter, quiet single keys after an edit, click on selected
// text edits at the click point, a drag-select starts the edit, and the format bar tooltips.
// Builds a fresh draft page each run and deletes it at the end.
// node scripts/admin-qa/builder-text-edit.mjs   Exit 1 on any problem. Chromium.
import { launch, newSession, base } from "./lib.mjs";

const b = await launch("chromium");
let bad = 0;
const p = await newSession(b, { theme: "light", width: 1920, bypassCSP: true });
const errors = [];
p.on("pageerror", (e) => { errors.push(e.message); if (process.env.QA_VERBOSE) console.log("  pageerror", e.message); });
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
async function check(name, fn) {
  if (process.env.QA_ONLY && !new RegExp(process.env.QA_ONLY, "i").test(name)) return;
  try { console.log(`ok   ${name}: ${await fn()}`); }
  catch (e) {
    bad++; console.log(`FAIL ${name}: ${String(e.message || e).split("\n").slice(0, process.env.QA_VERBOSE ? 30 : 1).join(" | ")}`);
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
// A point of the frame in page coordinates (the frame is scaled to the stage).
async function toPage(f, x, y) {
  const box = await (await f.frameElement()).boundingBox();
  const w = await f.evaluate(() => innerWidth);
  const k = box.width / w;
  return { x: box.x + x * k, y: box.y + y * k };
}
const EL = (id) => `(() => { const n = document.querySelector('[data-hm-node="${id}"]'); return n && (n.matches('[data-hm-prop]') ? n : n.querySelector('[data-hm-prop]')); })()`;
const st = async (id) => (await frame()).evaluate(`(() => { const e = ${EL(id)}; return e && { text: e.innerText, editing: e.hasAttribute('contenteditable') }; })()`);
// A point inside the text of a node (fx, fy are fractions of the text box, not of the block).
async function pt(id, fx = 0.5, fy = 0.5) {
  const f = await frame();
  const r = await f.evaluate(`(() => { const e = ${EL(id)}; e.scrollIntoView({block:'center'}); const g = document.createRange(); g.selectNodeContents(e); const r = g.getBoundingClientRect(); return {x:r.x+r.width*${fx}, y:r.y+r.height*${fy}}; })()`);
  return toPage(f, r.x, r.y);
}
// The middle of the block (its row is as wide as the page, so this is clear of the text and of the "+" handle).
async function bp(id) {
  const f = await frame();
  const r = await f.evaluate(`(() => { const e = ${EL(id)}; e.scrollIntoView({block:'center'}); const r = e.getBoundingClientRect(); return {x:r.x+r.width/2, y:r.y+r.height/2}; })()`);
  return toPage(f, r.x, r.y);
}
const tile = (name) => p.locator(`[data-hm-bs-palette] [data-pal="${name.toLowerCase()}"]`).first();
const editing = async (id) => (await st(id))?.editing === true;
const waitEditing = async (id, on = true) => {
  for (let i = 0; i < 50; i++) { if ((await editing(id)) === on) return; await settle(100); }
  const why = await (await frame()).evaluate(`(() => { const e = ${EL(id)}; return e ? e.outerHTML + ' active=' + document.activeElement?.tagName : 'no element'; })()`).catch((x) => String(x));
  throw new Error(`the text did not ${on ? "start" : "stop"} editing: ${why} selected=${await p.evaluate(() => window.__hmBuilder.selected())} id=${id}`);
};
const insertTab = () => p.evaluate(() => document.querySelector('[data-hm-bs-ltab="add"]')?.getAttribute("aria-selected") === "true");
// Inserts a tile and returns the node it added.
async function add(kind) {
  await p.locator('[data-hm-bs-ltab="add"]').first().click();
  await settle(300);
  const had = new Set((await nodes()).map((n) => n.id));
  await tile(kind).click();
  await until(async () => (await nodes()).some((x) => !had.has(x.id)));
  const n = (await nodes()).find((x) => !had.has(x.id));
  if (!n) throw new Error(`inserting ${kind} added no node`);
  return n;
}
// A new Container with a Text of `text` in it (the edit is ended by a blur, which keeps the text).
async function fresh(text, kind = "Text") {
  const cont = await add("Container");
  const n = await add(kind);
  await p.locator('[data-hm-bs-ltab="nav"]').first().click();
  await settle(200);
  await p.locator(`[data-hm-bs-tree] [role="treeitem"][data-id="${n.id}"]`).click();
  await settle(400);
  const at = await bp(n.id);
  await p.mouse.dblclick(at.x, at.y);
  await waitEditing(n.id);
  await p.keyboard.press("Control+A");
  await p.keyboard.type(text);
  await (await frame()).evaluate(() => document.activeElement?.blur?.());
  await waitEditing(n.id, false);
  await until(async () => (await byId(n.id))?.p?.text === text);
  if ((await byId(n.id))?.p?.text !== text) throw new Error(`setup: the text is ${JSON.stringify((await byId(n.id))?.p?.text)}`);
  return { cont, id: n.id };
}
const kids = async (cont) => ((await byId(cont.id))?.c ?? []).map((n) => ({ id: n.id, t: n.t, text: n.p?.text ?? "" }));
async function waitKids(cont, n) {
  for (let i = 0; i < 50; i++) { if ((await kids(cont)).length === n) return; await settle(100); }
  throw new Error(`expected ${n} blocks in the container, found ${JSON.stringify(await kids(cont))}`);
}
// A click on an empty spot of the frame, below the content.
async function emptyClick() {
  const f = await frame();
  const h = await f.evaluate(() => document.documentElement.scrollHeight);
  const y = await toPage(f, 20, Math.max(h - 5, 5));
  await p.mouse.click(y.x, y.y);
}
const endEdit = async () => { await (await frame()).evaluate(() => document.activeElement?.blur?.()); await settle(700); };
const device = () => p.evaluate(() => [...document.querySelectorAll("[data-hm-bs-device]")].map((e) => e.getAttribute("aria-pressed")).join(","));

// A fresh draft page built in the builder.
await p.goto(`${base}/admin/entities`);
const token = await p.evaluate(() => document.querySelector("#create-menu input[name=_csrf]").value);
const durl = await p.evaluate(async (t) => (await fetch("/admin/entities/drafts", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: t, type: "page" }) })).url, token);
const did = durl.match(/entities\/([0-9a-f-]{36})/)?.[1];
if (!did) throw new Error("no draft was created: " + durl);
await p.goto(`${base}/admin/entities/${did}/edit?qa=1`, { waitUntil: "load" });
await p.waitForFunction(() => !!window.__hmBuilder, null, { timeout: 15000 });
await settle(1500);

await check("A1 Enter splits and the keys typed at once land in the new block", async () => {
  const c = await fresh("seed");
  const at = await bp(c.id);
  await p.mouse.dblclick(at.x, at.y);
  await waitEditing(c.id);
  await p.keyboard.press("End");
  await p.keyboard.type("first line");
  await p.keyboard.press("Enter");
  await p.keyboard.type("second para"); // no wait: the frame buffers the keys until the new block is ready
  await waitKids(c.cont, 2);
  await until(async () => (await kids(c.cont))[1]?.text === "second para");
  await settle(500);
  if (await p.locator(".hm-pe__fmt").first().isVisible()) throw new Error("the format bar shows while typing a caret");
  const k = await kids(c.cont);
  if (!k[0].text.endsWith("first line") || k[0].id !== c.id) throw new Error("block 1: " + JSON.stringify(k[0]));
  if (k[1].t !== "text" || k[1].text !== "second para") throw new Error("block 2: " + JSON.stringify(k[1]));
  if (await insertTab()) throw new Error("the Insert tab opened");
  const act = await p.evaluate(() => document.activeElement?.closest?.("[data-hm-bs-palette]") ? "palette" : document.activeElement?.type === "search" ? "search" : "");
  if (act) throw new Error("the Insert search took the focus: " + act);
  return "two blocks, no Insert tab";
});

await check("A2 Enter mid-text: head stays, tail moves, next key at index 0", async () => {
  const c = await fresh("abcdef");
  const at = await bp(c.id);
  await p.mouse.dblclick(at.x, at.y);
  await waitEditing(c.id);
  await p.keyboard.press("Home");
  for (let i = 0; i < 3; i++) await p.keyboard.press("ArrowRight");
  await p.keyboard.press("Enter");
  await p.keyboard.type("X");
  await waitKids(c.cont, 2);
  await until(async () => (await kids(c.cont))[1]?.text === "Xdef");
  const k = await kids(c.cont);
  if (k[0].text !== "abc" || k[1].text !== "Xdef") throw new Error(JSON.stringify(k));
  return "abc | Xdef";
});

await check("A2 Enter at the end of a Heading adds an empty Text after it", async () => {
  const c = await fresh("Title", "Heading");
  const at = await bp(c.id);
  await p.mouse.dblclick(at.x, at.y);
  await waitEditing(c.id);
  await p.keyboard.press("End");
  await p.keyboard.press("Enter");
  await waitKids(c.cont, 2);
  let k = await kids(c.cont);
  if (k[0].t !== "heading" || k[0].text !== "Title") throw new Error("heading changed: " + JSON.stringify(k[0]));
  if (k[1].t !== "text" || k[1].text !== "") throw new Error("the new block: " + JSON.stringify(k[1]));
  await waitEditing(k[1].id);
  await p.keyboard.type("t");
  await until(async () => (await kids(c.cont))[1]?.text === "t");
  k = await kids(c.cont);
  if (k[1].text !== "t") throw new Error("the key did not land in the new Text: " + JSON.stringify(k));
  return "heading kept, t typed in the new Text";
});

await check("undo: one Ctrl+Z undoes the split", async () => {
  const c = await fresh("joined text");
  const at = await bp(c.id);
  await p.mouse.dblclick(at.x, at.y);
  await waitEditing(c.id);
  await p.keyboard.press("Home");
  for (let i = 0; i < 6; i++) await p.keyboard.press("ArrowRight");
  await p.keyboard.press("Enter");
  await waitKids(c.cont, 2);
  await waitEditing((await kids(c.cont))[1].id);
  await p.keyboard.press("Escape");
  await settle(600);
  await p.keyboard.press("Control+z");
  await waitKids(c.cont, 1);
  const k = await kids(c.cont);
  if (k[0].text !== "joined text") throw new Error(JSON.stringify(k));
  return "one node holding the joined text";
});

await check("Shift+Enter adds a line break and keeps editing", async () => {
  const c = await fresh("one");
  const at = await bp(c.id);
  await p.mouse.dblclick(at.x, at.y);
  await waitEditing(c.id);
  await p.keyboard.press("End");
  await p.keyboard.press("Shift+Enter");
  await p.keyboard.type("two");
  await settle(300);
  if (!(await editing(c.id))) throw new Error("the edit ended");
  const html = await (await frame()).evaluate(`${EL(c.id)}.innerHTML`);
  if (!/<br/.test(html)) throw new Error("no <br> in " + html);
  await endEdit();
  if ((await kids(c.cont)).length !== 1) throw new Error("Shift+Enter split the block");
  return "br kept, one block";
});

await check("A3 single keys do nothing right after a text edit", async () => {
  const c = await fresh("quiet");
  for (const how of ["esc", "empty click"]) {
    const at = await bp(c.id);
    await p.mouse.dblclick(at.x, at.y);
    await waitEditing(c.id);
    if (how === "esc") { await p.keyboard.press("Escape"); await waitEditing(c.id, false); }
    else {
      await emptyClick();
      await waitEditing(c.id, false);
    }
    await settle(500);
    if ((await p.evaluate(() => window.__hmBuilder.selected())) !== c.id) throw new Error(`${how}: the text is not selected, so quiet is not what keeps the keys inert`);
    const dev = await device();
    await p.keyboard.press("a");
    await p.keyboard.press("1");
    await p.keyboard.press("Backspace");
    await settle(500);
    if (await insertTab()) throw new Error(`${how}: the Insert tab opened`);
    if ((await device()) !== dev) throw new Error(`${how}: the device changed`);
    if (!(await byId(c.id))) throw new Error(`${how}: the block was deleted`);
  }
  return "Insert tab shut, device kept, block kept";
});

await check("A3 a Navigator pick that ends an edit keeps single keys on", async () => {
  const c = await fresh("pick");
  const at = await bp(c.id);
  await p.mouse.dblclick(at.x, at.y);
  await waitEditing(c.id);
  await p.locator(`[data-hm-bs-tree] [role="treeitem"][data-id="${c.cont.id}"]`).click();
  await waitEditing(c.id, false);
  await settle(300);
  const dev = await device();
  await p.keyboard.press(dev.split(",")[1] === "true" ? "1" : "2"); // the other device
  await p.waitForFunction((d) => [...document.querySelectorAll("[data-hm-bs-device]")].map((e) => e.getAttribute("aria-pressed")).join(",") !== d, dev, { timeout: 3000 });
  await p.keyboard.press("1");
  return "the device key worked after the pick";
});

await check("A4 a click on selected text edits at the click point", async () => {
  const c = await fresh("alphabet soup");
  await p.locator(`[data-hm-bs-tree] [role="treeitem"][data-id="${c.cont.id}"]`).click(); // the text is not selected now
  await settle(500);
  if ((await p.evaluate(() => window.__hmBuilder.selected())) === c.id) throw new Error("the text is still selected");
  let at = await pt(c.id, 0.6);
  await p.mouse.click(at.x, at.y);
  await settle(700);
  const sel = await p.evaluate(() => window.__hmBuilder.selected());
  if (sel !== c.id) throw new Error(`one click selected ${sel}, not the text ${c.id} (container ${c.cont.id})`);
  if (await editing(c.id)) throw new Error("a single click on an unselected block started an edit");
  at = await pt(c.id, 0.7);
  await p.mouse.click(at.x, at.y);
  await waitEditing(c.id);
  const o = await (await frame()).evaluate(() => { const g = getSelection(); return { a: g.anchorOffset, n: g.anchorNode?.textContent.length, c: g.isCollapsed }; });
  if (!(o.a > 0 && o.a < o.n)) throw new Error("the caret is not inside the text: " + JSON.stringify(o));
  return `caret at ${o.a} of ${o.n}`;
});

await check("A4 deselect via the crumb, then a single click selects (no edit)", async () => {
  const c = await fresh("alphabet soup");
  if ((await p.evaluate(() => window.__hmBuilder.selected())) !== c.id) throw new Error("the text is not selected before the crumb");
  await p.locator("[data-hm-pe-strip] .hm-pe__crumb").first().click().catch(() => {});
  await settle(400);
  if ((await p.evaluate(() => window.__hmBuilder.selected())) === c.id) throw new Error("the crumb did not deselect");
  const at = await pt(c.id, 0.6);
  await p.mouse.click(at.x, at.y);
  await settle(700);
  const sel = await p.evaluate(() => window.__hmBuilder.selected());
  if (sel !== c.id) throw new Error(`one click selected ${sel}, not ${c.id}`);
  if (await editing(c.id)) throw new Error("a single click after a deselect started an edit");
  return "selected, not editing";
});

await check("A4 a drag across a word starts the edit; the bar has shortcut titles", async () => {
  const c = await fresh("alphabet soup");
  if ((await p.evaluate(() => window.__hmBuilder.selected())) !== c.id) throw new Error("the text is not selected before the crumb");
  await p.locator("[data-hm-pe-strip] .hm-pe__crumb").first().click().catch(() => {});
  await settle(400);
  if (await editing(c.id)) throw new Error("already editing");
  const a = await pt(c.id, 0.35), z = await pt(c.id, 0.7);
  await p.mouse.move(a.x, a.y);
  await p.mouse.down();
  await p.mouse.move(z.x, z.y, { steps: 6 });
  await p.mouse.up();
  await waitEditing(c.id);
  await settle(500);
  const dsel = await p.evaluate(() => window.__hmBuilder.selected());
  if (dsel !== c.id) throw new Error(`the drag edits ${c.id} but the host selection is ${dsel}`);
  const got = await (await frame()).evaluate(() => getSelection().toString());
  if (!got || !"alphabet soup".includes(got)) throw new Error("the selection is " + JSON.stringify(got));
  if (!(await p.locator(".hm-pe__fmt").first().isVisible())) throw new Error("the format bar is not visible");
  for (const [cmd, key] of [["bold", "B"], ["italic", "I"], ["underline", "U"], ["link", "K"]]) {
    const t = await p.locator(`.hm-pe__fmt button[data-cmd=${cmd}]`).first().getAttribute("title");
    if (!t?.includes("Ctrl/Cmd+" + key)) throw new Error(`${cmd} title ${JSON.stringify(t)}`);
  }
  return `selected ${JSON.stringify(got)}, bar titles ok`;
});

if (errors.length) { bad++; console.log("FAIL page errors: " + errors.slice(0, 3).join(" | ")); }
// Delete the draft this run made.
await p.goto(`${base}/admin/entities`).catch(() => {});
const del = await p.evaluate(async ([i, t]) => (await fetch(`/admin/entities/${i}/delete`, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: t }) })).status, [did, token]).catch((e) => String(e));
if (!(typeof del === "number" && del < 400)) { bad++; console.log("FAIL could not delete the draft: " + del); }
await b.close();
if (bad) { console.log(`${bad} check(s) failed`); process.exit(1); }
console.log("builder-text-edit: all checks passed");
