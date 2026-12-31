// Undo a WordPress import (job page card and preview page), at 1440 and 390.
// Seeds three finished runs straight into the throwaway QA database: one with undo ready and a ledger
// (a created page, an edited-since page, a changed redirect, a reused media row), one that ran before
// undo existed (undo_state none) and one already undone. Checks the card in each state, the preview
// counts, the Keep/Undo radios (Keep is the default, keyboard reachable) and that an old or undone
// run has no preview page. Never clicks the final Undo (it needs the password again; Go tests cover it).
// No console errors.
// Run: PG_BIN=<postgres bin> SHOTS=<dir> bash scripts/admin-qa/run-local.sh import-undo.mjs   Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { launch, newSession, base, admin } from "./lib.mjs";

const psql = (...args) => execFileSync(process.env.PG_BIN ? path.join(process.env.PG_BIN, "psql") : "psql", [process.env.DATABASE_URL, "-v", "ON_ERROR_STOP=1", "-At", ...args], { encoding: "utf8" }).trim();
const SHOTS = process.env.SHOTS || "";
if (SHOTS) fs.mkdirSync(SHOTS, { recursive: true });
const shot = (page, name) => (SHOTS ? page.screenshot({ path: path.join(SHOTS, name), fullPage: true }) : null);

let bad = 0;
const check = (ok, msg, detail = "") => {
  console.log(`${ok ? "PASS" : "FAIL"}  ${msg}${!ok && detail ? "  " + detail : ""}`);
  if (!ok) bad++;
};

const ready = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4e01";
const none = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4e02";
const undone = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4e03";
const made = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4f01";
const edited = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4f02";
const redirect = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4f03";
const logo = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4f04";
const banner = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4f05";
const bannerPage = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4f06";
const menuId = "7b3c9a10-2d4e-4f6a-8b1c-0a1b2c3d4f07";

const result = (id) => JSON.stringify({ run_id: id, created: 2, site_mode: "empty" });
const seedRun = (id, state, extra = "") =>
  psql(
    "-c",
    `INSERT INTO hatamoto_import_runs (id, source, source_ref, status, phase, options, report, started_at, finished_at, undo_state, undo_since ${extra ? ", undone_at" : ""})
     VALUES ('${id}', 'wordpress', 'https://old.example.test', 'completed', 'done', '{}'::jsonb, '${result(id)}'::jsonb, now(), now(), '${state}',
       ${state === "none" ? "NULL" : "now() - interval '1 hour'"} ${extra ? ", " + extra : ""})
     ON CONFLICT DO NOTHING`,
  );
seedRun(ready, "ready");
seedRun(none, "none");
seedRun(undone, "undone", "now()");

// Two pages the "import" wrote (the second one is edited afterwards: version 2) and a redirect it changed.
for (const [id, slug, name, version] of [[made, "undo-qa-made", "Imported page", 1], [edited, "undo-qa-edited", "Imported page I edited", 2]]) {
  psql(
    "-c",
    `INSERT INTO hatamoto_entities (id, schema_id, name, slug, status, attributes, published_at, version)
     SELECT '${id}', id, '${name}', '${slug}', 'published', '{}', now(), ${version}
     FROM hatamoto_entity_schemas WHERE slug = 'page' ON CONFLICT DO NOTHING`,
  );
}
psql("-c", `INSERT INTO hatamoto_redirects (id, source_path, target_url) VALUES ('${redirect}', '/undo-qa-old', '/undo-qa-made') ON CONFLICT DO NOTHING`);
// A media file the import created, now used by a page the import did not write (a media ask row), and a
// menu that took the "primary" location from another menu (the menu locations card).
psql(
  "-c",
  `INSERT INTO hatamoto_media (id, filename, original_filename, mime_type, file_size, storage_path, public_url)
   VALUES ('${banner}', 'undo-qa-banner.png', 'undo-qa-banner.png', 'image/png', 10, 'undo-qa-banner.png', '/media/undo-qa-banner.png') ON CONFLICT DO NOTHING`,
);
psql(
  "-c",
  `INSERT INTO hatamoto_entities (id, schema_id, name, slug, status, attributes, published_at, version)
   SELECT '${bannerPage}', id, 'Page with the banner', 'undo-qa-banner-page', 'published', '{"body":"undo-qa-banner"}', now(), 1
   FROM hatamoto_entity_schemas WHERE slug = 'page' ON CONFLICT DO NOTHING`,
);
psql("-c", `INSERT INTO hatamoto_menus (id, name, slug) VALUES ('${menuId}', 'Imported main menu', 'undo-qa-menu') ON CONFLICT DO NOTHING`);
const ledger = (kind, target, action, label, extra) =>
  psql(
    "-c",
    `INSERT INTO hatamoto_import_ledger (run_id, kind, target, action, label, before_version, after_version, before_at, after_at, before)
     VALUES ('${ready}', '${kind}', '${target}', '${action}', '${label}', ${extra.before}, ${extra.after}, now() - interval '1 hour', ${extra.at || "now() - interval '30 minutes'"}, '${extra.json || "{}"}'::jsonb)
     ON CONFLICT DO NOTHING`,
  );
ledger("entity", made, "created", "Imported page", { before: "NULL", after: 1 });
ledger("entity", edited, "created", "Imported page I edited", { before: "NULL", after: 1 });
ledger("redirect", redirect, "changed", "/undo-qa-old", { before: "NULL", after: "NULL", at: "now() + interval '1 minute'" });
ledger("media", logo, "reused", "logo.png", { before: "NULL", after: "NULL" });
ledger("media", banner, "created", "undo-qa-banner.png", { before: "NULL", after: "NULL" });
ledger("menu", menuId, "changed", "Imported main menu", { before: "NULL", after: "NULL", json: '{"location":"primary"}' });

const b = await launch("chromium");
const errors = [];
const watch = (p) => {
  p.on("pageerror", (e) => errors.push(String(e)));
  // The 409 pages of the old and undone runs are checked on purpose.
  p.on("console", (m) => m.type() === "error" && !/status of 409/.test(m.text()) && errors.push(m.text()));
};
const url = (id, tail = "") => `${base}${admin}/settings/import/wordpress/${id}${tail}`;

for (const width of [1440, 390]) {
  const p = await newSession(b, { width });
  watch(p);

  await p.goto(url(ready), { waitUntil: "load" });
  const card = await p.locator("#import-undo").innerText().catch(() => "");
  check(card.includes("Undo this import") && (await p.locator(`#import-undo a[href$="/${ready}/undo"]`).count()) === 1, `${width}: ready run shows the Undo link`, card.slice(0, 80));
  await shot(p, `import-undo-card-${width}.png`);

  await p.goto(url(ready, "/undo"), { waitUntil: "load" });
  const text = await p.locator("body").innerText();
  check((await p.locator("h1").first().innerText()).includes("Undo import"), `${width}: the preview opens`);
  check(text.includes("To delete") && text.includes("To restore") && text.includes("Edited since"), `${width}: counts are shown`);
  check(text.includes("Imported page I edited"), `${width}: the page edited since is listed`);
  check((await p.locator('#undo-ask').innerText()).includes("undo-qa-banner.png"), `${width}: the media ask row is listed`);
  check((await p.locator("#undo-locations").innerText()).includes("primary"), `${width}: the menu locations card names the location`);
  check(((await p.locator("#undo-ask").innerText()).match(/edited since the import/gi) || []).length <= 2, `${width}: "edited since the import" is not repeated per row`);
  const widths = await p.evaluate(() => [".hm-table__scroll", "#undo-ask", "#undo-blocked", "#undo-not", "#undo-locations"].map((s) => Math.round(document.querySelector(s)?.getBoundingClientRect().width ?? -1)));
  check(widths.slice(1).every((w) => Math.abs(w - widths[0]) <= 2), `${width}: the cards share the width`, widths.join(","));
  check(await p.locator("#undo-ask legend").evaluateAll((els) => els.every((e) => e.getBoundingClientRect().right <= e.closest(".hm-card").getBoundingClientRect().right)), `${width}: the choice labels are not clipped`);
  check((await p.locator('input[name^="undo-"][value=""]:checked').count()) === 2, `${width}: Keep my edit is the default`);
  check((await p.locator(`input[name^="undo-"][value="entity:${edited}"]`).count()) === 1, `${width}: the Undo it choice names the row`);
  await p.locator('input[name^="undo-"][value=""]').first().focus();
  check((await p.evaluate(() => document.activeElement?.name)).startsWith("undo-"), `${width}: the choice takes keyboard focus`);
  check((await p.locator('button[type="submit"]:has-text("Undo")').count()) === 1 && (await p.locator('a:has-text("Cancel")').count()) === 1, `${width}: Cancel and Undo in the footer`);
  await shot(p, `import-undo-preview-${width}.png`);

  await p.goto(url(none), { waitUntil: "load" });
  const old = await p.locator("#import-undo").innerText().catch(() => "");
  check(old.includes("This import ran before undo was available.") && (await p.locator("#import-undo button[disabled]").count()) === 1, `${width}: an old import shows a disabled Undo`, old.slice(0, 80));
  check((await p.locator(`a[href$="/${none}/undo"]`).count()) === 0, `${width}: an old import links no undo page`);
  await shot(p, `import-undo-disabled-${width}.png`);
  const gone = await p.goto(url(none, "/undo"), { waitUntil: "load" });
  check(gone.status() === 409, `${width}: the old import's undo page answers 409`, `${gone.status()}`);

  await p.goto(url(undone), { waitUntil: "load" });
  const done = await p.locator("#import-undo").innerText().catch(() => "");
  check(done.includes("Undone on") && (await p.locator(`a[href$="/${undone}/undo"]`).count()) === 0, `${width}: an undone import shows when and no Undo`, done.slice(0, 80));
  await shot(p, `import-undo-report-undone-${width}.png`);
  const again = await p.goto(url(undone, "/undo"), { waitUntil: "load" });
  check(again.status() === 409, `${width}: the undone import's undo page answers 409`, `${again.status()}`);
  await shot(p, `import-undo-undone-${width}.png`);
  await p.context().close();
}

check(errors.length === 0, "no console errors", errors.join(" | ").slice(0, 300));
await b.close();
console.log(bad ? `\n${bad} problem(s)` : "\nall passed");
process.exit(bad ? 1 : 0);
