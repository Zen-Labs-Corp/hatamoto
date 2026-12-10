// Media upload queue: 100 files in one pick all arrive in the chosen folder, at most two
// requests are in flight with at most 20 files each, and a file failing three times is
// listed with the server's reason. node scripts/admin-qa/upload-queue.mjs  Exit 1 on a failed check.
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import zlib from "node:zlib";
import { launch, newSession, base, admin, outDir } from "./lib.mjs";

const b = await launch();
const p = await newSession(b, { theme: "light", width: 1440 });
let bad = 0;
const ok = (c, m) => { console.log(`${c ? "ok  " : "FAIL"} ${m}`); if (!c) bad++; };
const dir = fs.mkdtempSync(path.join(os.tmpdir(), "hm-queue-"));
const FOLDER = `QA Queue ${Date.now()}`;
const COUNT = 100;

// A small valid PNG; the colour differs per file so the files differ.
const chunk = (type, data) => {
  const body = Buffer.concat([Buffer.from(type), data]);
  const len = Buffer.alloc(4); len.writeUInt32BE(data.length);
  const crc = Buffer.alloc(4); crc.writeUInt32BE(zlib.crc32(body));
  return Buffer.concat([len, body, crc]);
};
const png = (file, n) => {
  const ihdr = Buffer.alloc(13); ihdr.writeUInt32BE(2, 0); ihdr.writeUInt32BE(2, 4); ihdr[8] = 8; ihdr[9] = 2;
  const row = Buffer.concat([Buffer.from([0]), Buffer.from(Array.from({ length: 2 }, () => [n % 256, (n * 7) % 256, (n * 13) % 256]).flat())]);
  fs.writeFileSync(file, Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", ihdr), chunk("IDAT", zlib.deflateSync(Buffer.concat([row, row]))), chunk("IEND", Buffer.alloc(0))]));
  return file;
};
const make = (name, n) => png(path.join(dir, name), n);

// Deletes every qa-q-* file (a page of 24 at a time, through the bulk form).
const cleanup = async () => {
  for (let i = 0; i < 12; i++) {
    await p.goto(`${base}${admin}/media?q=qa-q-`);
    const ids = await p.$$eval('figure[id^="media-"]', (els) => els.map((e) => e.id.slice(6)));
    if (!ids.length) return;
    await p.evaluate(async ({ ids, url }) => {
      const fd = new URLSearchParams({ action: "delete", confirmed: "1", back: location.pathname, _csrf: document.querySelector('input[name="_csrf"]').value });
      ids.forEach((id) => fd.append("id", id));
      await fetch(url, { method: "POST", body: fd });
    }, { ids, url: `${admin}/media/bulk` });
  }
};

// Records the files per upload request and how many requests overlap; failFor makes a request fail.
let seen = null;
let failFor = "";
let routed = false;
const isUpload = (u) => u.pathname.endsWith("/media/upload") && u.searchParams.get("json") === "1";
const watch = async (fail = "") => {
  seen = { max: 0, inflight: 0, counts: [], failed: 0 };
  failFor = fail;
  if (routed) return seen;
  routed = true;
  // Requests are continued untouched (a re-sent request would lose its same-origin headers);
  // one finishes when its response arrives.
  const done = (req) => { if (isUpload(new URL(req.url()))) seen.inflight--; };
  p.on("requestfinished", done);
  p.on("requestfailed", done);
  await p.route((u) => isUpload(u), async (route) => {
    const body = route.request().postDataBuffer()?.toString("latin1") ?? "";
    seen.counts.push((body.match(/name="file"/g) ?? []).length);
    if (failFor && body.includes(failFor)) {
      seen.failed++;
      await route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ files: [], errors: ["Forced failure."] }) });
      return;
    }
    seen.inflight++;
    seen.max = Math.max(seen.max, seen.inflight);
    await route.continue();
  });
  return seen;
};

const submit = () => p.locator('form[data-hm-upload-queue] button[type=submit]').first().click();

try {
  await cleanup();

  // The target folder has to exist for the select: move one seed file into it.
  await p.goto(`${base}${admin}/media/new`);
  await p.setInputFiles('input[type=file][name=file]', make("qa-q-seed.png", 250));
  await Promise.all([p.waitForURL(/\/media\?.*created=/), submit()]);
  await p.goto(`${base}${admin}/media?q=qa-q-seed`);
  await p.locator('figure[id^="media-"] a').first().click();
  await p.fill("#new_folder", FOLDER);
  await Promise.all([p.waitForNavigation(), p.locator('button[type=submit]', { hasText: /^Save/ }).first().click()]);

  // A1/A2: 100 files into the folder.
  const files = Array.from({ length: COUNT }, (_, i) => make(`qa-q-${String(i + 1).padStart(3, "0")}.png`, i + 1));
  const a = await watch();
  await p.goto(`${base}${admin}/media/new`);
  ok(await p.locator("[data-hm-upload-folder-button]").isVisible(), "Choose a folder shows with JavaScript");
  await p.selectOption("#upload-folder", { label: FOLDER });
  await p.setInputFiles('input[type=file][name=file]', files);
  await Promise.all([p.waitForURL(/\/media\?.*created=/, { timeout: 120000 }), submit()]).catch(async (e) => {
    console.log("state:", await p.locator("form[data-hm-upload-queue]").innerText());
    throw e;
  });
  ok(a.counts.reduce((x, y) => x + y, 0) === COUNT, `${COUNT} files sent in ${a.counts.length} requests`);
  ok(a.max <= 2 && a.max >= 1, `at most two requests in flight (saw ${a.max})`);
  ok(a.counts.every((n) => n <= 20), `every request carries at most 20 files (${a.counts.join(",")})`);
  ok(new URL(p.url()).searchParams.get("folder") === FOLDER || p.url().includes(encodeURIComponent(FOLDER).replace(/%20/g, "+")), "the library opens on the chosen folder");
  const names = new Set();
  for (let page = 1; page <= 8; page++) {
    await p.goto(`${base}${admin}/media?folder=${encodeURIComponent(FOLDER)}&q=qa-q-&view=list&page=${page}`);
    const found = (await p.content()).match(/qa-q-\d{3}\.png/g) ?? [];
    found.forEach((n) => names.add(n));
  }
  ok(names.size === COUNT, `all ${COUNT} files are in the folder (found ${names.size})`);

  // A3: a file that always fails is listed with the server's reason; the others arrive.
  await cleanup();
  const f = await watch("qa-q-fail.png");
  const three = [make("qa-q-fail.png", 3), make("qa-q-a.png", 4), make("qa-q-b.png", 5)];
  await p.goto(`${base}${admin}/media/new`);
  await p.setInputFiles('input[type=file][name=file]', three);
  await submit();
  await p.locator("[data-hm-upload-failures]").waitFor({ state: "visible", timeout: 60000 });
  const box = p.locator("[data-hm-upload-failures]");
  ok(f.failed === 3, `the failing file was tried 3 times (${f.failed})`);
  ok((await box.textContent()).includes("qa-q-fail.png") && (await box.textContent()).includes("Forced failure."), "the failure list names the file and the server's reason");
  ok(await p.getByRole("button", { name: "Retry failed" }).isVisible(), "Retry failed is offered");
  ok((await p.locator("[data-hm-upload-failures-text]").textContent()).includes("Uploaded 2 of 3"), "the summary says 2 of 3 arrived");
  ok(await p.evaluate(() => document.activeElement?.matches("[data-hm-upload-retry]")), "focus is on Retry failed after a partial failure");
  fs.mkdirSync(outDir, { recursive: true });
  await p.screenshot({ path: path.join(outDir, "upload-queue-failures.png"), fullPage: true });
  await p.goto(`${base}${admin}/media?q=qa-q-&view=list`);
  const html = await p.content();
  ok(html.includes("qa-q-a.png") && html.includes("qa-q-b.png") && !html.includes("qa-q-fail.png"), "the other two files were uploaded");
} finally {
  await cleanup().catch((e) => console.log("cleanup:", e.message));
  fs.rmSync(dir, { recursive: true, force: true });
  await b.close();
}
if (bad) { console.log(`${bad} check(s) failed`); process.exit(1); }
console.log("upload-queue: all checks passed");
