// Admin language end to end: unsigned packages are allowed for an hour, a Dutch pack that carries admin
// text (ASCII "[nl] " marker, no real Dutch) is installed and its row on Settings > Locales shows "In use".
// The Admin language card of Profile then offers Dutch; choosing it makes the page lang="nl" and the card
// title start with the marker. Back on "Site default", the owner picks Dutch as the site default on Locales
// and the profile page follows it. Both cards have no horizontal overflow at 1440 and 390, light and dark.
// After the pack is removed the default card shows its notice and pages render lang="en". The run puts the
// default back to English, the profile back to "Site default", removes the pack and switches unsigned
// packages off again, also after a failure.
// Run: SHOTS=<dir> PG_BIN=<postgres bin> bash scripts/admin-qa/run-local.sh admin-language.mjs   (SHOTS: where screenshots go)   Exit 1 on any problem.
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
// SourceHash framing (internal/i18n/pack.go): Text, then "\x1f"+cat+"\x1e"+text per plural category present, in this order.
const CATS = ["zero", "one", "two", "few", "many"];
const sourceOf = (e) => {
  const h = crypto.createHash("sha256").update(e.text);
  for (const c of CATS) if (e.plural?.[c] !== undefined) h.update("\x1f" + c + "\x1e" + e.plural[c]);
  return h.digest("hex").slice(0, 16);
};
function pack() {
  const entries = adminEnglish.entries.map((e) => ({ id: e.id, text: "[nl] " + e.text, ...(e.plural ? { plural: Object.fromEntries(Object.entries(e.plural).map(([c, t]) => [c, "[nl] " + t])) } : {}), source: sourceOf(e) }));
  const files = {
    "language-pack.json": JSON.stringify({ tag: "nl", version: "1.0.0", format: 1 }),
    "catalog/public.json": JSON.stringify({ format: 1, scope: "public", locale: "nl", entries: [] }),
    "catalog/admin.json": JSON.stringify({ format: 1, scope: "admin", locale: "nl", entries }),
  };
  const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), "hm-adminlang-")), "nl-1.0.0.hmp");
  fs.writeFileSync(file, zip(files));
  return file;
}

const locales = `${base}/admin/settings/locales`;
const profile = `${base}/admin/profile`;
const b = await launch("chromium");
const p = await newSession(b, { theme: "light", width: 1440 });
const post = (url, fields) => p.evaluate(async ([u, f]) => (await fetch(u, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams(f), redirect: "manual" })).type, [url, fields]);
const lang = () => p.evaluate(() => document.documentElement.lang);
const submit = (form) => Promise.all([p.waitForLoadState("load"), p.click(`${form} button[type=submit]`)]);
const setProfile = async (tag) => {
  await p.goto(profile);
  await p.selectOption("#admin-language-select", tag);
  await submit("form[action$='/profile/language']");
};
const setDefault = async (tag) => {
  await p.goto(locales);
  await p.locator(`input[name=admin_language][value="${tag}"]`).check();
  await submit("form[action$='/locales/admin-language']");
};
// A pack change reaches the language store after a short lag: reload until check() holds.
const until = async (url, ok) => {
  for (let i = 0; i < 20; i++) {
    await p.goto(url);
    if (await ok()) return true;
    await p.waitForTimeout(500);
  }
  return false;
};

try {
  // 1. Allow unsigned packages for an hour.
  await p.goto(`${base}/admin/plugins/security`);
  const csrf = await p.locator("form[action$='/plugins/unsigned'] input[name=_csrf]").inputValue();
  const host = await p.locator("form[action$='/plugins/unsigned']").getAttribute("data-hm-gate-host");
  await post("/admin/plugins/unsigned", { _csrf: csrf, understand: "1", host, password, duration: "1h" });
  await p.goto(`${base}/admin/plugins/security`);
  check((await p.locator("form[action$='/plugins/unsigned/off']").count()) === 1, "unsigned packages are allowed");

  // 2. Before any pack: English only. The Profile card is hidden, the default card shows the hint.
  await p.goto(profile);
  check((await p.locator("#admin-language").count()) === 0, "no pack: the Profile card is hidden");
  await p.goto(locales);
  check((await p.locator("#admin-language").innerText()).includes("Install a language pack that includes admin text"), "no pack: the default card shows the hint");

  // 3. Install the pack. Its row says "In use"; the cards list Dutch once the store has reloaded.
  await p.goto(`${locales}/packs/install`);
  await p.setInputFiles("#language-pack-file", pack());
  await submit("form[enctype='multipart/form-data']");
  const row = await p.locator("#language-packs").innerText();
  check(row.includes("Dutch") && row.includes("In use"), "the packs row shows Dutch and In use", row);
  check(await until(locales, async () => (await p.locator("#admin-language").innerText()).includes("Dutch")), "the default card lists Dutch");

  // 4. Profile: choose Dutch.
  await p.goto(profile);
  check((await p.locator("#admin-language-select option").allInnerTexts()).some((t) => t.includes("Dutch")), "the Profile card offers Dutch");
  await setProfile("nl");
  check((await lang()) === "nl", "profile choice: the page is lang=nl", await lang());
  check((await p.locator("#admin-language-title").innerText()).startsWith("[nl] "), "profile choice: the card title carries the pack text");

  // 5. Profile back to "Site default"; the owner picks Dutch as the site default.
  await setProfile("");
  check((await lang()) === "en", "site default (English): the page is lang=en", await lang());
  await setDefault("nl");
  await p.goto(profile);
  check((await lang()) === "nl", "site default Dutch: the profile page is lang=nl", await lang());
  check((await p.locator('.hm-nav-link[href$="/entities"] span').first().innerText()).startsWith("[nl] "), "site default Dutch: the sidebar Content link carries the pack text");
  // Script strings ride along as data-hm-t on the element each script owns.
  const scriptT = (page, sel) => page.locator(sel).first().evaluate((el) => JSON.parse(el.dataset.hmT || "{}"));
  check(((await scriptT(p, ".hm-toasts"))["admin.js.copied"] || "").startsWith("[nl] "), "site default Dutch: shell script strings on an owner page");
  check(((await scriptT(p, ".hm-toasts"))["admin.js.n_selected:one"] || "").startsWith("[nl] "), "site default Dutch: plural script strings reach the shell");
  const anon = await newSession(b, { theme: "light", width: 1440, signedIn: false });
  await anon.goto(`${base}/admin/login`);
  check((await anon.locator("h1").innerText()).startsWith("[nl] "), "site default Dutch: the sign-in heading carries the pack text");
  check((await anon.evaluate(() => document.documentElement.lang)) === "nl", "site default Dutch: the sign-in page is lang=nl");
  check(((await scriptT(anon, ".hm-toasts"))["admin.js.copied"] || "").startsWith("[nl] "), "site default Dutch: the sign-in page carries the script strings");
  // The passkey button, and its status line, show only when passkeys are enabled.
  if (await anon.locator("#passkey-status").count()) {
    check(((await scriptT(anon, "#passkey-status"))["admin.js.passkey_cancelled"] || "").startsWith("[nl] "), "site default Dutch: passkey status strings");
  } else console.log("skip: no #passkey-status on the sign-in page (passkeys off)");
  await shot(anon, "admin-language-signin-1440-light.png");
  await anon.context().close();
  await p.goto(`${base}/admin/profile/security`);
  check((await p.locator("h1").first().innerText()).startsWith("[nl] "), "site default Dutch: the two-step settings heading carries the pack text");
  await p.goto(`${base}/admin/sudo`);
  check((await p.locator("h1").first().innerText()).startsWith("[nl] "), "site default Dutch: the password confirmation heading carries the pack text");
  await shot(p, "admin-language-sudo-1440-light.png");

  // 6. Screenshots of both cards, no horizontal overflow.
  for (const [theme, width] of [["light", 1440], ["light", 390], ["dark", 1440], ["dark", 390]]) {
    const s = await newSession(b, { theme, width });
    for (const [name, url, card] of [["profile", profile, "#admin-language"], ["locales", locales, "#admin-language"]]) {
      await s.goto(url);
      check((await s.locator(card).count()) === 1, `${name} ${theme}-${width}: the card is shown`);
      check(!(await s.evaluate(() => document.documentElement.scrollWidth > innerWidth)), `${name} ${theme}-${width}: no horizontal overflow`);
      await shot(s, `admin-language-${name}-${width}-${theme}.png`);
    }
    await s.context().close();
  }

  // 7. Remove the pack: the default card says Dutch has no admin text, pages fall back to English.
  await p.goto(`${locales}/packs/remove/nl`);
  await submit("form[action$='/packs/remove/nl']");
  check(await until(locales, async () => (await p.locator("#admin-language").innerText()).includes("has no admin text now")), "pack removed: the default card shows the notice");
  await shot(p, "admin-language-locales-gone.png");
  await p.goto(profile);
  check((await lang()) === "en", "pack removed: the profile page is lang=en", await lang());
} finally {
  // Never leave the default on a pack, the profile on a choice, or the pack installed.
  try {
    await setDefault("en");
    await p.goto(profile);
    if ((await p.locator("#admin-language-select").count()) === 1) await setProfile("");
  } catch (e) {
    console.log("cleanup of the language choices failed: " + e.message);
    bad++;
  }
  await p.goto(`${locales}/packs/remove/nl`);
  if ((await p.locator("form[action$='/packs/remove/nl']").count()) === 1) await submit("form[action$='/packs/remove/nl']");
  await p.goto(`${base}/admin/plugins/security`);
  const off = p.locator("form[action$='/plugins/unsigned/off']");
  if (await off.count()) await Promise.all([p.waitForLoadState("load"), off.locator("button[type=submit]").click()]);
  await b.close();
}
console.log(bad ? `\n${bad} problem(s)` : "\nok");
process.exit(bad ? 1 : 0);
