// The post editor's "Who can read this" card and the cut block, in a real browser.
//  1. With the access provider fixture: the card lists Public, the fixture's levels and its tier
//     names; Paid is picked; the cut is inserted from the slash menu; a second cut is refused;
//     after a save and a reload the card shows Paid and the body holds one hr.hm-cut.
//  2. QA_ACCESS_PROVIDER=0 (run-local.sh builds no fixture): the card offers Public only.
// Needs a published post ("QA Post 1").
// PG_BIN=... bash scripts/admin-qa/run-local.sh access-editor.mjs   Exit 1 on any problem.
import { launch, newSession, resolvePath, base } from "./lib.mjs";

const withProvider = process.env.QA_ACCESS_PROVIDER !== "0";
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
const postPath = await resolvePath(p, "/admin/entities/{post}/edit");
ok(postPath, "could not resolve the seeded post");

const levels = () => p.$$eval('#hm-be input[name="access_level"]', (els) => els.map((e) => e.value));
const tiers = () => p.$$eval('#hm-be input[name="access_tiers"]', (els) => els.map((e) => e.value));
const cuts = () => p.locator(".ProseMirror hr.hm-cut").count();
const open = async () => {
  await p.goto(base + postPath, { waitUntil: "load" });
  await p.waitForSelector("#be-access");
};

if (withProvider) {
  await check("the provider is granted its option source", async () => {
    await p.goto(`${base}/admin/plugins/accessplug/permissions`, { waitUntil: "load" });
    const box = p.locator('input[name="permission"][value="builder.data"]');
    ok((await box.count()) === 1, "the Permissions tab does not offer builder.data");
    if (!(await box.isChecked())) {
      await box.check();
      await Promise.all([p.waitForURL((u) => u.pathname.endsWith("/plugins/accessplug/permissions")), p.click('form[action$="/plugins/accessplug/grant"] button[type=submit]')]);
    }
    ok(await p.locator('input[name="permission"][value="builder.data"]').isChecked(), "the grant was not saved");
  });

  await check("the card lists Public, the fixture's levels and its tiers", async () => {
    await open();
    ok((await levels()).join() === "public,members,paid,tiers", `levels: ${await levels()}`);
    ok((await tiers()).join() === "pro,founding", `tiers: ${await tiers()}`);
    ok(await p.locator('#be-access input[name="_access"]').count() === 1, "no marker");
  });

  await check("Paid and one cut survive a save and a reload", async () => {
    await open();
    await p.check('#hm-be input[name="access_level"][value="paid"]');
    await p.click(".ProseMirror");
    await p.keyboard.press("Control+End");
    await p.keyboard.press("Enter");
    await p.keyboard.type("/cut");
    await p.waitForSelector(".hm-slash", { state: "visible", timeout: 2000 });
    await p.keyboard.press("Enter");
    await p.waitForSelector(".ProseMirror hr.hm-cut", { timeout: 2000 });
    ok((await cuts()) === 1, `cuts after the first insert: ${await cuts()}`);
    await p.keyboard.press("Enter");
    await p.keyboard.type("/cut");
    await p.waitForSelector(".hm-slash", { state: "visible", timeout: 2000 });
    await p.keyboard.press("Enter");
    ok((await cuts()) === 1, `a second cut was inserted: ${await cuts()}`);
    const notice = await p.locator("[data-hm-be-notice]").textContent();
    ok(/already has a cut/.test(notice), `no notice: ${notice}`);
    const [saved] = await Promise.all([p.waitForResponse((r) => r.request().method() === "POST" && r.url().endsWith("/edit")), p.evaluate(() => {
      const f = document.querySelector("#hm-be");
      f.requestSubmit(f.querySelector('[name="_op"][value="save"]'));
    })]);
    ok(saved.status() === 303, `the save answered ${saved.status()}`);
    await open();
    ok(await p.locator('#hm-be input[name="access_level"][value="paid"]').isChecked(), "Paid is not selected after the reload");
    ok((await cuts()) === 1, `cuts after the reload: ${await cuts()}`);
    const html = await p.inputValue("#hm-be [name=content]");
    ok((html.match(/<hr class="hm-cut"/g) ?? []).length === 1, "the body does not hold exactly one cut");
  });
} else {
  await check("without a provider the card offers Public only", async () => {
    await open();
    ok((await levels()).join() === "public", `levels: ${await levels()}`);
    ok((await p.locator('#be-access input[name="_access"]').count()) === 0, "a marker without options");
  });
}

await b.close();
if (bad) {
  console.log(`${bad} check(s) failed`);
  process.exit(1);
}
