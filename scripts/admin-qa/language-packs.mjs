// Language packs on Settings > Locales: unsigned packages are allowed for an hour, a Dutch pack is uploaded
// (installed flash, a row with version, "Unsigned" and one outdated entry), a pack written for catalog format 3
// is refused inline, an upload of the same version asks for confirmation, the pack is removed from its
// confirmation page, and the card shows its empty state. The page has no horizontal overflow at 1440 and 390,
// light and dark. Unsigned packages are switched off again at the end.
// Run: SHOTS=<dir> bash scripts/admin-qa/run-local.sh language-packs.mjs   (SHOTS: where screenshots go)   Exit 1 on any problem.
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

const english = JSON.parse(fs.readFileSync(new URL("../../backend/internal/i18n/catalog/public.en.json", import.meta.url), "utf8"));
const plain = english.entries.filter((e) => !e.plural).slice(0, 20);
function pack(version, { format = 1, outdated = false } = {}) {
  const entries = plain.map((e, i) => ({ id: e.id, text: "[nl] " + e.text, source: outdated && i === 0 ? "0000000000000000" : e.source }));
  const files = {
    "language-pack.json": JSON.stringify({ tag: "nl", version, format }),
    "catalog/public.json": JSON.stringify({ format, scope: "public", locale: "nl", entries }),
  };
  const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), "hm-langpack-")), `nl-${version}.hmp`);
  fs.writeFileSync(file, zip(files));
  return file;
}

const locales = `${base}/admin/settings/locales`;
const install = `${locales}/packs/install`;
const b = await launch("chromium");
const p = await newSession(b, { theme: "light", width: 1440 });
const post = (url, fields) => p.evaluate(async ([u, f]) => (await fetch(u, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams(f), redirect: "manual" })).type, [url, fields]);
const upload = async (file) => {
  await p.setInputFiles("#language-pack-file", file);
  await Promise.all([p.waitForLoadState("load"), p.click("form[enctype='multipart/form-data'] button[type=submit]")]);
};

try {
  // 1. Allow unsigned packages for an hour.
  await p.goto(`${base}/admin/plugins/security`);
  const csrf = await p.locator("form[action$='/plugins/unsigned'] input[name=_csrf]").inputValue();
  const host = await p.locator("form[action$='/plugins/unsigned']").getAttribute("data-hm-gate-host");
  await post("/admin/plugins/unsigned", { _csrf: csrf, understand: "1", host, password, duration: "1h" });
  await p.goto(`${base}/admin/plugins/security`);
  check((await p.locator("form[action$='/plugins/unsigned/off']").count()) === 1, "unsigned packages are allowed");

  // 2. Install the pack.
  await p.goto(locales);
  check((await p.locator("#language-packs").getByText("No language packs").count()) === 1, "the card starts empty");
  await p.goto(install);
  await upload(pack("1.0.0", { outdated: true }));
  check(/Language pack “Dutch” 1\.0\.0 installed\./.test(await p.locator("body").innerText()), "the install flashes");
  const card = await p.locator("#language-packs").innerText();
  check(["Dutch", "1.0.0", "Unsigned", "1 outdated", "Owner texts you edited still win over a pack."].every((t) => card.includes(t)), "the row shows Dutch, 1.0.0, Unsigned, 1 outdated and the footer copy", card);

  for (const theme of ["light", "dark"]) {
    for (const width of [1440, 390]) {
      if (theme === "dark" && width === 390) continue;
      const s = await newSession(b, { theme, width });
      await s.goto(locales + "#language-packs");
      check((await s.locator("#language-packs").count()) === 1, `${theme}-${width}: the card is shown`);
      check(!(await s.evaluate(() => document.documentElement.scrollWidth > innerWidth)), `${theme}-${width}: no horizontal overflow`);
      await shot(s, `language-packs-${width}-${theme}.png`);
      await s.context().close();
    }
  }

  // 3. A pack for catalog format 3 is refused inline.
  await p.goto(install);
  await upload(pack("2.0.0", { format: 3 }));
  const err = await p.locator("#hm-form-errors").innerText();
  check(/catalog format 3/.test(err) && /This core reads format 1\./.test(err), "format 3 is refused with both numbers", err);
  await shot(p, "language-packs-format-error.png");

  // 4. Update with the same version: confirmation, then replace.
  await p.goto(`${install}?name=nl`);
  await upload(pack("1.0.0"));
  check(/is not newer/.test(await p.locator("body").innerText()), "the same version asks for confirmation");
  await shot(p, "language-packs-confirm.png");
  await p.getByText("I understand and want to replace the installed pack.").click();
  await Promise.all([p.waitForLoadState("load"), p.click("form[action$='/packs/confirm'] button[type=submit]")]);
  check(/1\.0\.0/.test(await p.locator("#language-packs").innerText()), "the row still shows 1.0.0 after the confirmed update");

  // 5. Remove.
  await p.goto(`${locales}/packs/remove/nl`);
  await Promise.all([p.waitForLoadState("load"), p.click("form[action$='/packs/remove/nl'] button[type=submit]")]);
  check((await p.locator("#language-packs").getByText("No language packs").count()) === 1, "the card is empty again");
} finally {
  await p.goto(`${base}/admin/plugins/security`);
  const off = p.locator("form[action$='/plugins/unsigned/off']");
  if (await off.count()) await Promise.all([p.waitForLoadState("load"), off.locator("button[type=submit]").click()]);
  await b.close();
}
console.log(bad ? `\n${bad} problem(s)` : "\nok");
process.exit(bad ? 1 : 0);
