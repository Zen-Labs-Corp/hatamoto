// Mirrored admin and content direction: unsigned packages are allowed for an hour and an Arabic pack that
// carries admin text (ASCII "[ar] " marker, no real Arabic) is installed. Before it, in English at 1440, the
// sidebar sits at the left edge and a table header aligns to the start (left). With Profile language "ar" the
// dashboard, the entity list, General settings and a post's editor render dir=rtl: the sidebar's right edge
// meets the viewport's, the table header resolves to the right edge, nothing overflows horizontally at 1440
// and 390, light and dark. On the post editor (a post in locale en) the title and the body keep dir=ltr while
// the page is mirrored. A tooltip aligned to the end, shown by hovering, stays inside the viewport. On the dashboard probes built with the real classes
// show the mirrored switch knob, select chevrons, menu depth guide, drawer side and border, breadcrumb separator and sidebar border. The run puts the profile back
// to "Site default", removes the pack and switches unsigned packages off again, also after a failure.
// Run: SHOTS=<dir> PG_BIN=<postgres bin> bash scripts/admin-qa/run-local.sh admin-rtl.mjs   (SHOTS: where screenshots go)   Exit 1 on any problem.
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import zlib from "node:zlib";
import { launch, newSession, base, password } from "./lib.mjs";

const SHOTS = process.env.SHOTS || "";
if (SHOTS) fs.mkdirSync(SHOTS, { recursive: true });
const shot = (page, name) => (SHOTS ? page.screenshot({ path: path.join(SHOTS, name), fullPage: true }) : null);

let bad = 0;
const check = (ok, msg, detail = "") => {
  console.log(`${ok ? "PASS" : "FAIL"}  ${msg}${!ok && detail ? "  " + detail : ""}`);
  if (!ok) bad++;
};

// A zip with stored (uncompressed) entries: local headers, then the central directory.
function zip(files) {
  const parts = [];
  const central = [];
  let offset = 0;
  for (const [name, data] of Object.entries(files)) {
    const n = Buffer.from(name);
    const body = Buffer.from(data);
    const crc = zlib.crc32(body);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4); // version needed
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(body.length, 18);
    local.writeUInt32LE(body.length, 22);
    local.writeUInt16LE(n.length, 26);
    parts.push(local, n, body);
    const cen = Buffer.alloc(46);
    cen.writeUInt32LE(0x02014b50, 0);
    cen.writeUInt16LE(20, 4);
    cen.writeUInt16LE(20, 6);
    cen.writeUInt32LE(crc, 16);
    cen.writeUInt32LE(body.length, 20);
    cen.writeUInt32LE(body.length, 24);
    cen.writeUInt16LE(n.length, 28);
    cen.writeUInt32LE(offset, 42);
    central.push(cen, n);
    offset += local.length + n.length + body.length;
  }
  const dir = Buffer.concat(central);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(central.length / 2, 8);
  end.writeUInt16LE(central.length / 2, 10);
  end.writeUInt32LE(dir.length, 12);
  end.writeUInt32LE(offset, 16);
  return Buffer.concat([...parts, dir, end]);
}

// The admin entries of the shipped catalog, marked; "source" is the hash the core keeps of the English text.
const adminEnglish = JSON.parse(fs.readFileSync(new URL("../../backend/internal/i18n/catalog/admin.en.json", import.meta.url), "utf8"));
const sourceOf = (text) => crypto.createHash("sha256").update(text).digest("hex").slice(0, 16);
function pack() {
  const entries = adminEnglish.entries.filter((e) => !e.plural).map((e) => ({ id: e.id, text: "[ar] " + e.text, source: sourceOf(e.text) }));
  const files = {
    "language-pack.json": JSON.stringify({ tag: "ar", version: "1.0.0", format: 1 }),
    "catalog/public.json": JSON.stringify({ format: 1, scope: "public", locale: "ar", entries: [] }),
    "catalog/admin.json": JSON.stringify({ format: 1, scope: "admin", locale: "ar", entries }),
  };
  const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), "hm-adminrtl-")), "ar-1.0.0.hmp");
  fs.writeFileSync(file, zip(files));
  return file;
}

const locales = `${base}/admin/settings/locales`;
const profile = `${base}/admin/profile`;
const b = await launch("chromium");
const p = await newSession(b, { theme: "light", width: 1440 });
const post = (url, fields) => p.evaluate(async ([u, f]) => (await fetch(u, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams(f), redirect: "manual" })).type, [url, fields]);
const submit = (form) => Promise.all([p.waitForLoadState("load"), p.click(`${form} button[type=submit]`)]);
const setProfile = async (tag) => {
  await p.goto(profile);
  await p.selectOption("#admin-language-select", tag);
  await submit("form[action$='/profile/language']");
};
// A pack change reaches the language store after a short lag: reload until ok() holds.
const until = async (url, ok) => {
  for (let i = 0; i < 20; i++) {
    await p.goto(url);
    if (await ok()) return true;
    await p.waitForTimeout(500);
  }
  return false;
};
const noOverflow = (s) => s.evaluate(() => document.documentElement.scrollWidth <= innerWidth);
// The first labelled table header (not the select-all column): its text-align, and the distance of its text from the header's right edge.
const thInfo = (s) =>
  s.evaluate(() => {
    const th = document.querySelector("table thead th:not(.hm-table__check)");
    if (!th) return null;
    const r = document.createRange();
    r.selectNodeContents(th);
    return { align: getComputedStyle(th).textAlign, gapRight: th.getBoundingClientRect().right - r.getBoundingClientRect().right, gapLeft: r.getBoundingClientRect().left - th.getBoundingClientRect().left };
  });
// A tooltip aligned to the end: hover the control past the tip's 300ms delay, then read the ::after box it
// shows (null: no visible control on the page). A hidden pseudo-element has no used values, so it must be shown.
const tooltipBox = async (s) => {
  const el = s.locator('[data-tooltip-align="end"]:visible').first();
  if (!(await el.count())) return null;
  await el.hover();
  await s.waitForTimeout(500);
  const box = await el.evaluate((e) => {
    const cs = getComputedStyle(e, "::after");
    const left = e.getBoundingClientRect().left + parseFloat(cs.left);
    const width = parseFloat(cs.width);
    return { shown: cs.display !== "none", left, right: left + width, vw: innerWidth };
  });
  await s.mouse.move(0, 0);
  return box;
};
// The mirrored overrides of this step, read from probe elements built with the real component classes
// (a real page may not hold a drawer, a menu tree or a two-level breadcrumb).
const mirrorProbe = (s) =>
  s.evaluate(() => {
    const host = document.createElement("div");
    host.innerHTML =
      '<label class="hm-field__check hm-switch"><input id="p-off" class="hm-field__box" type="checkbox" role="switch"></label>' +
      '<label class="hm-field__check hm-switch"><input id="p-on" class="hm-field__box" type="checkbox" role="switch" checked></label>' +
      '<select id="p-sel" class="hm-field__control"><option>a</option></select>' +
      '<button id="p-trig" type="button" class="hm-select__trigger">a</button>' +
      '<ol class="hm-topbar__crumbs"><li>a</li><li id="p-crumb">b</li></ol>' +
      '<div class="hm-menuform" data-hm-js><div id="p-tree" class="hm-menutree__item">a</div></div>' +
      '<dialog id="p-drawer" class="hm-dialog" data-side="end"><div class="hm-dialog__panel">x</div></dialog>';
    document.body.append(host);
    const drawer = host.querySelector("#p-drawer");
    drawer.show();
    const dcs = getComputedStyle(drawer);
    const dr = drawer.getBoundingClientRect();
    const sb = getComputedStyle(document.querySelector("#hm-sidebar"));
    const out = {
      knobOn: getComputedStyle(host.querySelector("#p-on"), "::after").transform,
      knobOff: getComputedStyle(host.querySelector("#p-off"), "::after").transform,
      crumb: getComputedStyle(host.querySelector("#p-crumb"), "::before").content,
      tree: getComputedStyle(host.querySelector("#p-tree")).backgroundPosition,
      select: getComputedStyle(host.querySelector("#p-sel")).backgroundPosition,
      trigger: getComputedStyle(host.querySelector("#p-trig")).backgroundPosition,
      drawer: { left: dr.left, right: dr.right, vw: innerWidth, borderL: dcs.borderLeftWidth, borderR: dcs.borderRightWidth, anim: dcs.animationName },
      sidebar: { borderL: sb.borderLeftWidth, borderR: sb.borderRightWidth },
    };
    host.remove();
    return out;
  });
// The first value of a background-position: the chevron sits at the left edge when it is a small px offset, not "100%"/calc.
const chevronAtLeft = (pos) => /^\d+(\.\d+)?px /.test(pos);

try {
  // 1. Allow unsigned packages for an hour.
  await p.goto(`${base}/admin/plugins/security`);
  const csrf = await p.locator("form[action$='/plugins/unsigned'] input[name=_csrf]").inputValue();
  const host = await p.locator("form[action$='/plugins/unsigned']").getAttribute("data-hm-gate-host");
  await post("/admin/plugins/unsigned", { _csrf: csrf, understand: "1", host, password, duration: "1h" });
  await p.goto(`${base}/admin/plugins/security`);
  check((await p.locator("form[action$='/plugins/unsigned/off']").count()) === 1, "unsigned packages are allowed");

  // 2. English at 1440 before the pack: the sidebar at the left edge, the header aligned to the start.
  await p.goto(`${base}/admin`);
  check((await p.evaluate(() => document.documentElement.dir)) === "", "English: the page has no dir");
  const left = await p.evaluate(() => document.querySelector("#hm-sidebar").getBoundingClientRect().left);
  check(Math.abs(left) < 2, "English: the sidebar is at the left edge", String(left));
  await shot(p, "admin-rtl-before-dashboard.png");
  await p.goto(`${base}/admin/entities`);
  const th0 = await thInfo(p);
  check(th0 !== null && ["left", "start"].includes(th0.align), "English: the table header aligns to the start", JSON.stringify(th0));
  await shot(p, "admin-rtl-before-entities.png");
  const postHref = await p.locator('a[href$="/edit"]').first().getAttribute("href");
  check(!!postHref, "a post to edit exists", String(postHref));

  // 3. Install the pack, wait for the store, choose Arabic on Profile.
  await p.goto(`${locales}/packs/install`);
  await p.setInputFiles("#language-pack-file", pack());
  await submit("form[enctype='multipart/form-data']");
  const row = await p.locator("#language-packs").innerText();
  check(row.includes("Arabic") && row.includes("In use"), "the packs row shows Arabic and In use", row);
  check(await until(profile, async () => (await p.locator("#admin-language-select option").allInnerTexts()).some((t) => t.includes("Arabic"))), "the Profile card offers Arabic");
  await setProfile("ar");

  // 4. Mirrored pages, light and dark, 1440 and 390. The post editor has no sidebar and no table.
  const pages = [["dashboard", `${base}/admin`, true, false], ["entities", `${base}/admin/entities`, true, true], ["general", `${base}/admin/settings/general`, true, false], ["editor", `${base}${postHref}`, false, false]];
  for (const [theme, width] of [["light", 1440], ["light", 390], ["dark", 1440], ["dark", 390]]) {
    const s = await newSession(b, { theme, width });
    for (const [name, url, sidebar, table] of pages) {
      const tag = `${name} ${theme}-${width}`;
      await s.goto(url);
      check((await s.evaluate(() => document.documentElement.dir)) === "rtl", `${tag}: the page is dir=rtl`);
      check(await noOverflow(s), `${tag}: no horizontal overflow`);
      if (sidebar && width === 1440) {
        const right = await s.evaluate(() => [document.querySelector("#hm-sidebar").getBoundingClientRect().right, innerWidth]);
        check(Math.abs(right[0] - right[1]) < 2, `${tag}: the sidebar's right edge meets the viewport's`, right.join(" vs "));
      }
      if (table && width === 1440) {
        const th = await thInfo(s);
        check(th !== null && ["start", "right"].includes(th.align) && th.gapRight < th.gapLeft, `${tag}: the table header resolves to the right edge`, JSON.stringify(th));
      }
      if (name === "editor") {
        for (const sel of ["#name", ".hm-ed__content"]) {
          check((await s.locator(sel).first().getAttribute("dir")) === "ltr", `${tag}: ${sel} keeps dir=ltr`);
        }
      }
      const tip = await tooltipBox(s);
      if (tip) check(tip.shown && tip.left >= -1 && tip.right <= tip.vw + 1, `${tag}: the end-aligned tooltip shows and stays in the viewport`, JSON.stringify(tip));
      if (name === "dashboard") {
        const m = await mirrorProbe(s);
        check(m.knobOn === "matrix(1, 0, 0, 1, -14, 0)", `${tag}: the checked switch knob moves to the left`, m.knobOn);
        check(m.knobOff === "none", `${tag}: the unchecked switch knob stays put`, m.knobOff);
        check(chevronAtLeft(m.select), `${tag}: the select chevron is on the left`, m.select);
        check(chevronAtLeft(m.trigger), `${tag}: the select trigger chevron is on the left`, m.trigger);
        check(m.tree.startsWith("100%") || m.tree.startsWith("right"), `${tag}: the menu depth guide is on the right`, m.tree);
        check(m.drawer.left < 1 && m.drawer.right < m.drawer.vw, `${tag}: the drawer opens at the left (end) edge`, JSON.stringify(m.drawer));
        check(m.drawer.borderR === "1px" && m.drawer.borderL === "0px", `${tag}: the drawer border is on its right (page) side`, JSON.stringify(m.drawer));
        check(m.drawer.anim === "hm-drawer-in-rtl", `${tag}: the drawer slides in from the left`, m.drawer.anim);
        if (width === 1440) {
          check(m.crumb === '"\u2039"', `${tag}: the breadcrumb separator points left`, m.crumb);
          check(m.sidebar.borderL === "1px" && m.sidebar.borderR === "0px", `${tag}: the sidebar border is on its left (page) side`, JSON.stringify(m.sidebar));
        }
      }
      await shot(s, `admin-rtl-${name}-${width}-${theme}.png`);
    }
    await s.context().close();
  }
} finally {
  // Never leave the profile on a choice, the pack installed or unsigned packages allowed.
  try {
    await p.goto(profile);
    if ((await p.locator("#admin-language-select").count()) === 1) await setProfile("");
  } catch (e) {
    console.log("cleanup of the profile language failed: " + e.message);
    bad++;
  }
  try {
    await p.goto(`${locales}/packs/remove/ar`);
    if ((await p.locator("form[action$='/packs/remove/ar']").count()) === 1) await submit("form[action$='/packs/remove/ar']");
    await p.goto(`${base}/admin/plugins/security`);
    const off = p.locator("form[action$='/plugins/unsigned/off']");
    if (await off.count()) await Promise.all([p.waitForLoadState("load"), off.locator("button[type=submit]").click()]);
  } catch (e) {
    console.log("cleanup of the pack failed: " + e.message);
    bad++;
  }
  await b.close();
}
console.log(bad ? `\n${bad} problem(s)` : "\nok");
process.exit(bad ? 1 : 0);
