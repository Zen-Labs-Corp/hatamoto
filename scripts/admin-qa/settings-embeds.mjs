// Settings > Embeds in a real browser: the stock providers, adding one with the no-JS add button,
// an inline error for an unsafe player address, switching a provider off so the editor refuses it
// and accepts the new one, and the owner-only gate. It restores the stock list at the end.
// Needs the seeded owner, the seeded editor and a published post ("QA Post 1").
// PG_BIN=... bash scripts/admin-qa/run-local.sh settings-embeds.mjs   Exit 1 on any problem.
import fs from "node:fs";
import { launch, newSession, resolvePath, base, admin, password } from "./lib.mjs";

const axeSrc = fs.readFileSync(new URL("./vendor/axe.min.js", import.meta.url), "utf8");
const b = await launch("chromium");
let bad = 0;
async function check(name, fn) {
  try {
    await fn();
    console.log(`ok   ${name}`);
  } catch (e) {
    bad++;
    console.log(`FAIL ${name}: ${e.message}`);
  }
}
const ok = (cond, msg) => {
  if (!cond) throw new Error(msg);
};

const NAMES = ["YouTube", "Vimeo", "Spotify", "Apple Podcasts", "SoundCloud", "Bluesky", "X", "Datawrapper", "Apple Music", "Bandcamp album", "Bandcamp track"];
const NEW = NAMES.length; // index of the row the script adds
const page = `${base}${admin}/settings/embeds`;
const p = await newSession(b, { theme: "light", width: 1440, bypassCSP: true }); // axe is injected as an inline script
p.on("dialog", (d) => d.accept().catch(() => {}));
const rowName = (i) => p.locator(`[name="providers.${i}.name"]`);
const save = () => p.locator("form.hm-cardform button.hm-btn--primary", { hasText: "Save" }).click();
const saveAnswered = () => p.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === `${admin}/settings/embeds`);
// The switch input is drawn by its label, so click that to toggle it.
const setSwitch = async (i, on) => {
  await openRow(i);
  const box = p.locator(`[name="providers.${i}.enabled"]`);
  if ((await box.isChecked()) !== on) await p.locator(`label[for="sf-providers-${i}-enabled"]`).click();
  ok((await box.isChecked()) === on, `switch ${i} did not turn ${on ? "on" : "off"}`);
};
// Stored rows start collapsed; open one to reach its fields.
const openRow = (i) => p.locator("details", { has: p.locator(`[name="providers.${i}.name"]`) }).evaluate((d) => (d.open = true));
const names = () => p.$$eval('[name$=".name"][name^="providers."]', (els) => els.map((e) => e.value));

await check("the page lists the stock providers and axe finds nothing", async () => {
  const res = await p.goto(page);
  ok(res.status() === 200, `status ${res.status()}`);
  const got = await names();
  ok(JSON.stringify(got) === JSON.stringify(NAMES), `providers: ${got.join(", ")}`);
  await p.addScriptTag({ content: axeSrc });
  const r = await p.evaluate(() => axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"] } }));
  const serious = r.violations.filter((v) => v.impact === "serious" || v.impact === "critical");
  ok(serious.length === 0, `axe: ${serious.map((v) => v.id).join(", ")}`);
});

await check("add a provider with the add button and save it", async () => {
  await p.goto(page);
  await Promise.all([p.waitForLoadState("load"), p.locator('button[name="_add.providers"]').click()]);
  ok((await names()).length === NEW + 1, "the add button did not add a row");
  await rowName(NEW).fill("Charts");
  await p.fill(`[name="providers.${NEW}.link"]`, "https://charts.example.org/c/{id}");
  await p.fill(`[name="providers.${NEW}.player"]`, "https://charts.example.org/c/{id}");
  await setSwitch(NEW, true);
  const answer = saveAnswered();
  await save();
  ok((await answer).status() === 303, "the save did not redirect");
  await p.getByText("Embed providers saved.").first().waitFor({ timeout: 5000 });
  await p.goto(page);
  const got = await names();
  ok(got.length === NEW + 1 && got[NEW] === "Charts", `after reload: ${got.join(", ")}`);
});

await check("an unsafe player address is refused inline and nothing is saved", async () => {
  await p.goto(page);
  await openRow(NEW);
  await p.fill(`[name="providers.${NEW}.player"]`, "http://x.example/a/{id}");
  const answer = saveAnswered();
  await save();
  ok((await answer).status() === 422, "expected 422");
  const field = p.locator(`#sf-providers-${NEW}-player`);
  ok((await field.getAttribute("aria-invalid")) === "true", "the player field is not marked invalid");
  ok(await p.locator(`#sf-providers-${NEW}-player-error`).isVisible(), "no inline error under the field");
  await p.goto(page);
  ok((await p.inputValue(`[name="providers.${NEW}.player"]`)) === "https://charts.example.org/c/{id}", "the unsafe address was stored");
});

await check("with Vimeo off the editor refuses a Vimeo link and embeds a Charts link", async () => {
  await p.goto(page);
  await setSwitch(1, false);
  const answer = saveAnswered();
  await save();
  ok((await answer).status() === 303, "the save did not redirect");
  const postPath = await resolvePath(p, "/admin/entities/{post}/edit");
  ok(postPath, "could not resolve the seeded post");
  await p.goto(base + postPath);
  await p.waitForSelector(".ProseMirror");
  await p.locator(".ProseMirror").click();
  await p.keyboard.press("Control+End");
  await p.keyboard.press("Enter");
  const openEmbed = async () => {
    await p.keyboard.type("/emb");
    await p.waitForSelector('.hm-slash [role="option"]', { state: "visible", timeout: 5000 });
    await p.keyboard.press("Enter");
    const field = p.getByRole("textbox", { name: "Embed address" });
    await field.waitFor({ state: "visible", timeout: 5000 });
    return field;
  };
  const field = await openEmbed();
  await field.fill("https://vimeo.com/123456789");
  await field.press("Enter");
  await p.locator(".hm-ed__error").filter({ hasText: "Settings > Embeds" }).waitFor({ state: "visible", timeout: 5000 });
  ok((await p.locator(".ProseMirror .hm-embed-card").count()) === 0, "a switched-off provider was embedded");
  await field.fill("https://charts.example.org/c/abc123");
  await field.press("Enter");
  await p.locator(".ProseMirror .hm-embed-card").first().waitFor({ state: "visible", timeout: 5000 });
  await p.waitForFunction(() => document.querySelector("#hm-be [name=content]").value.includes("https://charts.example.org/c/abc123"), null, { timeout: 5000 });
});

await check("an editor cannot open or save the page", async () => {
  const ctx = await b.newContext({ viewport: { width: 1440, height: 900 } });
  const e = await ctx.newPage();
  await e.goto(`${base}${admin}/login`);
  await e.fill("#email", process.env.QA_EDITOR_EMAIL || "editor@qa.test");
  await e.fill("#password", password);
  await Promise.all([e.waitForURL((u) => !u.pathname.endsWith(`${admin}/login`)), e.click(`form[action="${admin}/login"] button[type=submit]`)]);
  const res = await e.goto(page);
  ok(res.status() === 403, `GET answered ${res.status()}`);
  await ctx.close();
});

await check("restore the stock list", async () => {
  await p.goto(page);
  await openRow(NEW);
  await Promise.all([p.waitForLoadState("load"), p.locator(`button[name="_remove.providers"][value="${NEW}"]`).click()]);
  await setSwitch(1, true);
  const answer = saveAnswered();
  await save();
  ok((await answer).status() === 303, "the save did not redirect");
  await p.goto(page);
  const got = await names();
  ok(JSON.stringify(got) === JSON.stringify(NAMES), `providers: ${got.join(", ")}`);
  ok(await p.locator('[name="providers.1.enabled"]').isChecked(), "Vimeo is still off");
});

await b.close();
process.exit(bad ? 1 : 0);
