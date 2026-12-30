// Branches (A1, A2, A4): the top-bar switcher, the strip, saves that go to the branch (content and site settings), live-only areas and the cap.
// A1, A2, A4 of br-conflicts: the grouped Branch page with Live (now) and Branch columns, Keep branch, Take live, Edit and the Conflicts count.
// A1, A3, A4, A5 of br-merge: Merge into live, Undo merge, Discard, review and the settings reason on Approve, with a
// keyboard pass over each dialog.
// Owner makes the branch, edits a published page and a menu on it and checks that a visitor with no cookies sees no
// change. A seeded editor (QA_EDITOR_EMAIL) then switches to the same branch and sees the strip.
// Run: SHOTS=<dir> bash scripts/admin-qa/run-local.sh branches.mjs   Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";
import { launch, base, admin, password, sizes } from "./lib.mjs";

const SHOTS = process.env.SHOTS || "";
if (SHOTS) fs.mkdirSync(SHOTS, { recursive: true });
// The admin cross-fades between pages: let it settle before the shot.
const shot = async (page, name) => {
  if (!SHOTS) return;
  await page.waitForTimeout(600);
  await page.screenshot({ path: path.join(SHOTS, name), fullPage: true });
};

let bad = 0;
const check = (ok, msg, detail = "") => {
  console.log(`${ok ? "PASS" : "FAIL"}  ${msg}${!ok && detail ? "  " + detail : ""}`);
  if (!ok) bad++;
};

const OWNER = process.env.QA_EMAIL || "owner@qa.test";
const EDITOR = process.env.QA_EDITOR_EMAIL || "editor@qa.test";
const EDITOR2 = process.env.QA_EDITOR2_EMAIL || "editor2@qa.test";
const BRANCH = "QA branch";
const PAGE = process.env.QA_PAGE_NAME || "About";
const NEW_TITLE = "About us";
const LIVE_ONLY = [
  ["Content types", "settings/types"],
  ["Plugins", "plugins"],
  ["Users", "settings/users"],
  ["Themes", "theme/themes"],
  ["Forms", "forms"],
  ["Webhooks", "settings/webhooks"],
  ["Comments", "comments"],
];

const b = await launch("chromium");
const errors = [];
// A signed-in page for one person, in its own browser context (its own cookies).
async function session(email) {
  const ctx = await b.newContext({ viewport: sizes[1440] });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => errors.push(`${email}: ${e}`));
  await page.goto(`${base}${admin}/login`);
  await page.fill("#email", email);
  await page.fill("#password", password);
  await Promise.all([page.waitForURL((u) => !u.pathname.endsWith(`${admin}/login`)), page.click(`form[action="${admin}/login"] button[type=submit]`)]);
  if (page.url().includes(`${admin}/login`)) throw new Error(`sign-in of ${email} failed`);
  return page;
}
const text = (page) => page.locator("main").innerText();
const strip = (page) => page.locator("[data-hm-branch-strip]");
const stripText = async (page) => ((await strip(page).count()) ? (await strip(page).first().innerText()).replace(/\s+/g, " ") : "");

// Clicks the save button, presses Save in the "used in" dialog when one opens, and waits for the page the POST answers with.
async function save(page, name) {
  const posted = page.waitForResponse((r) => r.request().method() === "POST" && !/\/analyze$/.test(r.url()));
  await page.getByRole("button", { name }).first().click();
  const ok = page.locator("[data-hm-usage-ok]:visible");
  await Promise.race([posted, ok.first().waitFor({ state: "visible", timeout: 5000 }).then(() => ok.first().click(), () => {})]);
  const res = await posted;
  await page.waitForLoadState("load");
  return res.status();
}
const saveToBranch = (page) => save(page, "Save to branch");

const p = await session(OWNER);
// A visitor with no cookies: a fresh context that never signs in.
const visitor = await (await b.newContext()).newPage();
const publicHtml = async (url) => (await (await visitor.request.get(base + url)).text()).replace(/\s+/g, " ");

// A1: create the branch from the switcher.
await p.goto(`${base}${admin}/entities`);
check((await strip(p).count()) === 0, "no strip while on Live");
await p.click('[popovertarget="hm-branchswitch"]');
await shot(p, "01-switcher-open.png");
await p.click('[data-hm-open="hm-branch-new"]');
await p.fill("#hm-branch-new-name", BRANCH);
await shot(p, "02-new-branch-dialog.png");
await Promise.all([p.waitForLoadState("load"), p.click('button[form="hm-branch-new-form"]')]);
await p.waitForLoadState("load");
check((await stripText(p)).includes(`Editing branch ${BRANCH}`), "the strip names the branch after Create branch", await stripText(p));
for (const [label, seg] of [["Pages", "entities"], ["Menus", "theme/menus"], ["Media", "media"], ["Settings", "settings"]]) {
  await p.goto(`${base}${admin}/${seg}`);
  check((await stripText(p)).includes(`Editing branch ${BRANCH}`), `${label} shows the strip`, await stripText(p));
  if (label === "Pages") await shot(p, "03-strip-pages.png");
}

// A2: a page title and a menu, saved to the branch.
const liveHome = await publicHtml("/");
await p.goto(`${base}${admin}/entities?q=${encodeURIComponent(PAGE)}`);
const pageHref = await p.locator(`main a[href*="/entities/"]`, { hasText: PAGE }).first().getAttribute("href");
const pageId = pageHref?.match(/([0-9a-f-]{36})/)?.[1];
check(!!pageId, `the seeded page "${PAGE}" is in the Pages list`, String(pageHref));
const pageEdit = `${base}${admin}/entities/${pageId}`; // the Details form
await p.goto(pageEdit);
const title = p.locator('main form #name').first();
await title.fill(NEW_TITLE);
check((await p.getByRole("button", { name: "Save to branch" }).count()) > 0, "the editor offers Save to branch");
await saveToBranch(p);
await p.goto(pageEdit);
check((await p.locator('main form #name').first().inputValue()) === NEW_TITLE, "the editor shows the new title on the branch");

await p.goto(`${base}${admin}/theme/menus`);
const menuHref = await p.locator(`main a[href*="/menus/"]:not([href$="/new"])`).first().getAttribute("href");
await p.goto(base + menuHref);
const menuName = p.locator('main form #name').first();
const oldMenuName = await menuName.inputValue();
await menuName.fill(oldMenuName + " (branch)");
await saveToBranch(p);

const freshHome = await publicHtml("/");
check(freshHome === liveHome, "the public home page is unchanged for a visitor with no cookies");
const aboutHtml = await publicHtml("/about");
check(!aboutHtml.includes(NEW_TITLE), `the public page does not show "${NEW_TITLE}"`);

await p.goto(`${base}${admin}/entities?q=${encodeURIComponent(PAGE)}`);
check((await text(p)).includes("Changed on branch"), 'the Pages list marks "Changed on branch"');
await p.goto(`${base}${admin}/branches`);
await p.locator(`main a`, { hasText: BRANCH }).first().click();
await p.waitForLoadState("load");
const branchPage = await text(p);
check(branchPage.includes(PAGE) || branchPage.includes(NEW_TITLE), "the Branch page lists the page");
check(/menu/i.test(branchPage), "the Branch page lists the menu");
await shot(p, "04-branch-page.png");

// Review (A1): the Branch page groups the changes, with a Live and a Branch column, at desktop and mobile width.
const branchUrl = p.url();
const reviewText = await text(p);
check(/Pages \(\d+\)/.test(reviewText), "the Branch page has a Pages group with a count", reviewText.slice(0, 200));
check(/Menus \(\d+\)/.test(reviewText), "the Branch page has a Menus group with a count");
// "Live (now)" is the name of the editor's card and the conflict cards; the diff table's columns are Live and Branch.
const diffHeads = (await p.locator("main table th").allTextContents()).map((t) => t.trim());
check(diffHeads.includes("Live") && diffHeads.includes("Branch"), "the Branch page has a Live and a Branch column", diffHeads.join(" | "));
await shot(p, "11-review-desktop.png");
await p.setViewportSize(sizes[390]);
await p.goto(branchUrl);
await shot(p, "12-review-mobile.png");
await p.setViewportSize(sizes[1440]);

// Review (A2): the same pages change on Live, so each branch change conflicts. Three pages: Keep branch, Take live, Edit.
await p.goto(`${base}${admin}/entities`);
// One id per entry: a row links to the same entry more than once.
const listed = (await p.locator(`main a[href*="/entities/"]`).evaluateAll((as) => as.map((a) => a.getAttribute("href"))))
  .map((h) => h.match(/\/entities\/([0-9a-f-]{36})/)?.[1])
  .filter(Boolean);
const ids = [...new Set([pageId, ...listed])].slice(0, 3);
const live = await session(OWNER); // its own session, so it stays on Live
for (const [i, id] of ids.entries()) {
  if (i > 0) {
    await p.goto(`${base}${admin}/entities/${id}`);
    await p.locator("main form #name").first().fill(`QA branch title ${i}`);
    await saveToBranch(p);
  }
  await live.goto(`${base}${admin}/entities/${id}`);
  await live.locator("main form #name").first().fill(`QA live title ${i}`);
  await save(live, /^(Save|Update)\b/); // About sits in a menu, so live asks to confirm the pages that change with it
}
await p.goto(branchUrl);
const conflicted = await text(p);
check(conflicted.includes("Changed on live since"), 'the Branch page shows "Changed on live since"', conflicted.slice(0, 200));
// The badge names the change; the action row repeats the text, so count the rows that offer Keep branch.
const badges = () => p.getByRole("button", { name: "Keep branch" }).count();
const total = await badges();
check(total === ids.length, "one conflict badge for each page changed on Live", `${total} of ${ids.length}`);
await shot(p, "13-conflicts-desktop.png");
await p.setViewportSize(sizes[390]);
await p.goto(branchUrl);
await shot(p, "14-conflicts-mobile.png");
await p.setViewportSize(sizes[1440]);

// A4: the Branches list counts the same conflicts.
await p.goto(`${base}${admin}/branches`);
const row = p.locator("main table tbody tr", { hasText: BRANCH }).first();
const cells = (await row.locator("td").allInnerTexts()).map((t) => t.trim());
check(cells.includes(String(total)), "the Branches list Conflicts cell equals the Branch page count", cells.join(" | "));
await shot(p, "15-branches-conflicts.png");

// Keep branch on the first page: the conflict goes.
await p.goto(branchUrl);
await Promise.all([p.waitForLoadState("load"), p.getByRole("button", { name: "Keep branch" }).first().click()]);
await p.waitForLoadState("load");
check((await badges()) === total - 1, "Keep branch settles one conflict", `${await badges()} left`);
await shot(p, "16-after-keep.png");

// Take live on the next one, after the confirm dialog: the item is gone from the branch.
if (total > 1) {
  await p.goto(branchUrl);
  await p.getByRole("button", { name: "Take live" }).first().click();
  await Promise.all([p.waitForLoadState("load"), p.locator("dialog#hm-confirm[open] [data-hm-confirm-ok]").click()]);
  await p.waitForLoadState("load");
  check((await badges()) === total - 2, "Take live drops the conflicting change", `${await badges()} left`);
  await shot(p, "17-after-take-live.png");
}

// Edit on the last one opens the editor with the Live (now) card.
if (total > 2) {
  await p.goto(branchUrl);
  await p.getByRole("button", { name: "Edit", exact: true }).or(p.getByRole("link", { name: "Edit", exact: true })).first().click();
  await p.waitForLoadState("load");
  check((await p.locator("#branch-live").count()) === 1, "Edit opens the editor with the Live (now) card", p.url());
  await shot(p, "18-edit-live-now.png");
}
await live.context().close();

// A4: live-only areas, then the cap.
for (const [label, seg] of LIVE_ONLY) {
  await p.goto(`${base}${admin}/${seg}`);
  check((await p.locator("body").innerText()).includes("Switch to Live to change this."), `${label} shows "Switch to Live to change this."`);
  if (label === "Plugins") await shot(p, "05-live-only-plugins.png");
}
// A1, A2: site settings saved to the branch, one key at a time, with the live value beside each.
const COLOUR = "#123456";
const homeBefore = await publicHtml("/");
await p.goto(`${base}${admin}/theme/colours`);
await p.locator("#primary").fill(COLOUR);
await Promise.all([p.waitForLoadState("load"), p.getByRole("button", { name: "Save to branch" }).first().click()]);
await p.waitForLoadState("load");
const colours = await text(p);
check(colours.includes("Changed on branch") && /Live: #/.test(colours), 'Colours and fonts shows "Changed on branch" and the live colour', colours.slice(0, 200));
check((await p.locator("#primary").inputValue()) === COLOUR, "the brand colour field shows the branch value");
await shot(p, "07-colours-on-branch.png");
check((await publicHtml("/")) === homeBefore, "the public home page keeps the live colour for a visitor with no cookies");

// General: the site title is a branch change; the domain is not.
await p.goto(`${base}${admin}/settings/general`);
const oldName = await p.locator("#name").inputValue();
await p.locator("#name").fill(oldName + " (branch)");
await Promise.all([p.waitForLoadState("load"), p.locator('form[action$="/settings/general/identity"]').getByRole("button", { name: "Save to branch" }).click()]);
await p.waitForLoadState("load");
await p.goto(`${base}${admin}/settings/general`);
check((await p.locator("#name").inputValue()) === oldName + " (branch)", "General shows the branch site title");
check((await text(p)).includes("Changed on branch"), 'General marks the site title "Changed on branch"');
await shot(p, "08-general-on-branch.png");
const domainPost = await p.evaluate(async (url) => {
  const form = document.querySelector('form[action$="/settings/general/identity"]');
  const body = new URLSearchParams(new FormData(form));
  body.set("domain", "changed.example.test");
  const r = await fetch(url, { method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body });
  return { status: r.status, text: await r.text() };
}, `${base}${admin}/settings/general/identity`);
check(domainPost.status === 409 && domainPost.text.includes("Switch to Live to change this."), "changing the domain on a branch answers 409 with the live-only text", String(domainPost.status));

// Other settings screens are live-only.
for (const [label, seg] of [["Email", "settings/email"], ["SEO", "settings/seo"]]) {
  await p.goto(`${base}${admin}/${seg}`);
  check((await p.locator("body").innerText()).includes("Switch to Live to change this."), `${label} shows "Switch to Live to change this."`);
  if (label === "Email") await shot(p, "09-live-only-email.png");
}

// Reset puts the brand colour back to live: the badge for it goes.
await p.goto(`${base}${admin}/theme/colours`);
await Promise.all([p.waitForLoadState("load"), p.locator('button[name="hm_branch_reset"][value="primary_color"]').click()]);
await p.waitForLoadState("load");
await p.goto(`${base}${admin}/theme/colours`);
check((await p.locator('button[name="hm_branch_reset"][value="primary_color"]').count()) === 0, "Reset removes the brand colour change");
check((await p.locator("#primary").inputValue()) !== COLOUR, "the brand colour field is back to the live value");
await shot(p, "10-colours-after-reset.png");

// The editor sees the same branch in the switcher and gets the strip after switching.
const e = await session(EDITOR);
await e.goto(`${base}${admin}/branches`);
check((await text(e)).includes(BRANCH), "the editor sees the open branch");
await e.goto(`${base}${admin}/entities`);
await e.click('[popovertarget="hm-branchswitch"]');
await Promise.all([e.waitForNavigation({ waitUntil: "load" }), e.locator("#hm-branchswitch button", { hasText: BRANCH }).first().click()]);
await e.goto(`${base}${admin}/entities`);
check((await stripText(e)).includes(`Editing branch ${BRANCH}`), "the editor gets the strip after switching", await stripText(e));

// Merge, undo, discard and review (A1, A3, A4, A5). Each person has a session of their own, so the owner's earlier
// branch stays as it is and the shots below show these branches only.
const MERGE_BRANCH = "QA merge";
const MERGED_TITLE = "QA merged title";
const MERGED_MENU = " (merged)";
const MERGED_COLOUR = "#0f766e";
const flash = async (page) => ((await page.locator("#hm-toasts, #hm-toasts-alert, [data-hm-flash]").allInnerTexts()).join(" ") + " " + (await page.locator("main").innerText())).replace(/\s+/g, " ");

// Creates a branch from the switcher; the session is on it afterwards.
async function newBranch(page, name) {
  await page.goto(`${base}${admin}/entities`);
  await page.click('[popovertarget="hm-branchswitch"]');
  await page.click('[data-hm-open="hm-branch-new"]');
  await page.fill("#hm-branch-new-name", name);
  await Promise.all([page.waitForLoadState("load"), page.click('button[form="hm-branch-new-form"]')]);
  await page.waitForLoadState("load");
}
// Puts a person's session on an open branch, from the switcher.
async function switchTo(page, name) {
  await page.goto(`${base}${admin}/entities`);
  await page.click('[popovertarget="hm-branchswitch"]');
  await Promise.all([page.waitForNavigation({ waitUntil: "load" }), page.locator("#hm-branchswitch button", { hasText: name }).first().click()]);
}
// The Branches list shows active branches; the page of one is a click away.
async function openBranch(page, name, closed = false) {
  await page.goto(`${base}${admin}/branches${closed ? "?closed=1" : ""}`);
  await page.locator("main a", { hasText: name }).first().click();
  await page.waitForLoadState("load");
  return page.url();
}
// The password page that merge and undo ask for first; it lasts a few minutes.
async function confirmPassword(page) {
  await page.goto(`${base}${admin}/sudo`);
  await page.fill("#password", password);
  await Promise.all([page.waitForURL((u) => !u.pathname.endsWith("/sudo")), page.getByRole("button", { name: "Confirm" }).click()]);
}
const opener = (page, id) => page.locator(`[data-hm-open="${id}"]`);
const dialogOf = (page, id) => page.locator(`dialog#${id}`);
// Keyboard: Enter on the button opens the dialog, Escape closes it and focus is back on the button.
async function keyboardRoundTrip(page, id) {
  await opener(page, id).focus();
  await page.keyboard.press("Enter");
  await dialogOf(page, id).waitFor({ state: "visible", timeout: 5000 });
  await page.keyboard.press("Escape");
  await dialogOf(page, id).waitFor({ state: "hidden", timeout: 5000 });
  const back = await page.evaluate((i) => document.activeElement?.getAttribute("data-hm-open") === i, id);
  check(back, `Escape closes the ${id} dialog and focus returns to its button`);
}
// Opens a dialog with its button, checks the text, takes the shot and confirms.
async function confirmDialog(page, id, shotName, ...wants) {
  await opener(page, id).click();
  await dialogOf(page, id).waitFor({ state: "visible", timeout: 5000 });
  const body = (await dialogOf(page, id).innerText()).replace(/\s+/g, " ");
  for (const w of wants) check(w instanceof RegExp ? w.test(body) : body.includes(w), `the ${id} dialog says ${w}`, body);
  await shot(page, shotName);
  await Promise.all([page.waitForLoadState("load"), page.locator(`dialog#${id} button[form="${id}-form"]`).click()]);
  await page.waitForLoadState("load");
}

const ownerLive = await session(OWNER); // on Live: the review switch is a live-only screen
const editorA = await session(EDITOR);
const editorB = await session(EDITOR2);
const homeBeforeMerge = await publicHtml("/");
const aboutBeforeMerge = await publicHtml("/about");

// A1: a branch with a page, a menu and a theme colour is merged into live.
await newBranch(p, MERGE_BRANCH);
await p.goto(pageEdit);
await p.locator("main form #name").first().fill(MERGED_TITLE);
await saveToBranch(p);
await p.goto(base + menuHref);
const menuNameField = p.locator("main form #name").first();
const liveMenuName = await menuNameField.inputValue();
await menuNameField.fill(liveMenuName + MERGED_MENU);
await saveToBranch(p);
await p.goto(`${base}${admin}/theme/colours`);
await p.locator("#primary").fill(MERGED_COLOUR);
await Promise.all([p.waitForLoadState("load"), p.getByRole("button", { name: "Save to branch" }).first().click()]);
await p.waitForLoadState("load");
const mergeUrl = await openBranch(p, MERGE_BRANCH);
check((await text(p)).includes("Site settings"), "the merge branch holds the colour");
await keyboardRoundTrip(p, "branch-merge");
await confirmPassword(p);
await p.goto(mergeUrl);
await confirmDialog(p, "branch-merge", "20-merge-dialog.png", /page/, /menu/, /site setting/, "30 days");
const mergedPage = await text(p);
check(/Merged/.test(mergedPage) && /undo the merge until/i.test(mergedPage), "the Branch page shows Merged and the undo date", mergedPage.slice(0, 300));
check((await opener(p, "branch-merge").count()) === 0, "a merged branch has no Merge into live button");
check((await opener(p, "branch-undo").count()) === 1, "a merged branch offers Undo merge");
await shot(p, "21-merged.png");
await p.setViewportSize(sizes[390]);
await p.goto(mergeUrl);
await shot(p, "21-merged-mobile.png");
await p.setViewportSize(sizes[1440]);
// The live site, in a context with no admin cookie, shows the three changes.
const aboutMerged = await publicHtml("/about");
check(aboutMerged.includes(MERGED_TITLE), "a visitor with no cookies sees the merged page title");
const homeMerged = await publicHtml("/");
check(homeMerged !== homeBeforeMerge && homeMerged.includes(MERGED_COLOUR), "a visitor sees the merged brand colour on the home page");
await p.goto(`${base}${admin}/theme/menus`);
check((await text(p)).includes(liveMenuName + MERGED_MENU), "Menus on Live shows the merged menu name");

// A3: undo puts everything back.
await p.goto(mergeUrl);
await keyboardRoundTrip(p, "branch-undo");
await confirmPassword(p);
await p.goto(mergeUrl);
await confirmDialog(p, "branch-undo", "22-undo-dialog.png", "come off the live site");
check(/Merge undone/.test(await flash(p)), "Undo merge tells the merge is undone", (await flash(p)).slice(0, 200));
const undone = await text(p);
check(/undone/i.test(undone) && (await opener(p, "branch-undo").count()) === 0, "the Branch page shows the merge as undone", undone.slice(0, 300));
check((await publicHtml("/about")) === aboutBeforeMerge, "after Undo the public page is as it was");
check((await publicHtml("/")) === homeBeforeMerge, "after Undo the home page is as it was");
await shot(p, "23-undone.png");

// A4: discard a second branch; it leaves the list and comes back with the checkbox.
const DISCARD_BRANCH = "QA discard";
await newBranch(p, DISCARD_BRANCH);
await p.goto(pageEdit);
await p.locator("main form #name").first().fill("QA discarded title");
await saveToBranch(p);
const discardUrl = await openBranch(p, DISCARD_BRANCH);
await keyboardRoundTrip(p, "branch-discard");
await confirmDialog(p, "branch-discard", "24-discard-dialog.png", /1 change is deleted/, "audit record stays");
check(/discarded/i.test(await flash(p)), "Discard branch flashes that the branch is discarded", (await flash(p)).slice(0, 200));
check((await p.locator("main a", { hasText: DISCARD_BRANCH }).count()) === 0, "a discarded branch is not in the Branches list");
await shot(p, "25-list-without-discarded.png");
await p.getByLabel("Show merged and discarded").check({ force: true });
await Promise.all([p.waitForLoadState("load"), p.getByRole("button", { name: "Apply" }).click()]);
await p.waitForLoadState("load");
const closedRow = p.locator("main table tbody tr", { hasText: DISCARD_BRANCH }).first();
check((await closedRow.count()) === 1 && /Discarded/.test(await closedRow.innerText()), "Show merged and discarded lists the branch as Discarded");
await shot(p, "26-list-with-discarded.png");
await p.goto(discardUrl);
check((await opener(p, "branch-discard").count()) === 0 && (await opener(p, "branch-merge").count()) === 0, "a discarded branch is read-only");

// A5: with review on, an editor sends a branch for review and a second editor approves it.
await ownerLive.goto(`${base}${admin}/settings/review`);
await ownerLive.locator("#review_enabled").setChecked(true, { force: true });
await Promise.all([ownerLive.waitForLoadState("load"), ownerLive.getByRole("button", { name: "Save" }).click()]);
await ownerLive.waitForLoadState("load");
await ownerLive.goto(`${base}${admin}/settings/review`);
check(await ownerLive.locator("#review_enabled").isChecked(), "the review switch is on");

const REVIEW_BRANCH = "QA review";
await newBranch(editorA, REVIEW_BRANCH);
await editorA.goto(pageEdit);
await editorA.locator("main form #name").first().fill("QA reviewed title");
await saveToBranch(editorA);
const reviewUrl = await openBranch(editorA, REVIEW_BRANCH);
check((await opener(editorA, "branch-merge").count()) === 0, "with review on the editor sees no Merge button");
await keyboardRoundTrip(editorA, "branch-review");
await confirmDialog(editorA, "branch-review", "27-review-dialog.png", "one request");
check(/Sent for review/.test(await flash(editorA)), "Send for review tells the request was sent", (await flash(editorA)).slice(0, 200));
check(/In review/.test(await text(editorA)), "the Branch page shows In review");
await shot(editorA, "28-in-review.png");

await editorB.goto(`${base}${admin}/branches`);
check((await editorB.locator("main table tbody tr", { hasText: REVIEW_BRANCH }).first().innerText()).includes("In review"), "the second editor finds the request on the Branches list");
await openBranch(editorB, REVIEW_BRANCH);
check((await opener(editorB, "branch-approve").count()) === 1, "the second editor is offered Approve");
await keyboardRoundTrip(editorB, "branch-approve");
await confirmDialog(editorB, "branch-approve", "29-approve-dialog.png", "merges the branch into live");
check(/Approved and merged/.test(await flash(editorB)), "Approve merges the branch", (await flash(editorB)).slice(0, 200));
check(/Merged/.test(await text(editorB)), "the Branch page shows Merged after the approval");
check((await publicHtml("/about")).includes("QA reviewed title"), "the approved title is live");
await shot(editorB, "30-approved-merged.png");

// A5: a branch with a theme colour sent by an editor: Approve is off for a second editor, with the reason.
const SETTINGS_BRANCH = "QA review settings";
await newBranch(editorA, SETTINGS_BRANCH);
await editorA.goto(pageEdit);
await editorA.locator("main form #name").first().fill("QA settings branch title");
await saveToBranch(editorA);
await switchTo(ownerLive, SETTINGS_BRANCH);
await ownerLive.goto(`${base}${admin}/theme/colours`);
await ownerLive.locator("#primary").fill("#7c3aed");
await Promise.all([ownerLive.waitForLoadState("load"), ownerLive.getByRole("button", { name: "Save to branch" }).first().click()]);
await ownerLive.waitForLoadState("load");
await ownerLive.goto(`${base}${admin}/branches`);
await Promise.all([ownerLive.waitForLoadState("load"), strip(ownerLive).getByRole("button", { name: "Switch to Live" }).click()]);
await openBranch(editorA, SETTINGS_BRANCH);
await confirmDialog(editorA, "branch-review", "31-settings-review-dialog.png");
const settingsUrl = await openBranch(editorB, SETTINGS_BRANCH);
const approveBtn = editorB.getByRole("button", { name: "Approve" }).first();
check((await approveBtn.count()) === 1 && (await approveBtn.isDisabled()), "Approve is off for a second editor when the branch holds a colour");
const reason = (await editorB.locator("#branch-approve-reason").innerText().catch(() => "")).replace(/\s+/g, " ");
check(/that you may not change/.test(reason) && /settings/i.test(reason), "Approve names the settings as the reason", reason);
await shot(editorB, "32-approve-settings-reason.png");
await ownerLive.goto(settingsUrl);
await Promise.all([ownerLive.waitForLoadState("load"), opener(ownerLive, "branch-discard").click().then(() => ownerLive.locator("dialog#branch-discard button[form=\"branch-discard-form\"]").click())]);
await ownerLive.waitForLoadState("load");

// Put review back off for the sections after this one.
await ownerLive.goto(`${base}${admin}/settings/review`);
await ownerLive.locator("#review_enabled").setChecked(false, { force: true });
await Promise.all([ownerLive.waitForLoadState("load"), ownerLive.getByRole("button", { name: "Save" }).click()]);
await ownerLive.context().close();
await editorA.context().close();
await editorB.context().close();
await p.goto(`${base}${admin}/entities`);

// The cap: 20 open branches, the 21st is refused.
await p.goto(`${base}${admin}/branches`);
const countOpen = async () => (await p.locator("main table tbody tr").count());
let made = await countOpen();
// Same-origin posts from the page keep the cookies and the origin the server checks.
for (let i = made + 1; i <= 20; i++) {
  await p.evaluate(async ([url, n]) => {
    const csrf = document.querySelector('input[name="_csrf"]').value;
    await fetch(url, { method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ _csrf: csrf, name: `QA branch ${n}`, next: "" }), redirect: "manual" });
  }, [`${base}${admin}/branches`, i]);
}
await p.goto(`${base}${admin}/branches`);
check((await countOpen()) === 20, "20 open branches exist", String(await countOpen()));
await p.click('main [data-hm-open="new-branch"]');
await p.fill("#new-branch-name", "One too many");
await Promise.all([p.waitForNavigation({ waitUntil: "load" }), p.click('button[form="new-branch-form"]')]);
await p.waitForLoadState("load");
const cap = await p.locator("body").innerText();
check(cap.includes("the most a site can have"), "the 21st branch shows the cap", cap.slice(0, 120));
await shot(p, "06-cap.png");

// Switch to Live: the strip is gone.
await p.goto(`${base}${admin}/entities`);
await Promise.all([p.waitForLoadState("load"), strip(p).getByRole("button", { name: "Switch to Live" }).click()]);
await p.waitForLoadState("load");
check((await strip(p).count()) === 0, "the strip is gone after Switch to Live");

check(errors.length === 0, "no page errors", errors.join(" | "));
await b.close();
console.log(`\n${bad} failing`);
process.exit(bad ? 1 : 0);
