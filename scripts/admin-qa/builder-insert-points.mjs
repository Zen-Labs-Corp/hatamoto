// Insertion points and section strips on a fresh draft page: a Container with a Text inside (the Insert tab's own tiles).
//   B1  the "+" before and after the Text sit on its top and bottom edge, centred on it (not left and right of it)
//   B2  with nothing selected, a container hugging its child still offers a "+" on each side of the child
//   B3  a double click and a drag-select on a word at the section's top and bottom edge reach the text (no "Add a section" picker opens),
//       and a boundary with no room off content never takes the pointer
//   B4  the strips of the selected section stay inside its content width, with a compact "+" and the aria-label that names them
//   B5  hovering the section shows the line (tooltip on it); Tab reaches a "+" centred on its line with a visible focus ring; Enter opens "Add a section"
//   B6  a padded section: the selected edges' "+" stays clickable (not under the padding handle)
// Local only (run-local.sh builds a throwaway instance; the draft stays there, nothing is saved by hand):
//   PG_BIN=<pg bin dir> bash scripts/admin-qa/run-local.sh builder-insert-points.mjs
// Exit 1 on any problem.
import { launch, newSession, base } from "./lib.mjs";

const b = await launch("chromium");
const p = await newSession(b, { theme: "light", width: 1920, bypassCSP: true });
const settle = (ms = 300) => p.waitForTimeout(ms);
let bad = 0;
const errors = [];
p.on("pageerror", (e) => errors.push(e.message));

async function check(name, fn) {
  try { console.log(`ok   ${name}: ${await fn()}`); }
  catch (e) {
    bad++; console.log(`FAIL ${name}: ${String(e.message || e).split("\n").slice(0, process.env.QA_VERBOSE ? 30 : 1).join(" | ")}`);
    await p.mouse.up().catch(() => {});
    for (let i = 0; i < 2; i++) { await p.keyboard.press("Escape").catch(() => {}); await settle(200); }
  }
}
const need = (ok, msg) => { if (!ok) throw new Error(msg); };

const flat = (ns) => ns.flatMap((n) => [n, ...flat(n.c ?? [])]);
const nodes = async () => flat((await p.evaluate(() => window.__hmBuilder.doc())).nodes);
async function frame() {
  for (const f of p.frames()) {
    if (f === p.mainFrame() || f.url() === "about:blank") continue;
    if (await (await f.frameElement()).isVisible()) return f;
  }
  throw new Error("no visible canvas frame");
}
// A node's element rect and padding in the frame, mapped to page coordinates.
async function boxOf(id) {
  const f = await frame();
  const r = await f.evaluate((nid) => {
    const n = document.querySelector(`[data-hm-node="${nid}"]`);
    const e = n && (n.matches("[data-hm-prop]") ? n : n.querySelector("[data-hm-prop]") || n);
    e.scrollIntoView({ block: "center" });
    const b = e.getBoundingClientRect(), c = getComputedStyle(n);
    return { x: b.x, y: b.y, w: b.width, h: b.height, pt: c.paddingTop, pb: c.paddingBottom, pl: c.paddingLeft, pr: c.paddingRight, display: c.display };
  }, id);
  const box = await (await f.frameElement()).boundingBox();
  const k = box.width / (await f.evaluate(() => innerWidth));
  return { ...r, x: box.x + r.x * k, y: box.y + r.y * k, w: r.w * k, h: r.h * k, k };
}
const rectOf = (loc) => loc.first().evaluate((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; });
const dialog = () => p.getByRole("dialog", { name: "Add a section" });
const editing = async (id) => (await frame()).evaluate((nid) => { const n = document.querySelector(`[data-hm-node="${nid}"]`); const e = n && (n.matches("[data-hm-prop]") ? n : n.querySelector("[data-hm-prop]")); return !!e && e.hasAttribute("contenteditable"); }, id);

// A fresh draft: Container, then Text inside it.
await p.goto(`${base}/admin/entities`);
const token = await p.evaluate(() => document.querySelector("#create-menu input[name=_csrf]").value);
const durl = await p.evaluate(async (t) => (await fetch("/admin/entities/drafts", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: t, type: "page" }) })).url, token);
const id = durl.match(/entities\/([0-9a-f-]{36})/)?.[1];
if (!id) { console.log(`FAIL no draft made: ${durl}`); process.exit(1); }
await p.goto(`${base}/admin/entities/${id}/edit?qa=1`, { waitUntil: "load" });
await p.waitForFunction(() => !!window.__hmBuilder, null, { timeout: 15000 });
await settle(1500);
await p.locator('[data-hm-bs-ltab="add"]').first().click();
await settle(600);
for (const k of ["container", "text"]) {
  await p.locator(`[data-hm-bs-palette] [data-pal="${k}"]`).first().click();
  await settle(1500);
}
const ns = await nodes();
const sect = ns.find((n) => n.t === "container");
const text = ns.find((n) => n.t === "text");
if (!sect || !text) { console.log(`FAIL setup: nodes ${ns.map((n) => n.t).join(",")}`); process.exit(1); }

const plus = (which) => p.locator(`[data-hm-pe-plus][aria-label^="Add ${which} "]`);
const centre = (r) => ({ x: r.x + r.w / 2, y: r.y + r.h / 2 });

await check("precondition: the container hugs its text", async () => {
  const c = await boxOf(sect.id);
  need(c.pt === "0px" && c.pb === "0px", `container padding is ${c.pt} / ${c.pb}, the hugging repro is gone`);
  return `display ${c.display}, padding 0`;
});

await check("B1 the + before and after the Text sit on its top and bottom edge", async () => {
  await p.locator('[data-hm-pe-strip] .hm-pe__crumb').last().click().catch(() => {});
  await settle(500);
  const t = await boxOf(text.id), c = await boxOf(sect.id);
  const before = await plus("before").count(), after = await plus("after").count();
  need(before && after, `buttons before ${before}, after ${after}`);
  const a = centre(await rectOf(plus("before").locator(".hm-pe__plusmark")));
  const z = centre(await rectOf(plus("after").locator(".hm-pe__plusmark")));
  need(Math.abs(a.y - z.y) >= t.h - 2, `the two marks are ${Math.abs(a.y - z.y).toFixed(1)} px apart in y, the text is ${t.h.toFixed(1)} px tall`);
  need(a.y >= c.y - 1 && a.y <= t.y + 1, `before mark y ${a.y.toFixed(1)} not within [${c.y.toFixed(1)}, ${t.y.toFixed(1)}]`);
  need(z.y >= t.y + t.h - 1 && z.y <= c.y + c.h + 1, `after mark y ${z.y.toFixed(1)} not within [${(t.y + t.h).toFixed(1)}, ${(c.y + c.h).toFixed(1)}]`);
  const cx = t.x + t.w / 2;
  need(Math.abs(a.x - cx) <= 2 && Math.abs(z.x - cx) <= 2, `mark x ${a.x.toFixed(1)} / ${z.x.toFixed(1)}, text centre ${cx.toFixed(1)}`);
  return `before y ${a.y.toFixed(0)}, after y ${z.y.toFixed(0)}, text ${t.y.toFixed(0)}..${(t.y + t.h).toFixed(0)}`;
});

await check("B2 page-level points never crowd out the container's own + (container selected, then nothing)", async () => {
  const out = [];
  for (const how of ["container", "page"]) {
    await p.locator("[data-hm-pe-strip] .hm-pe__crumb", { hasText: how === "page" ? /page/i : /container/i }).first().click();
    await settle(500);
    const t = await boxOf(text.id);
    const c = centre(t);
    await p.mouse.move(c.x, c.y); await settle(400);
    const before = await plus("before").count(), after = await plus("after").count();
    need(before && after, `container selected: before ${before}, after ${after}`);
    out.push(`${how}: ${before}/${after}`);
  }
  return out.join(", ");
});

await check("B3 a double click and a drag at the section's top and bottom edge reach the text", async () => {
  await p.locator("[data-hm-pe-strip] .hm-pe__crumb", { hasText: /page/i }).first().click().catch(() => {});
  const t = await boxOf(text.id);
  const c = await boxOf(sect.id);
  const mid = { x: c.x + c.w / 2, y: c.y + c.h / 2 };
  const x = t.x + Math.min(12, t.w / 4);
  const rows = [t.y + 3, t.y + t.h - 3];
  const out = [];
  for (const y of rows) {
    await p.locator("[data-hm-pe-strip] .hm-pe__crumb", { hasText: /page/i }).first().click().catch(() => {}); // nothing selected: no padding handle of a selected section on the edge
    await p.mouse.move(mid.x, mid.y); await settle(400); // hover the section first: its boundary strips show
    await p.mouse.move(x, y); await settle(300);
    const hit = await p.evaluate(([px, py]) => { const e = document.elementFromPoint(px, py); return e && !!e.closest("[data-hm-pe-gapline]"); }, [x, y]);
    need(!hit, `a section strip is under the pointer at y ${y.toFixed(0)}`);
    await p.mouse.dblclick(x, y); await settle(600);
    need(!(await dialog().isVisible().catch(() => false)), `dblclick at y ${y.toFixed(0)} opened the Add a section picker`);
    need(await editing(text.id), `dblclick at y ${y.toFixed(0)} did not start editing the text`);
    await p.keyboard.press("Escape"); await settle(400);
    await p.mouse.move(mid.x, mid.y); await settle(300);
    await p.mouse.move(x, y); await p.mouse.down(); await p.mouse.move(x + 40, y, { steps: 5 }); await p.mouse.up(); await settle(500);
    need(!(await dialog().isVisible().catch(() => false)), `drag-select at y ${y.toFixed(0)} opened the Add a section picker`);
    await p.keyboard.press("Escape"); await settle(300);
    out.push(`y ${y.toFixed(0)}`);
  }
  const live = await p.$$eval('[data-hm-pe-gapline][data-place="tight"] .hm-pe__pill', (ps) => ps.map((e) => getComputedStyle(e).pointerEvents));
  need(live.length > 0, "no tight boundary on the page: the inert-pill check has nothing to check");
  need(live.every((v) => v === "none"), `a tight boundary's pill takes the pointer: ${live.join(",")}`);
  return `${out.join(", ")}; ${live.length} tight pill(s) inert`;
});

await check("B4 the selected section's strips stay in its content width with a compact +", async () => {
  await p.keyboard.press("Escape"); await settle(300);
  await p.locator("[data-hm-pe-strip] .hm-pe__crumb", { hasText: /container/i }).first().click();
  await settle(500);
  const c = await boxOf(sect.id);
  await p.mouse.move(c.x + c.w / 2, c.y + c.h / 2); await settle(500);
  const lines = p.locator("[data-hm-pe-gapline][data-sel]");
  const n = await lines.count();
  need(n > 0, "no strip of the selected section");
  const left = c.x + parseFloat(c.pl) * c.k, right = c.x + c.w - parseFloat(c.pr) * c.k;
  const t = await boxOf(text.id); // the section's content column is the union of its child blocks (#516)
  const colL = Math.max(left, t.x), colR = Math.min(right, t.x + t.w);
  const out = [];
  for (let i = 0; i < n; i++) {
    const l = lines.nth(i);
    const r = await rectOf(l);
    need(r.x >= left - 1.5 && r.x + r.w <= right + 1.5, `strip ${i} spans ${r.x.toFixed(0)}..${(r.x + r.w).toFixed(0)}, content ${left.toFixed(0)}..${right.toFixed(0)}`);
    need(r.x >= colL - 1 && r.x + r.w <= colR + 1, `strip ${i} spans ${r.x.toFixed(0)}..${(r.x + r.w).toFixed(0)}, child blocks ${colL.toFixed(0)}..${colR.toFixed(0)}`);
    const pill = l.locator(".hm-pe__pill");
    const pr = await rectOf(pill);
    need(pr.w <= 24, `pill is ${pr.w.toFixed(0)} px wide`);
    need((await pill.textContent()).trim() === "+", "pill text is not '+'");
    const label = await l.getAttribute("aria-label");
    need(/^Add section/.test(label), `aria-label ${label}`);
    out.push(`${label} (${r.w.toFixed(0)} px row, ${pr.w.toFixed(0)} px pill)`);
  }
  return out.join("; ");
});

await check("B5 the + shows on hover, is centred, has a tooltip, takes Tab with a focus ring and Enter opens the picker", async () => {
  await p.keyboard.press("Escape"); await settle(300);
  await p.locator("[data-hm-pe-strip] .hm-pe__crumb", { hasText: /container/i }).first().click();
  await settle(500);
  const c = await boxOf(sect.id);
  await p.mouse.move(c.x + c.w / 2, c.y + c.h / 2); await settle(500);
  const lines = p.locator("[data-hm-pe-gapline][data-show]");
  need((await lines.count()) > 0, "hovering the section shows no add-section line");
  need((await lines.first().evaluate((e) => Number(getComputedStyle(e, "::before").opacity))) > 0, "the line is not visible on hover");
  need((await lines.first().getAttribute("title")) === "Add section", "no Add section tooltip");
  let focused = false;
  for (let i = 0; i < 80 && !focused; i++) {
    await p.keyboard.press("Tab");
    focused = await p.evaluate(() => !!document.activeElement?.matches?.("[data-hm-pe-gapline]"));
  }
  need(focused, "Tab never reached an add-section control");
  const row = await rectOf(p.locator("[data-hm-pe-gapline]:focus")), pill = await rectOf(p.locator("[data-hm-pe-gapline]:focus .hm-pe__pill"));
  const place = await p.locator("[data-hm-pe-gapline]:focus").getAttribute("data-place");
  need(place === "side" || Math.abs(pill.x + pill.w / 2 - (row.x + row.w / 2)) <= 1.5, `+ centre ${(pill.x + pill.w / 2).toFixed(0)} is not the line centre ${(row.x + row.w / 2).toFixed(0)}`); // a tight or gap boundary keeps the pill centred; a side one sits beside the content, a collision moves it
  const ring = await p.evaluate(() => { const s = getComputedStyle(document.activeElement.querySelector(".hm-pe__pill")); return { w: parseFloat(s.outlineWidth), st: s.outlineStyle, o: s.opacity }; });
  need(ring.st !== "none" && ring.w > 0 && Number(ring.o) > 0, `no visible focus ring (${ring.st} ${ring.w}px, opacity ${ring.o})`);
  await p.keyboard.press("Enter"); await settle(600);
  need(await dialog().isVisible().catch(() => false), "Enter did not open the Add a section dialog");
  await p.keyboard.press("Escape"); await settle(300);
  return `centred, tooltip, ring ${ring.w}px ${ring.st}, Enter opens the picker`;
});

await check("B6 a padded section: the selected section's + on a hovered edge is visible and takes the click (not inert under the padding handle)", async () => {
  await p.locator("[data-hm-pe-strip] .hm-pe__crumb", { hasText: /container/i }).first().click();
  await settle(500);
  await p.locator('[data-hm-bs-panel] [role="tab"][data-tab="style"]').first().click();
  for (const side of ["top", "bottom"]) {
    const f = p.locator(`.hm-bs-bm__p input[data-side="${side}"]`).first();
    await f.waitFor({ state: "visible", timeout: 3000 });
    await f.fill("96"); await f.press("Enter"); await f.blur();
    await settle(300);
  }
  const c = await boxOf(sect.id);
  await p.mouse.move(c.x + c.w / 2, c.y + c.h / 2 + 40); await settle(200);
  await p.mouse.move(c.x + c.w / 2, c.y + c.h / 2, { steps: 8 }); await settle(500);
  const sel = p.locator("[data-hm-pe-gapline][data-sel][data-show]");
  need((await sel.count()) > 0, `hovering the padded selected section shows no pill on its edges: ${await p.locator("[data-hm-pe-gapline]").evaluateAll((e) => e.map((x) => [x.dataset.sel, x.dataset.show, x.dataset.place, x.style.top].join("/")))}`);
  const out = [];
  for (let i = 0; i < (await sel.count()); i++) {
    const g = sel.nth(i);
    const place = await g.getAttribute("data-place");
    if (place === "tight") continue; // no band at all (a boundary at the page edge): keyboard only, by design
    const r = centre(await rectOf(g.locator(".hm-pe__pill")));
    const hit = await g.evaluate((e, pt) => e.contains(document.elementFromPoint(pt.x, pt.y)), r);
    need(hit, `the ${place} pill at ${r.x.toFixed(0)},${r.y.toFixed(0)} is covered by something else (the padding handle?)`);
    out.push(place);
  }
  need(out.length > 0, "every selected-edge pill is tight: none takes the click");
  return `clickable selected-edge pills: ${out.join(", ")}`;
});

if (errors.length) { bad++; console.log("FAIL page errors: " + errors.slice(0, 3).join(" | ")); }
await b.close();
console.log(bad ? `${bad} problem(s)` : "builder-insert-points: all checks passed");
process.exit(bad ? 1 : 0);
