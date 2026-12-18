// Images in the blog editor, in a real browser: the toolbar's Image button opens the library
// with the drop area at the top; choosing a file there uploads it at once (no Upload button)
// and it goes straight into the text. Nothing is asked when a picture goes in (an upload, a
// pasted screenshot, a browser's "Copy image", a library pick) and there are no fields under
// it. Clicking the picture shows "Add alt text" and "Add caption" on it; either opens one
// popover with both fields next to the picture. Enter on a selected picture opens it too.
// Edits "QA Post 7" (seed.sh), not the post editor-link.mjs and editor-longform.mjs use. Screenshots go to SHOTS (default shots-out).
// PG_BIN=... bash scripts/admin-qa/run-local.sh editor-image.mjs   Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";
import zlib from "node:zlib";
import { launch, newSession, base, admin, here } from "./lib.mjs";

const shots = process.env.SHOTS || path.join(here, "shots-out");
fs.mkdirSync(shots, { recursive: true });

// A small solid PNG, so the test needs no fixture file. Each call gives different bytes.
let shade = 40;
function png(w = 360, h = 200) {
  const crcTable = Array.from({ length: 256 }, (_, n) => {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    return c >>> 0;
  });
  const crc = (buf) => {
    let c = 0xffffffff;
    for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type, data) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const td = Buffer.concat([Buffer.from(type), data]);
    const c = Buffer.alloc(4);
    c.writeUInt32BE(crc(td));
    return Buffer.concat([len, td, c]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0);
  ihdr.writeUInt32BE(h, 4);
  ihdr[8] = 8;
  ihdr[9] = 2;
  shade = (shade + 37) % 256;
  const row = Buffer.concat([Buffer.from([0]), Buffer.alloc(w * 3, shade)]);
  const raw = Buffer.concat(Array.from({ length: h }, () => row));
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk("IHDR", ihdr), chunk("IDAT", zlib.deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
}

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
await p.setViewportSize({ width: 1440, height: 900 });
const errors = [];
p.on("pageerror", (e) => errors.push(String(e)));
p.on("console", (m) => {
  // htmx's indicator style is refused by the admin's CSP on every swap; it is not this test's.
  if (m.type() === "error" && !m.text().includes("Content Security Policy")) errors.push(m.text());
});

await p.goto(`${base}${admin}/entities?q=${encodeURIComponent("QA Post 7")}`);
const postHref = await p.$$eval(`a[href^="${admin}/entities/"]`, (as) => as.find((a) => a.textContent.trim() === "QA Post 7")?.getAttribute("href"));
const postID = postHref?.match(/\/entities\/([0-9a-f-]{36})/)?.[1];
ok(postID, "could not find the seeded post QA Post 7");
const postPath = `${admin}/entities/${postID}/edit`;

const pm = p.locator(".ProseMirror");
const ask = p.locator("dialog.hm-ed__linkpop[open]");
const altField = ask.getByLabel("Alt text");
const capField = ask.getByLabel("Caption");
const content = () => p.inputValue("#hm-be [name=content]");
const figures = () => pm.locator("figure.hm-fig");
const lastAlt = () => figures().last().locator("img").getAttribute("alt");
const tmp = fs.mkdtempSync(path.join(process.env.TMPDIR || "/tmp", "hm-editor-image-"));

// Nothing pops up after a picture goes in, and there are no input boxes in the text.
async function noQuestion() {
  await p.waitForTimeout(400);
  ok(!(await ask.count()), "a popover opened after the image went in");
  ok(!(await pm.locator("figure.hm-fig input").count()), "there are input fields under the image");
}

// The popover sits next to the picture (just above, below or over its lower part).
async function nextToImage() {
  const img = await figures().last().locator("img").boundingBox();
  const d = await ask.boundingBox();
  ok(img && d, "no image or no popover on screen");
  const near = d.y >= img.y - d.height - 12 && d.y <= img.y + img.height + 12;
  ok(near, `the popover is not next to the image: image ${img.y}-${img.y + img.height}, popover ${d.y}-${d.y + d.height}`);
  ok(await p.evaluate(() => document.querySelector("dialog.hm-ed__linkpop[open]")?.matches(":modal")), "the popover is not modal");
}

// The test pictures are small, so the bar covers most of them: click the lower-right corner.
const selectImage = async (fig) => {
  const img = fig.locator("img");
  const box = await img.boundingBox();
  await img.click({ position: { x: box.width - 3, y: box.height - 3 } });
};

async function paste(files, { html = "", text = "" } = {}) {
  await pm.locator("p").last().click();
  await p.keyboard.press("Control+End");
  await p.evaluate(
    ({ files, html, text }) => {
      const dt = new DataTransfer();
      for (const f of files) dt.items.add(new File([Uint8Array.from(atob(f.b64), (c) => c.charCodeAt(0))], f.name, { type: "image/png" }));
      if (html) dt.setData("text/html", html);
      if (text) dt.setData("text/plain", text);
      document.querySelector(".ProseMirror").dispatchEvent(new ClipboardEvent("paste", { clipboardData: dt, bubbles: true, cancelable: true }));
    },
    { files: files.map((name) => ({ name, b64: png().toString("base64") })), html, text },
  );
}

await check("open the post", async () => {
  await p.goto(base + postPath);
  await p.waitForSelector(".ProseMirror");
  await p.evaluate(() => document.querySelector(".hm-ed--blog")?.scrollIntoView());
});

await check("the library's drop area is at the top of the picker", async () => {
  await pm.locator("p").first().click();
  await p.evaluate(() => document.querySelector('.hm-ed__bar [aria-label="Insert image from the library"]').click());
  await p.waitForSelector("#hm-media-picker[open] #picker-file", { state: "attached", timeout: 10000 });
  const drop = await p.locator("#hm-media-picker .hm-picker__upload").boundingBox();
  const search = await p.locator("#hm-media-picker #picker-q").boundingBox();
  ok(drop && search && drop.y < search.y, "the drop area is not above the search and the images");
});

await check("choosing a file in the picker uploads it and puts it in the text", async () => {
  const file = path.join(tmp, "picker-upload.png");
  fs.writeFileSync(file, png());
  const before = await figures().count();
  ok(!(await p.locator("#hm-media-picker .hm-picker__upload button[type=submit]").isVisible()), "the picker still shows an Upload button");
  await p.setInputFiles("#picker-file", file);
  await p.waitForFunction((n) => document.querySelectorAll(".ProseMirror figure.hm-fig").length === n, before + 1, { timeout: 15000 });
  ok(!(await p.evaluate(() => document.getElementById("hm-media-picker")?.open)), "the picker is still open after the upload");
  await noQuestion();
});

await check("clicking the picture offers alt text and caption; both are saved", async () => {
  const fig = figures().last();
  await selectImage(fig);
  const altBtn = fig.getByRole("button", { name: "Add alt text" });
  await altBtn.waitFor({ state: "visible", timeout: 5000 });
  ok(await fig.getByRole("button", { name: "Add caption" }).isVisible(), "no Add caption button on the selected image");
  await p.screenshot({ path: path.join(shots, "editor-image-bar.png") });
  await altBtn.click();
  await ask.waitFor({ state: "visible", timeout: 5000 });
  await nextToImage();
  ok(await altField.evaluate((e) => e === document.activeElement), "the alt text field does not have focus");
  await altField.fill("A grey test card");
  await capField.fill("The test card");
  await p.screenshot({ path: path.join(shots, "editor-image-details.png") });
  await ask.getByRole("button", { name: "Save" }).click();
  await ask.waitFor({ state: "hidden", timeout: 5000 });
  ok((await lastAlt()) === "A grey test card", `the alt text was not saved on the image: ${await lastAlt()}`);
  ok((await fig.locator("figcaption").textContent()) === "The test card", "the caption is not shown under the image");
  await p.waitForFunction(() => {
    const v = document.querySelector("#hm-be [name=content]").value;
    return v.includes('alt="A grey test card"') && v.includes("<figcaption>The test card</figcaption>");
  }, null, { timeout: 10000 });
  ok(await p.evaluate(() => !!document.activeElement?.closest(".ProseMirror")), "focus did not go back to the editor");
  ok((await fig.getByRole("button", { name: "Edit caption" }).count()) === 1, "the caption button does not say Edit");
});

await check("a pasted screenshot is uploaded without a question", async () => {
  const before = await figures().count();
  await paste(["screenshot.png"]);
  await p.waitForFunction((n) => document.querySelectorAll(".ProseMirror figure.hm-fig").length === n, before + 1, { timeout: 15000 });
  await noQuestion();
  ok((await lastAlt()) === "", "the pasted image got an alt text");
});

await check("a browser's Copy image (html <img> and the address as text) uploads the file", async () => {
  const before = await figures().count();
  await paste(["image.png"], { html: '<meta charset="utf-8"><img src="https://example.com/pic.png">', text: "https://example.com/pic.png" });
  await p.waitForFunction((n) => document.querySelectorAll(".ProseMirror figure.hm-fig").length === n, before + 1, { timeout: 15000 });
  ok(!(await content()).includes("example.com/pic.png"), "the remote address was pasted instead of the file");
  await noQuestion();
});

await check("Enter on a selected picture opens its details; Esc closes them", async () => {
  await selectImage(figures().last());
  await p.keyboard.press("Enter");
  await ask.waitFor({ state: "visible", timeout: 5000 });
  await p.keyboard.press("Escape");
  await ask.waitFor({ state: "hidden", timeout: 5000 });
  ok(await p.evaluate(() => !!document.activeElement?.closest(".ProseMirror")), "Esc did not hand focus back to the editor");
  ok((await lastAlt()) === "", "Esc changed the alt text");
});

await check("a library pick goes in at once with the library's description", async () => {
  const before = await figures().count();
  await pm.locator("p").last().click();
  await p.evaluate(() => document.querySelector('.hm-ed__bar [aria-label="Insert image from the library"]').click());
  const tile = p.locator("#hm-media-picker[open] [data-hm-pick]").first();
  await tile.waitFor({ timeout: 10000 });
  const saved = (await tile.getAttribute("data-hm-pick-alt")) ?? "";
  await tile.click();
  await p.waitForFunction((n) => document.querySelectorAll(".ProseMirror figure.hm-fig").length === n, before + 1, { timeout: 10000 });
  await noQuestion();
  const alts = await figures().evaluateAll((fs) => fs.map((f) => f.querySelector("img").alt));
  ok(alts.includes(saved), `the picked image does not carry the library's description "${saved}"`);
});

fs.rmSync(tmp, { recursive: true, force: true });
if (errors.length) {
  bad++;
  console.log(`FAIL console errors:\n  ${errors.join("\n  ")}`);
} else console.log("no console errors");
await b.close();
process.exit(bad ? 1 : 0);
