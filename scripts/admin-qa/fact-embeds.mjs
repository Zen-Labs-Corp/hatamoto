// Facts from one entry (#668), by mouse and keyboard on a two-locale site:
//   A1  Insert fact in a rich-text field (pick an entry, then a field), save: the stored text holds the entry id and the
//       field path and never the value; both locales show their own value; editing the entry changes both pages.
//   A2  a Fact block in the page builder (Pick, label, format text): the public page reads "Friday hours: <value>".
//   A5  the entry's Used in card lists the pages that embed it; deleting the entry leaves the facts empty, not broken.
// Needs the throwaway database that run-local.sh boots (DATABASE_URL, PG_BIN): the two content types and the entries are
// seeded with psql, every other step goes through the admin. Screenshots go to SHOTS (default shots-out).
// PG_BIN=... bash scripts/admin-qa/run-local.sh fact-embeds.mjs   Exit 1 on any failed check.
import fs from "node:fs";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { launch, newSession, base, admin, here } from "./lib.mjs";

const shots = process.env.SHOTS || path.join(here, "shots-out");
fs.mkdirSync(shots, { recursive: true });
const dsn = process.env.DATABASE_URL;
if (!dsn || process.env.QA_USE_DATABASE_URL !== "1" || !["127.0.0.1", "localhost", "[::1]"].includes(new URL(base).hostname)) {
  console.error("fact-embeds: run it through scripts/admin-qa/run-local.sh (it seeds a throwaway database with psql and saves pages)");
  process.exit(2);
}
const psqlBin = process.env.PG_BIN ? path.join(process.env.PG_BIN, "psql") : "psql";
/** sql runs a statement on the QA database and returns its output rows, one string per line. */
const sql = (q) => execFileSync(psqlBin, [dsn, "-v", "ON_ERROR_STOP=1", "-q", "-t", "-A", "-c", q], { encoding: "utf8" }).trim();

// ---- seed: two content types, the "Business hours" entry and a notice page, each in en and fr ----
const ID = {
  hoursSchema: "f1000000-0000-4000-8000-000000000001",
  noticeSchema: "f1000000-0000-4000-8000-000000000002",
  hoursEn: "f2000000-0000-4000-8000-000000000001",
  hoursFr: "f2000000-0000-4000-8000-000000000002",
  noticeEn: "f2000000-0000-4000-8000-000000000003",
  noticeFr: "f2000000-0000-4000-8000-000000000004",
  hoursGroup: "f3000000-0000-4000-8000-000000000001",
  noticeGroup: "f3000000-0000-4000-8000-000000000002",
};
const hoursSchema = { type: "object", properties: { hours: { type: "object", title: "Hours", properties: { friday: { type: "string", title: "Friday" } } }, seats: { type: "number", title: "Seats" } } };
const noticeSchema = { type: "object", properties: { content: { type: "string", title: "Text", format: "richtext" } } };
const lit = (o) => `'${JSON.stringify(o).replaceAll("'", "''")}'`;
sql(`INSERT INTO hatamoto_site_config (company_name, language) VALUES ('Example', 'en') ON CONFLICT (id) DO NOTHING`);
sql(`INSERT INTO hatamoto_entity_schemas (id, name, slug, schema, settings) VALUES
  ('${ID.hoursSchema}', 'Business hours', 'qa-hours-type', ${lit(hoursSchema)}, '{"url_pattern":"/hours/{slug}"}'),
  ('${ID.noticeSchema}', 'Notice', 'qa-notice', ${lit(noticeSchema)}, '{"url_pattern":"/notice/{slug}"}') ON CONFLICT (id) DO NOTHING`);

const b = await launch("chromium");
const p = await newSession(b, { theme: "light", width: 1440, bypassCSP: true });
p.on("dialog", (d) => d.accept().catch(() => {}));
const errors = [];
p.on("pageerror", (e) => errors.push(String(e)));
p.on("console", (m) => m.type() === "error" && !/Failed to load resource/.test(m.text()) && errors.push(m.text()));

let bad = 0;
let step = 0;
async function check(name, fn) {
  step++;
  try {
    await fn();
    console.log(`ok   ${name}`);
  } catch (e) {
    bad++;
    console.log(`FAIL ${name}: ${String(e.message || e).split("\n")[0]}`);
    await p.screenshot({ path: path.join(shots, `fact-embeds-failed-${step}.png`) }).catch(() => {});
  }
}
const ok = (c, m) => {
  if (!c) throw new Error(m);
};
const shot = (name, loc) => (loc ?? p).screenshot({ path: path.join(shots, name) });
const stored = (id) => sql(`SELECT attributes::text FROM hatamoto_entities WHERE id = '${id}'`);
/** publicText fetches a public path with a plain request (no session) and returns the body. */
const publicText = async (urlPath) => {
  const r = await fetch(base + urlPath);
  return r.status === 200 ? await r.text() : `HTTP ${r.status}`;
};
/** saveDetails presses the save bar's button, confirms the Used in dialog when it appears, and waits for the flash. */
async function saveDetails() {
  await p.locator(".hm-savebar button[type=submit]").click();
  const confirm = p.locator("[data-hm-usage-ok]");
  if (await confirm.isVisible({ timeout: 1500 }).catch(() => false)) await Promise.all([p.waitForLoadState("load"), confirm.click()]);
  await p.waitForFunction(() => document.body.innerText.includes("Saved."), null, { timeout: 15000 });
}

await check("a second locale (fr) is added and the entries are seeded in en and fr", async () => {
  await p.goto(`${base}${admin}/settings/locales`);
  const token = await p.locator("#add-locale-form input[name=_csrf]").inputValue();
  const st = await p.evaluate(async (t) => (await fetch("/admin/settings/locales/add", { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: t, tag: "fr", name: "French", public: "true" }) })).status, token);
  ok(st === 200, `adding fr answered ${st}`);
  const row = (id, schema, name, slug, lang, group, attrs) =>
    `('${id}', '${schema}', '${name}', '${slug}', '${lang}', 'published', now(), '${group}', ${lit(attrs)})`;
  sql(`INSERT INTO hatamoto_entities (id, schema_id, name, slug, locale, status, published_at, translation_group, attributes) VALUES
    ${row(ID.hoursEn, ID.hoursSchema, "Business hours", "business-hours", "en", ID.hoursGroup, { hours: { friday: "9 to 5" }, seats: 1200 })},
    ${row(ID.hoursFr, ID.hoursSchema, "Heures d ouverture", "heures-ouverture", "fr", ID.hoursGroup, { hours: { friday: "9h a 17h" }, seats: 1200 })},
    ${row(ID.noticeEn, ID.noticeSchema, "Opening notice", "opening-notice", "en", ID.noticeGroup, { content: "<p>We are open.</p>" })},
    ${row(ID.noticeFr, ID.noticeSchema, "Avis d ouverture", "avis-ouverture", "fr", ID.noticeGroup, { content: "<p>Nous sommes ouverts.</p>" })}
    ON CONFLICT (id) DO NOTHING`);
});

/** insertFact opens the entry's Details, adds a fact at the end of the text through the dialog and saves. */
async function insertFact(id, shotPrefix) {
  await p.goto(`${base}${admin}/entities/${id}`);
  const pm = p.locator(".ProseMirror").first();
  await pm.waitFor({ timeout: 20000 });
  await pm.click();
  await p.keyboard.press("Control+End");
  await p.keyboard.type(" Friday: ");
  await p.keyboard.press("Alt+Shift+T"); // shows the formatting toolbar
  await p.getByRole("button", { name: "Insert fact" }).click();
  const dlg = p.locator("dialog.hm-dialog[open]");
  await dlg.waitFor();
  await dlg.getByRole("combobox").fill("Business");
  const option = dlg.getByRole("option", { name: /Business hours/ }).first();
  await option.waitFor();
  await p.waitForFunction(() => document.querySelectorAll("dialog[open] [role=option]").length === 1); // the search has narrowed the list
  if (shotPrefix) await shot(`${shotPrefix}-1-entry.png`, dlg);
  await option.click();
  await dlg.getByRole("button", { name: "Next" }).click();
  const sel = dlg.locator("select");
  await sel.waitFor();
  await sel.selectOption({ label: "Hours › Friday" });
  await dlg.getByText(/^Preview: /).waitFor();
  if (shotPrefix) await shot(`${shotPrefix}-2-field.png`, dlg);
  await dlg.getByRole("button", { name: "Insert" }).click();
  await dlg.waitFor({ state: "detached" });
  await p.locator(".hm-fact").first().waitFor();
  if (shotPrefix) await shot(`${shotPrefix}-3-chip.png`, p.locator(".hm-ed, .ProseMirror").first());
  await saveDetails();
}

await check("A1: Insert fact in en and fr stores the entry and the field, never the value", async () => {
  await insertFact(ID.noticeEn, "fact-insert");
  await insertFact(ID.noticeFr, "");
  for (const id of [ID.noticeEn, ID.noticeFr]) {
    const a = stored(id);
    ok(a.includes(`data-fact-entry=\\"${ID.hoursEn}\\"`) && a.includes('data-fact-field=\\"hours.friday\\"'), `the stored text of ${id} has no fact span: ${a}`);
    ok(!a.includes("9 to 5") && !a.includes("9h a 17h"), `the value is stored in ${id}: ${a}`);
  }
});

let noticeEnPath = "/notice/opening-notice";
let noticeFrPath = "/fr/notice/avis-ouverture";
await check("A1: each locale shows its own value", async () => {
  const en = await publicText(noticeEnPath);
  const fr = await publicText(noticeFrPath);
  ok(/Friday: <span class="hm-fact">9 to 5<\/span>/.test(en), `en: ${en.slice(0, 120)}`);
  ok(/Friday: <span class="hm-fact">9h a 17h<\/span>/.test(fr), `fr: ${fr.slice(0, 120)}`);
});

/** setFriday edits the Friday field of an hours entry in its Details form and saves. */
async function setFriday(id, value, name) {
  await p.goto(`${base}${admin}/entities/${id}`);
  const f = p.locator('input[name*="friday"]').first();
  await f.fill(value);
  await saveDetails();
  ok((await p.locator('input[name*="friday"]').first().inputValue()) === value, `${name} was not saved`);
}
await check("A1: editing the hours changes both pages on reload", async () => {
  await setFriday(ID.hoursEn, "10 to 6", "en hours");
  await setFriday(ID.hoursFr, "10h a 18h", "fr hours");
  const en = await publicText(noticeEnPath);
  const fr = await publicText(noticeFrPath);
  ok(en.includes('<span class="hm-fact">10 to 6</span>'), `en still shows the old value: ${en.slice(0, 120)}`);
  ok(fr.includes('<span class="hm-fact">10h a 18h</span>'), `fr still shows the old value: ${fr.slice(0, 120)}`);
  await p.goto(base + noticeEnPath);
  await shot("fact-rendered-page.png");
});

let builderPageId = "";
await check("A2: a Fact block in the builder (Pick, label, format text) reads \"Friday hours: 10 to 6\" on the public page", async () => {
  await p.goto(`${base}${admin}/entities`, { timeout: 60000 });
  await p.locator('[popovertarget="create-menu"]').first().click();
  await Promise.all([p.waitForURL(/\/entities\/[0-9a-f-]{36}\/edit/, { timeout: 60000 }), p.locator("#create-menu button[role=menuitem]", { hasText: /^\s*Page\s*$/ }).first().click()]);
  builderPageId = p.url().match(/entities\/([0-9a-f-]{36})\/edit/)[1];
  await p.waitForFunction(() => document.querySelector("[data-hm-bs-palette]"), null, { timeout: 60000 });
  const tabAdd = p.locator('[data-hm-bs-ltab="add"]').first();
  const tile = p.locator('[data-hm-bs-palette] [data-pal="fact"]').first();
  if (!(await tile.isVisible())) await tabAdd.click();
  await tile.waitFor({ state: "visible", timeout: 10000 });
  await tile.click();
  const pick = p.getByRole("button", { name: "Pick an entry and field" });
  await pick.waitFor({ timeout: 10000 });
  await pick.click();
  const dlg = p.locator("dialog.hm-dialog[open]");
  await dlg.getByRole("combobox").fill("Business");
  await dlg.getByRole("option", { name: /Business hours/ }).first().click();
  await dlg.getByRole("button", { name: "Next" }).click();
  await dlg.locator("select").selectOption({ label: "Hours › Friday" });
  await dlg.getByRole("button", { name: "Insert" }).click();
  await dlg.waitFor({ state: "detached" });
  await p.getByText(/^Preview: Hours › Friday: /).first().waitFor({ timeout: 10000 });
  const label = p.locator(".hm-bs-field", { has: p.locator(".hm-field__label", { hasText: /^Label$/ }) }).locator("input, textarea, [contenteditable]").first();
  await label.fill("Friday hours");
  await label.press("Tab");
  await p.locator(".hm-bs-field", { has: p.locator(".hm-field__label", { hasText: /^Format$/ }) }).locator("select").selectOption({ label: "text" });
  await p.waitForTimeout(500);
  await shot("fact-builder-inspector.png");
  // A page needs a title and its own address before it can be published: set both in Page settings, then publish from the builder.
  await p.getByRole("button", { name: "Save draft", exact: true }).click();
  await p.getByText(/Draft saved/).first().waitFor();
  await p.goto(`${base}${admin}/entities/${builderPageId}`);
  await p.fill("input[name=name]", "Opening hours page");
  await p.fill("input[name=slug]", "opening-hours-page");
  await saveDetails();
  await p.goto(`${base}${admin}/entities/${builderPageId}/edit`);
  await p.getByRole("button", { name: "Publish", exact: true }).click();
  for (let i = 0; i < 40 && sql(`SELECT status FROM hatamoto_entities WHERE id = '${builderPageId}'`) !== "published"; i++) await p.waitForTimeout(500);
});

await check("A2: the public page shows the label and the value", async () => {
  const slug = sql(`SELECT slug FROM hatamoto_entities WHERE id = '${builderPageId}'`);
  const status = sql(`SELECT status FROM hatamoto_entities WHERE id = '${builderPageId}'`);
  ok(status === "published", `the page is ${status}`);
  const html = await publicText(`/${slug}`);
  ok(/Friday hours: <\/span><span class="hm-fact__v">10 to 6<\/span>/.test(html), `page /${slug}: ${html.slice(0, 200)}`);
});

await check("Used in: the entry's card lists the pages that embed a fact of it", async () => {
  await p.goto(`${base}${admin}/entities/${ID.hoursEn}`);
  const card = p.locator("#usage");
  await card.waitFor({ timeout: 10000 });
  const text = await card.innerText();
  ok(/Opening notice/.test(text) && /Opening hours page/.test(text) && /Avis d ouverture/.test(text), `the card does not list the notice and the builder page: ${JSON.stringify(text)}`);
  await shot("fact-used-in-card.png", card);
});

await check("A5: deleting the entry leaves the facts empty, not broken", async () => {
  await p.goto(`${base}${admin}/entities/${ID.hoursEn}`);
  const token = await p.locator('meta[name="csrf-token"]').getAttribute("content");
  const st = await p.evaluate(async ([id, t]) => (await fetch(`/admin/entities/${id}/delete`, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded", "X-CSRF-Token": t }, body: new URLSearchParams({ _csrf: t }), redirect: "manual" })).type, [ID.hoursEn, token]);
  const left = sql(`SELECT count(*) FROM hatamoto_entities WHERE id = '${ID.hoursEn}' AND status = 'published'`);
  ok(left === "0", `the entry is still live after the delete request (${st})`);
  const en = await publicText(noticeEnPath);
  ok(!en.includes("hm-fact") && !en.includes("10 to 6"), "a fact span or the old value is left on the page");
  const slug = sql(`SELECT slug FROM hatamoto_entities WHERE id = '${builderPageId}'`);
  const pg = await publicText(`/${slug}`);
  ok(!pg.includes("10 to 6"), "the Fact block still shows the old value");
  await shot("fact-missing-entry.png");
});

if (errors.length) {
  bad++;
  console.log(`FAIL console or page errors: ${errors.slice(0, 3).join(" | ")}`);
}
await b.close();
console.log(bad ? `${bad} check(s) failed` : "fact-embeds: all checks passed");
process.exit(bad ? 1 : 0);
