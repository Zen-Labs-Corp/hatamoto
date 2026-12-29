// View the site on a date: the top-bar control, the past-view bar on the public site, and the History page.
// Owner: opens the site as it was yesterday in a new tab, checks the bar, inert forms and noindex, then returns to today.
// Editor (QA_ROLE=editor): no control and no History page.
// Screenshots go to SHOTS_DIR (default: the results dir).
// node scripts/admin-qa/time-travel-view.mjs      Exit 1 when a check fails.
import path from "node:path";
import fs from "node:fs";
import { launch, newSession, writeResult, base, role, outDir } from "./lib.mjs";

const shots = process.env.SHOTS_DIR || outDir;
fs.mkdirSync(shots, { recursive: true });
const b = await launch("chromium");
const p = await newSession(b, { theme: "light", width: 1440 });
const checks = {};
let bad = 0;
async function check(name, fn) {
  try { checks[name] = { ok: true, detail: await fn() }; }
  catch (e) { checks[name] = { ok: false, detail: String(e.message || e).split("\n")[0] }; bad++; }
  console.log(`${checks[name].ok ? "ok  " : "FAIL"} ${name}: ${checks[name].detail}`);
}
const shot = (page, name) => page.screenshot({ path: path.join(shots, name + ".png") });

if (role === "editor") {
  await check("editor has no View site on a date control", async () => {
    await p.goto(base + "/admin/entities");
    const n = await p.locator('[popovertarget="hm-viewondate"]').count();
    if (n) throw new Error("control shown to an editor");
    return "no control";
  });
  await check("editor gets 403 on /admin/history", async () => {
    const r = await p.goto(base + "/admin/history");
    if (r.status() !== 403) throw new Error("status " + r.status());
    return "403";
  });
} else {
  let pub;
  await check("top-bar control opens the site in a new tab on a past date", async () => {
    await p.goto(base + "/admin/entities");
    await p.click('[popovertarget="hm-viewondate"]');
    await shot(p, "topbar-popover");
    const yesterday = new Date(Date.now() - 86400000).toISOString().slice(0, 10);
    await p.fill("#viewondate-date", yesterday);
    await p.fill("#viewondate-time", "12:00");
    [pub] = await Promise.all([p.context().waitForEvent("page"), p.click('#hm-viewondate button[type="submit"]')]);
    await pub.waitForURL((u) => u.href !== "about:blank");
    await pub.waitForLoadState("load");
    return pub.url();
  });
  await check("past-view bar: region, Viewing, step links, Back to today", async () => {
    const bar = pub.locator(".hm-asof-bar");
    if ((await bar.count()) !== 1) throw new Error("bars: " + (await bar.count()));
    if ((await bar.getAttribute("role")) !== "region" || (await bar.getAttribute("aria-label")) !== "Past view") throw new Error("role/label");
    if (!(await bar.innerText()).includes("Viewing")) throw new Error("no Viewing text");
    const prev = (await bar.getByText("Previous change").count()) > 0;
    if (!prev) throw new Error("no Previous change link or disabled span");
    const back = await bar.getByRole("link", { name: /Back to today/ }).getAttribute("href");
    if (!/^\/-\/as-of\?when=off&next=/.test(back)) throw new Error("back href " + back);
    await shot(pub, "past-view-bar-public");
    return back;
  });
  await check("forms are inert and the page is noindex", async () => {
    const forms = await pub.$$eval("form", (fs) => fs.map((f) => f.hasAttribute("inert")));
    if (forms.some((x) => !x)) throw new Error("a form is not inert");
    const r = await pub.request.get(pub.url());
    const robots = r.headers()["x-robots-tag"] || "";
    if (!/noindex/.test(robots)) throw new Error("X-Robots-Tag: " + robots);
    return `${forms.length} forms inert, ${robots}`;
  });
  await check("Back to today clears the bar", async () => {
    await Promise.all([pub.waitForLoadState("load"), pub.getByRole("link", { name: /Back to today/ }).click()]);
    await pub.waitForLoadState("load");
    if (await pub.locator(".hm-asof-bar").count()) throw new Error("bar still shown");
    await pub.close();
    return "no bar";
  });
  await check("History page: View site here opens in a new tab", async () => {
    await p.goto(base + "/admin/history");
    await shot(p, "history-page");
    const btn = p.locator("main a", { hasText: "View site here" }).first();
    if (!(await btn.count())) return "no changes in seed data; button not checked";
    if ((await btn.getAttribute("target")) !== "_blank") throw new Error("target " + (await btn.getAttribute("target")));
    const rel = (await btn.getAttribute("rel")) || "";
    if (!/noopener/.test(rel)) throw new Error("rel " + rel);
    const href = (await btn.getAttribute("href")) || "";
    const next = new URL(href, base).searchParams.get("next") || "";
    if (!next.startsWith("/") || next.startsWith("//")) throw new Error("next " + next);
    return "target=_blank rel=" + rel + " next=" + next;
  });
  await check("past-view bar in the admin-side tab (site opened from History)", async () => {
    await p.goto(base + "/admin/history");
    const btn = p.locator("main a", { hasText: "View site here" }).first();
    if (!(await btn.count())) return "no changes in seed data; skipped";
    const [tab] = await Promise.all([p.context().waitForEvent("page"), btn.click()]);
    await tab.waitForURL((u) => u.href !== "about:blank");
    await tab.waitForLoadState("load");
    // The live "/" may come from the browser cache (it carries no Vary: Cookie); a reload revalidates it.
    await tab.reload({ waitUntil: "load" });
    if ((await tab.locator(".hm-asof-bar").count()) !== 1) throw new Error("no bar at " + tab.url() + ": " + (await tab.title()) + " " + (await tab.locator("body").innerText()).slice(0, 120).replace(/\n/g, " "));
    const path = new URL(tab.url()).pathname;
    await shot(tab, "past-view-bar-from-history");
    await Promise.all([tab.waitForLoadState("load"), tab.getByRole("link", { name: /Back to today/ }).click()]);
    await tab.close();
    return "bar shown at " + path + ", returned to today";
  });
}
await b.close();
writeResult("time-travel-view.json", { role, base, checks });
console.log(`\n${bad} failing`);
process.exit(bad ? 1 : 0);
