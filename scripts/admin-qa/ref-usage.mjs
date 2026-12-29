// Where an entry is used: the Used in card, the save confirmation, and the unpublish and delete warnings.
// Needs QA_SEED_REFS=1 (ref-usage-seed.sh): "QA Business hours" is used by 3 pages (one a draft) and 1 menu item.
// QA_SEED_REFS=1 bash scripts/admin-qa/run-local.sh ref-usage.mjs   Exit 1 on a failed check, a console error or a page error.
import fs from "node:fs";
import { launch, newSession, base, admin } from "./lib.mjs";

const FACT = "a2000000-0000-4000-8000-000000000001";
const NAME = "QA Business hours";
const axe = fs.readFileSync(new URL("./vendor/axe.min.js", import.meta.url), "utf8");

const b = await launch();
let bad = 0;
const ok = (c, m) => {
  console.log(`${c ? "ok  " : "FAIL"} ${m}`);
  if (!c) bad++;
};
const page = await newSession(b, { theme: "light", width: 1440, bypassCSP: true });
const errors = [];
page.on("pageerror", (e) => errors.push(e.message));
page.on("console", (m) => m.type() === "error" && errors.push(m.text()));

const details = `${base}${admin}/entities/${FACT}`;
await page.goto(details);

// A1: the card.
const card = page.locator("#usage");
const title = await card.locator(".hm-card__title").innerText().catch(() => "");
ok(/Used in 4 places/.test(title), `the card is titled "${title.trim()}"`);
ok((await card.locator(".hm-usage li").count()) === 4, "four rows");
ok((await card.locator("details").count()) === 0, "no Show all with five or fewer uses");
ok((await card.locator(".hm-badge", { hasText: "Draft" }).count()) === 1, "the draft page is marked");
ok((await card.locator(".hm-usage__type", { hasText: "Menu" }).count()) === 1, "the menu is listed");
await page.addScriptTag({ content: axe });
const violations = await page.evaluate(async () => (await axe.run("#usage", { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa"] } })).violations.map((v) => v.id));
ok(violations.length === 0, `no accessibility violations in the card${violations.length ? ": " + violations.join(", ") : ""}`);

// A2 (admin half): the save confirmation.
const saveBtn = page.locator(".hm-savebar button[type=submit]");
const dialog = page.locator("#usage-save");
await page.fill("input[name=name]", NAME + " (edited)");
await saveBtn.click();
await dialog.waitFor({ state: "visible" });
const text = await dialog.innerText();
// The pattern comes from the schema settings; a snapshot built before the raw seed may still serve the default "/{slug}".
ok(/\/(qa-facted\/)?qa-contact\b/.test(text) && /\/(qa-facted\/)?qa-hours\b/.test(text), `the dialog lists the two live pages: ${JSON.stringify(text)}`);
ok(!text.includes("qa-draft"), "the draft page is not listed");
ok(/Every page/.test(text), "the dialog names the menu as every page");
await dialog.getByRole("button", { name: "Cancel" }).click();
await dialog.waitFor({ state: "hidden" });
ok(page.url() === details, "Cancel stays on the form");
ok(!(await page.locator("body").innerText()).includes("Saved."), "Cancel shows no flash");
await saveBtn.click();
await dialog.waitFor({ state: "visible" });
await Promise.all([page.waitForLoadState("load"), dialog.locator("[data-hm-usage-ok]").click()]);
await page.waitForFunction(() => document.body.innerText.includes("Saved."));
ok(true, "Save in the dialog posts the form and shows Saved.");

// A3: the unpublish and delete warnings.
await page.goto(`${base}${admin}/entities?q=${encodeURIComponent("QA Business")}`);
const unpublish = await page.locator('a[data-hm-post$="/status"][data-hm-confirm]').first().getAttribute("data-hm-confirm");
ok(/used in 4 places/.test(unpublish || ""), `the list's Unpublish asks: ${unpublish}`);
await page.goto(details);
const del = await page.locator('a[data-hm-post$="/delete"]').first().getAttribute("data-hm-confirm");
ok(/Used in 4 places: \/(qa-facted\/)?qa-contact/.test(del || "") && /cannot be undone/.test(del || ""), `the editor's Delete asks: ${del}`);

// Restore the name (the dialog asks again).
await page.fill("input[name=name]", NAME);
await saveBtn.click();
await dialog.waitFor({ state: "visible" });
await Promise.all([page.waitForLoadState("load"), dialog.locator("[data-hm-usage-ok]").click()]);
await page.waitForFunction(() => document.body.innerText.includes("Saved."));
ok((await page.inputValue("input[name=name]")) === NAME, "the name is restored");

ok(errors.length === 0, `no console or page errors${errors.length ? ": " + errors.slice(0, 3).join(" | ") : ""}`);
await b.close();
console.log(bad ? `${bad} check(s) failed` : "all checks passed");
process.exit(bad ? 1 : 0);
