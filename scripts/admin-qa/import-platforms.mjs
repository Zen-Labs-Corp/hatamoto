// Import from another platform (export zip), at 1440 and 390: Settings > Import offers the way in, the zip is
// uploaded and scanned, the scan page shows the report rows and nothing is written, the author is picked, the
// import runs, the report shows the URL check, the failed images and the redirects. A member list is refused.
// The built binary's `import substack --scan-only --json` must report the same counts as the page, and its
// --help prints the usage. The fixture mirrors backend/internal/platformimport/testdata/zip with invented
// addresses; its images point at cdn.example.test, which cannot be fetched here: they must show as failed
// images (the posts keep the original address), which is the expected result in QA.
// Run: PG_BIN=<postgres bin> SHOTS=<dir> bash scripts/admin-qa/run-local.sh import-platforms.mjs   Exit 1 on any problem.
import fs from "node:fs";
import os from "node:os";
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

// ---- the fixture: a stored (uncompressed) zip built in memory ----
const crcTable = Array.from({ length: 256 }, (_, n) => {
  let c = n;
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c >>> 0;
});
const crc32 = (buf) => {
  let c = 0xffffffff;
  for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
};
function storedZip(files) {
  const parts = [];
  const central = [];
  let offset = 0;
  for (const [name, text] of Object.entries(files)) {
    const n = Buffer.from(name);
    const data = Buffer.from(text);
    const crc = crc32(data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(data.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(n.length, 26);
    parts.push(local, n, data);
    const cen = Buffer.alloc(46);
    cen.writeUInt32LE(0x02014b50, 0);
    cen.writeUInt16LE(20, 4);
    cen.writeUInt16LE(20, 6);
    cen.writeUInt32LE(crc, 16);
    cen.writeUInt32LE(data.length, 20);
    cen.writeUInt32LE(data.length, 24);
    cen.writeUInt16LE(n.length, 28);
    cen.writeUInt32LE(offset, 42);
    central.push(cen, n);
    offset += local.length + n.length + data.length;
  }
  const cd = Buffer.concat(central);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(Object.keys(files).length, 8);
  end.writeUInt16LE(Object.keys(files).length, 10);
  end.writeUInt32LE(cd.length, 12);
  end.writeUInt32LE(offset, 16);
  return Buffer.concat([...parts, cd, end]);
}

const csv = [
  "post_id,post_date,is_published,email_sent_at,inbox_sent_at,type,audience,title,subtitle,podcast_url",
  "1001.first-roast,2025-03-04T09:30:00.000Z,true,2025-03-04T09:30:00.000Z,2025-03-04T09:31:00.000Z,newsletter,everyone,The first roast,A small batch and a notebook,",
  "1002.members-notes,2025-03-11T09:30:00.000Z,true,2025-03-11T09:30:00.000Z,2025-03-11T09:31:00.000Z,newsletter,only_free,Notes for members,What the cupping scores meant,",
  "1003.paid-deep-dive,2025-03-18T09:30:00.000Z,true,2025-03-18T09:30:00.000Z,2025-03-18T09:31:00.000Z,newsletter,only_paid,A paid deep dive,Costs per cup in detail,",
  "1004.founders-letter,2025-03-25T09:30:00.000Z,true,2025-03-25T09:30:00.000Z,2025-03-25T09:31:00.000Z,newsletter,founding,A letter to founders,Thank you for the early belief,",
  "1005.draft-idea,,false,,,newsletter,everyone,An idea in draft,Not ready yet,",
  "",
].join("\n");
const img = (n, alt) => `<p><img src="https://cdn.example.test/img/${n}.png" alt="${alt}"></p>\n`;
const zipBytes = storedZip({
  "posts.csv": csv,
  "posts/1001.first-roast.html": `<h2>Batch one</h2>\n<p>We roasted a small batch and wrote down every step.</p>\n${img(1, "Beans in the drum")}${img(2, "The cooling tray")}`,
  "posts/1002.members-notes.html": `<p>Scores from this week's cupping, for members only.</p>\n${img(2, "The cooling tray")}`,
  "posts/1003.paid-deep-dive.html": `<p>The full cost of one cup, from green bean to the brew.</p>\n${img(3, "A cost table")}`,
  "posts/1004.founders-letter.html": `<p>A short letter to the people who joined first.</p>\n${img("missing", "A photo that is gone")}`,
  "posts/1005.draft-idea.html": "<p>Something about water hardness, to be continued.</p>\n",
});
const zipName = "example-export.zip";
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "hm-import-platforms-"));
const zipPath = path.join(tmp, zipName);
fs.writeFileSync(zipPath, zipBytes);
const memberCsv = Buffer.from("email,name,created_at,subscribed,labels\nreader@example.test,Sample Reader,2025-01-02,true,early\n");

// One public person to credit.
psql(
  "-c",
  `INSERT INTO hatamoto_entities (schema_id, name, slug, status, attributes, published_at)
   SELECT id, 'Mara Okafor', 'mara-okafor', 'published', '{"public":true}', now()
   FROM hatamoto_entity_schemas WHERE slug = 'person'
   AND NOT EXISTS (SELECT 1 FROM hatamoto_entities WHERE slug = 'mara-okafor' AND schema_id = hatamoto_entity_schemas.id)`,
);
const contentRows = () => psql("-c", "SELECT count(*) FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'substack:%'");

const b = await launch("chromium");
const p = await newSession(b, { width: 1440 });
const errors = [];
p.on("pageerror", (e) => errors.push(String(e)));
p.on("console", (m) => m.type() === "error" && !/Failed to load resource/.test(m.text()) && errors.push(m.text()));
const text = async (page) => (await page.locator("main").innerText()).replace(/\s+/g, " ");
const row = async (page, label) => (await page.locator(`#counts dt:text-is("${label}") + dd`).innerText()).trim();
const overflow = (page) => page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1);
// The progress page changes by itself; a reload is the plain way to look again.
async function until(page, selector, what, ms = 90000) {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    if (await page.locator(selector).count()) return true;
    await page.waitForTimeout(1000);
    await page.reload({ waitUntil: "load" });
  }
  check(false, `${what} (waited ${ms / 1000}s)`, (await text(page)).slice(0, 300));
  return false;
}

// Settings > Import leads to the other platforms.
await p.goto(`${base}${admin}/settings/import`, { waitUntil: "load" });
const link = p.locator('a:has-text("Import from another platform")');
check((await link.count()) === 1, "Settings > Import offers 'Import from another platform'");
await link.click();
await p.waitForURL(/\/settings\/import\/platforms$/);
check((await p.locator("h1").first().innerText()).includes("Import from another platform"), "the upload page opens");
check((await p.locator('.hm-steps__item--current').innerText()).includes("Source"), "step 1 (Source) is current");
check((await text(p)).includes("Up to 256 MB"), "the upload page names the size limit");
await shot(p, "import-platforms-upload-1440.png");

// A member list is refused as a field error, nothing is created.
await p.setInputFiles('input[name="export"]', { name: "subscribers.csv", mimeType: "text/csv", buffer: memberCsv });
await p.click('button:has-text("Scan the file")');
await p.waitForLoadState("load");
check((await text(p)).includes("Member lists are imported by your membership plugin."), "a member list is refused with the membership text");
check(!/reader@example\.test/.test(await p.content()), "the refusal does not echo the member rows");
await shot(p, "import-platforms-members-1440.png");

// The export zip: upload and scan.
await p.setInputFiles('input[name="export"]', zipPath);
await Promise.all([p.waitForURL(/\/settings\/import\/substack\/[0-9a-f-]{36}$/), p.click('button:has-text("Scan the file")')]);
const runURL = p.url();
if (await until(p, "#counts", "the scan page appears")) {
  check((await p.locator("h1").first().innerText()).includes("Scan report"), "the scan report opens on the run");
  check((await p.locator('.hm-steps__item--current').innerText()).includes("Scan report"), "step 2 (Scan report) is current");
  const posts = await row(p, "Posts");
  check(posts.startsWith("5 ") && posts.includes("2 paid") && posts.includes("1 members-only") && posts.includes("1 drafts"), "Posts row: 5 posts with access and drafts", posts);
  check((await row(p, "Authors")).includes("you pick the author"), "Authors row asks for an author");
  check((await row(p, "Tags")) === "0", "Tags row");
  check((await row(p, "Images")).startsWith("4 "), "Images row: 4", await row(p, "Images"));
  const addr = await row(p, "Old addresses");
  check(addr.startsWith("4 redirects") && addr.includes("/p/{slug}"), "Old addresses row: 4 redirects from /p/{slug}", addr);
  check((await row(p, "Kept as is")).includes("access levels"), "Kept as is row");
  check((await row(p, "Not imported")).includes("comments"), "Not imported row");
  check((await text(p)).includes("Nothing has been written yet."), "the page says nothing has been written");
  check((await contentRows()) === "0", "nothing was imported by the scan");
  check((await p.locator('a:has-text("Download report")').count()) === 1, "the report can be downloaded");
  const pageCounts = { posts: 5, images: 4, old: 4 };

  // 390 wide: the same page without sideways scroll.
  const p390 = await newSession(b, { width: 390 });
  await p390.goto(runURL, { waitUntil: "load" });
  check(!(await overflow(p390)), "390: the scan page does not scroll sideways");
  check((await p390.locator('button:has-text("Import 5 posts")').count()) === 1, "390: the import button is there");
  await shot(p390, "import-platforms-scan-390.png");
  await p390.context().close();
  await shot(p, "import-platforms-scan-1440.png");

  // The binary reads the same file to the same counts.
  const bin = process.env.HATAMOTO_BIN;
  if (!bin) check(false, "HATAMOTO_BIN is set by run-local.sh");
  else {
    const help = execFileSync(bin, ["import", "substack", "--help"], { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
    check(help.includes("usage: hatamoto import substack"), "the CLI prints 'usage: hatamoto import substack'");
    const rep = JSON.parse(execFileSync(bin, ["import", "substack", zipPath, "--scan-only", "--json"], { encoding: "utf8" }));
    check(rep.posts.total === pageCounts.posts && rep.images === pageCounts.images && rep.old_addresses === pageCounts.old, "the CLI scan gives the page's counts", JSON.stringify({ posts: rep.posts, images: rep.images, old: rep.old_addresses }));
    check((await contentRows()) === "0", "the CLI scan wrote no content");
  }

  // Pick the author and import.
  await p.selectOption('select[name="author"]', { label: "Mara Okafor" });
  await p.click('button:has-text("Import 5 posts")');
  if (await until(p, "#audit", "the report appears")) {
    check((await p.locator("h1").first().innerText()).includes("Import report"), "the import report opens");
    check((await p.locator('.hm-steps__item--current').innerText()).includes("URL check"), "step 4 (URL check) is current");
    const t = await text(p);
    check((await contentRows()) === "5", "five posts were imported", await contentRows());
    check(/Created\s*5/.test(t), "the report says 5 created", t.slice(0, 200));
    check((await p.locator("#images tbody tr").count()) >= 1 && (await p.locator("#images").innerText()).includes("cdn.example.test"), "failed images are listed with their original address");
    // The default post address is /p/{slug}, the old address itself, so no redirect is needed here.
    const redirects = await p.locator("#redirects").innerText();
    check(redirects.includes("/p/first-roast") || redirects.includes("None were needed"), "the redirects card lists redirects or says none were needed", redirects.slice(0, 300));
    const audit = (await p.locator("#audit").innerText()).replace(/\s+/g, " ");
    check(audit.includes("4 old addresses checked") && !(await p.locator("#audit table").count()), "the URL check ran on 4 addresses and none fail", audit.slice(0, 300));
    const byline = psql("-c", `SELECT count(*) FROM hatamoto_entities WHERE metadata->>'import_key' LIKE 'substack:post:%' AND byline_person_id = (SELECT id FROM hatamoto_entities WHERE slug = 'mara-okafor')`);
    check(byline === "4" || byline === "5", "the imported posts carry the picked author", byline);
    check((await p.locator('a:has-text("Download report")').count()) === 1, "the result can be downloaded");
    await shot(p, "import-platforms-report-1440.png");
    const p390 = await newSession(b, { width: 390 });
    await p390.goto(runURL, { waitUntil: "load" });
    check(!(await overflow(p390)), "390: the report page does not scroll sideways");
    await shot(p390, "import-platforms-report-390.png");
    await p390.context().close();
  }
}
check(errors.length === 0, "no console errors or page errors", errors.slice(0, 3).join(" | "));
await b.close();
fs.rmSync(tmp, { recursive: true, force: true });
if (bad) {
  console.log(`${bad} problem(s)`);
  process.exit(1);
}
console.log("import-platforms: ok");
