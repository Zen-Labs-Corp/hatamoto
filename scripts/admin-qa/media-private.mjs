// Private media folder: upload a file, move it to a folder, turn the folder private (the confirm step first),
// then check the file has no public address, its old /media/ address is gone and the admin still previews it.
// The folder is made public again and the file deleted at the end.
// node scripts/admin-qa/media-private.mjs   Exit 1 on a failed check. OUT = where screenshots go.
import fs from "node:fs";
import path from "node:path";
import { launch, newSession, base, admin, outDir } from "./lib.mjs";

const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");
const folder = "QA Private";
const b = await launch();
const p = await newSession(b, { theme: "light", width: 1440 });
let bad = 0;
const ok = (c, m) => { console.log(`${c ? "ok  " : "FAIL"} ${m}`); if (!c) bad++; };
const settled = async () => { await p.evaluate(() => Promise.all(document.getAnimations().map((a) => a.finished.catch(() => {})))); await p.waitForTimeout(800); }; // a page swap crossfades
const shot = async (name) => { await settled(); return p.screenshot({ path: path.join(outDir, name), fullPage: true }); };
const status = (u) => p.evaluate(async (x) => (await fetch(x, { redirect: "manual", cache: "no-store" })).status, u);
fs.mkdirSync(outDir, { recursive: true });
const tmp = path.join(outDir, "qa-private-pixel.png");
fs.writeFileSync(tmp, png);

await p.goto(`${base}${admin}/media/new`);
await p.setInputFiles("input[type=file][name=file]", tmp);
await Promise.all([p.waitForNavigation(), p.locator('form[action$="/media/upload"] button[type=submit]').first().click()]);
const created = new URL(p.url()).searchParams.get("created");
ok(!!created, "the upload redirects with the new file id");
fs.rmSync(tmp, { force: true });
const detail = `${base}${admin}/media/${created}`;
await p.goto(detail);
await p.fill("#new_folder", folder);
await Promise.all([p.waitForNavigation(), p.locator("button[type=submit]", { hasText: /^Save/ }).first().click()]);
await p.goto(detail);
const oldAddress = await p.inputValue("#file-address");
ok(oldAddress.startsWith("/media/") || oldAddress.includes("/media/"), `the file has a public address (${oldAddress})`);
ok((await status(new URL(oldAddress, base).pathname)) === 200, "the public address serves the file");

const settings = `${base}${admin}/media/folder?name=${encodeURIComponent(folder)}`;
await p.goto(settings);
ok((await p.textContent("body")).includes("Files in this folder are never public"), "the folder settings page shows the Private help text");
await shot("media-private-folder-settings.png");
await p.locator("label.hm-switch[for=folder-private]").click();
await Promise.all([p.waitForNavigation(), p.locator("#folder-settings-form button[type=submit]").click()]);
const confirm = await p.textContent("body");
ok(confirm.includes("Make this folder private?") && confirm.includes("1 file move to private storage"), "the confirm step lists the files count before anything moves");
ok((await status(new URL(oldAddress, base).pathname)) === 200, "nothing moved yet: the old address still works");
await shot("media-private-folder-confirm.png");
await Promise.all([p.waitForNavigation(), p.locator("button[type=submit]", { hasText: "Make private" }).click()]);
ok((await p.textContent("body")).includes("Folder is now private"), "the flip reports the move");

ok((await status(new URL(oldAddress, base).pathname)) === 404, "the old /media/ address is 404");
await p.goto(detail);
ok((await p.textContent("body")).includes("Private. No public address."), "the detail page says Private. No public address.");
ok((await p.locator("#file-address").count()) === 0, "no Address field for a private file");
const img = p.locator(".hm-media-detail__preview img");
await img.waitFor({ state: "attached" }); // a 1x1 pixel is not "visible"
await p.waitForFunction(() => { const i = document.querySelector(".hm-media-detail__preview img"); return i && i.complete; });
ok(await img.evaluate((i) => i.naturalWidth > 0), "the preview loads through a signed link");
await shot("media-private-detail.png");
const opened = await p.goto(`${base}${admin}/media/${created}/file?size=original`);
ok(opened.status() === 200 && /^image\//.test(opened.headers()["content-type"]) && opened.url().includes("/-/pm/"), "the admin file route opens the file through a /-/pm/ link");

// Back to public, then clean up.
await p.goto(settings);
await p.locator("label.hm-switch[for=folder-private]").click();
await Promise.all([p.waitForNavigation(), p.locator("#folder-settings-form button[type=submit]").click()]);
await Promise.all([p.waitForNavigation(), p.locator("button[type=submit]", { hasText: "Make public" }).click()]);
ok((await p.textContent("body")).includes("Folder is now public"), "making the folder public moves the file back");
await p.goto(detail.replace(/\/?$/, "/delete"));
await Promise.all([p.waitForNavigation(), p.locator(".hm-confirmcard button[type=submit]").click()]);
await b.close();
if (bad) { console.log(`${bad} check(s) failed`); process.exit(1); }
console.log("media-private: all checks passed");
