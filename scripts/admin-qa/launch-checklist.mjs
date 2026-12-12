// The Overview's launch checklist: an owner sees the open steps as rows of the Inbox (data-hm-garden-key
// "launch:..."), 1 to 10 of them, each with a tick form and links that stay under the admin path; the
// Inbox is shot in light and dark ($SHOTS, default shots-out/launch-checklist); an editor never sees the
// rows. Ticking a row posts to <admin>/overview/mark and the row comes back done. The tick step runs last
// and changes the QA user's marks, so run this against the throwaway harness database only.
// scripts/admin-qa/run-local.sh launch-checklist.mjs
import path from "node:path";
import fs from "node:fs";
import { launch, newSession, base, admin, here, password } from "./lib.mjs";

const shots = process.env.SHOTS || path.join(here, "shots-out", "launch-checklist");
fs.mkdirSync(shots, { recursive: true });

const b = await launch();
let bad = 0;
const ok = (c, m) => {
  console.log(`${c ? "ok  " : "FAIL"} ${m}`);
  if (!c) bad++;
};
const errors = [];
const watch = (page) => {
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
};
const overview = `${base}${admin}`;
const rowSel = '[data-hm-garden-key^="launch:"]';

const page = await newSession(b, { theme: "light", width: 1440 });
watch(page);
await page.goto(overview);
const rows = await page.locator(rowSel).count();
ok(rows >= 1 && rows <= 10, `the owner sees ${rows} launch rows (1 to 10)`);
const hrefs = await page.locator(`${rowSel} a`).evaluateAll((as) => as.map((a) => a.getAttribute("href")));
ok(hrefs.length > 0 && hrefs.every((h) => h.startsWith(`${admin}/`)), "every row link stays under the admin path");
ok((await page.locator(`${rowSel} form[action$="/overview/mark"] [data-hm-garden-tick]`).count()) === rows, "every row has a tick button");
await page.screenshot({ path: path.join(shots, "overview-launch-checklist.png"), fullPage: true });

const dark = await newSession(b, { theme: "dark", width: 1440 });
watch(dark);
await dark.goto(overview);
await dark.screenshot({ path: path.join(shots, "overview-launch-checklist-dark.png"), fullPage: true });

// An editor has no settings access: no card.
const editor = await b.newContext({ viewport: { width: 1440, height: 900 } }).then((c) => c.newPage());
watch(editor);
await editor.goto(`${base}${admin}/login`);
await editor.fill("#email", process.env.QA_EDITOR_EMAIL || "editor@qa.test");
await editor.fill("#password", password);
await Promise.all([editor.waitForURL((u) => !u.pathname.endsWith(`${admin}/login`)), editor.click(`form[action="${admin}/login"] button[type=submit]`)]);
await editor.goto(overview);
ok((await editor.locator(rowSel).count()) === 0, "an editor does not see the launch checklist");

// Last: tick the first row; it comes back done, and ticking again reopens it.
const key = await page.locator(rowSel).first().getAttribute("data-hm-garden-key");
const row = `[data-hm-garden-key="${key}"]`;
await Promise.all([page.waitForLoadState("load"), page.click(`${row} [data-hm-garden-tick]`)]);
ok((await page.locator(`${row}.hm-gardenrow--done`).count()) === 1, "a ticked row comes back done");
await Promise.all([page.waitForLoadState("load"), page.click(`${row} [data-hm-garden-tick]`)]);
ok((await page.locator(`${row}.hm-gardenrow--done`).count()) === 0, "reopening it makes it open again");

ok(errors.length === 0, `no console or page errors${errors.length ? ": " + errors.slice(0, 3).join(" | ") : ""}`);
await b.close();
console.log(bad ? `${bad} check(s) failed` : "all checks passed");
process.exit(bad ? 1 : 0);
