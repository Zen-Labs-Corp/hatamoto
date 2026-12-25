// The Answers page's "Make a draft" button, in a real browser.
//  1. Without the grant (or QA_REWRITE_PROVIDER=0, no fixture): the hint, no button.
//  2. After the owner grants answers.rewrite on the Permissions tab: the button, with the plugin named.
//  3. A press: the success flash, then "Review the draft", which lists the suggestion.
// Edits the seeded post "QA Post 1" to hold one vague sentence and one with a fact.
// SHOTS=<dir> keeps a screenshot of each state.
// PG_BIN=... bash scripts/admin-qa/run-local.sh answers-draft.mjs   Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";
import { launch, newSession, resolvePath, base, admin } from "./lib.mjs";

const withProvider = process.env.QA_REWRITE_PROVIDER !== "0";
const SHOTS = process.env.SHOTS || "";
if (SHOTS) fs.mkdirSync(SHOTS, { recursive: true });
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

const p = await newSession(b);
const editPath = await resolvePath(p, "/admin/entities/{post}/edit");
ok(editPath, "could not resolve the seeded post");
const id = editPath.match(/([0-9a-f-]{36})/)[1];
const answerURL = `${base}${admin}/analytics/answers?page=${id}`;
const shot = (name) => (SHOTS ? p.locator("#w-an-fix").screenshot({ path: path.join(SHOTS, `answers-draft-${name}.png`) }) : null);
const button = (name) => p.getByRole(name === "Review the draft" ? "link" : "button", { name, exact: true });

await check("the post holds one vague sentence and one with a fact", async () => {
  await p.goto(base + editPath, { waitUntil: "load" });
  await p.waitForSelector(".ProseMirror");
  await p.click(".ProseMirror");
  await p.keyboard.press("Control+A");
  await p.keyboard.type("We offer great solutions for everyone. The shop opened in 1998 and has 12 staff.");
  const [saved] = await Promise.all([p.waitForResponse((r) => r.request().method() === "POST" && r.url().endsWith("/edit")), p.evaluate(() => {
    const f = document.querySelector("#hm-be");
    f.requestSubmit(f.querySelector('[name="_op"][value="save"]'));
  })]);
  ok(saved.status() === 303, `the save answered ${saved.status()}`);
});

await check("without the grant the card shows the hint and no button", async () => {
  await p.goto(answerURL, { waitUntil: "load" });
  ok(await p.locator("#w-an-fix").isVisible(), "no Fixes card");
  ok((await button("Make a draft").count()) === 0, "a Make a draft button is offered");
  // With the fixture installed but not granted, it offers nothing yet and names the permission.
  const hint = withProvider ? /Turn on answers\.rewrite on its Permissions tab/ : /Better wording needs a rewrite plugin/;
  ok(hint.test(await p.locator("#w-an-fix").textContent()), "no hint");
  await shot("1-no-plugin");
});

if (withProvider) {
  await check("the owner grants answers.rewrite", async () => {
    await p.goto(`${base}${admin}/plugins/rewriteplug/permissions`, { waitUntil: "load" });
    const box = p.locator('input[name="permission"][value="answers.rewrite"]');
    ok((await box.count()) === 1, "the Permissions tab does not offer answers.rewrite");
    if (!(await box.isChecked())) {
      await box.check();
      await Promise.all([p.waitForURL((u) => u.pathname.endsWith("/plugins/rewriteplug/permissions")), p.click('form[action$="/plugins/rewriteplug/grant"] button[type=submit]')]);
    }
    ok(await p.locator('input[name="permission"][value="answers.rewrite"]').isChecked(), "the grant was not saved");
  });

  await check("with the grant the button shows and the line names the plugin", async () => {
    await p.goto(answerURL, { waitUntil: "load" });
    ok((await button("Make a draft").count()) === 1, "no Make a draft button");
    const t = await p.locator("#w-an-fix").textContent();
    ok(/Make a draft sends the skipped sentence to “.+”\./.test(t), `line: ${t}`);
    await shot("2-button");
  });

  await check("a press shows the flash, then Review the draft lists the suggestion", async () => {
    await Promise.all([p.waitForURL((u) => u.pathname.endsWith("/analytics/answers") && u.searchParams.has("page")), button("Make a draft").click()]);
    const flash = await p.locator("body").textContent();
    ok(/Draft ready: 1 of 1 skipped sentences rewritten, 0 left as it was\./.test(flash), "no success flash");
    ok((await button("Make a draft").count()) === 0, "the button is still offered");
    ok((await button("Review the draft").count()) === 1, "no Review the draft link");
    ok(/has a suggestion waiting for review/.test(await p.locator("#w-an-fix").textContent()), "no waiting line");
    await shot("3-review");
    await Promise.all([p.waitForURL(/\/plugins\/rewriteplug\/changesets\//), button("Review the draft").click()]);
    ok(/Rewritten: We offer great solutions for everyone\./.test(await p.locator("body").textContent()), "the suggestion is not listed");
  });
}

await b.close();
if (bad) {
  console.log(`${bad} check(s) failed`);
  process.exit(1);
}
