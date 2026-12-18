// Images in the blog editor, in a real browser: the toolbar's Image button opens the library
// with the drop area at the top; an upload there goes straight into the text (no second
// click on its tile), and the description (alt text) is asked at once in a modal popover
// next to the new picture. A pasted image (a screenshot, a browser's "Copy image" whose
// clipboard also carries <img> html and the address as text) is uploaded and asked about
// the same way; two pasted files are asked one after the other. Skip, the close button,
// Esc and a click outside all dismiss the question and leave the image in place.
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
function png(w = 64, h = 40) {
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
const altField = ask.getByLabel("Describe this image (alt text)");
const content = () => p.inputValue("#hm-be [name=content]");
const figures = () => pm.locator("figure.hm-fig");
const lastAlt = () => figures().last().locator("img").getAttribute("alt");
const tmp = fs.mkdtempSync(path.join(process.env.TMPDIR || "/tmp", "hm-editor-image-"));

// The question sits next to the picture (just above, below or over its lower part), never at the top of the editor.
async function nextToImage() {
  const img = await figures().last().locator("img").boundingBox();
  const d = await ask.boundingBox();
  ok(img && d, "no image or no popover on screen");
  const near = d.y >= img.y - d.height - 12 && d.y <= img.y + img.height + 12;
  ok(near, `the description popover is not next to the image: image ${img.y}-${img.y + img.height}, popover ${d.y}-${d.y + d.height}`);
  ok(await p.evaluate(() => document.querySelector("dialog.hm-ed__linkpop[open]")?.matches(":modal")), "the description popover is not modal");
}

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

await check("an upload in the picker goes into the text and asks for the description", async () => {
  const file = path.join(tmp, "picker-upload.png");
  fs.writeFileSync(file, png());
  const before = await figures().count();
  await p.setInputFiles("#picker-file", file);
  await p.locator("#hm-media-picker").getByRole("button", { name: /^Upload/ }).click();
  await ask.waitFor({ state: "visible", timeout: 15000 });
  ok(!(await p.evaluate(() => document.getElementById("hm-media-picker")?.open)), "the picker is still open after the upload");
  ok((await figures().count()) === before + 1, "the uploaded image is not in the text");
  ok(await altField.evaluate((e) => e === document.activeElement), "the description field does not have focus");
  await nextToImage();
  await p.screenshot({ path: path.join(shots, "editor-image-alt.png") });
  await altField.fill("A grey test card");
  await altField.press("Enter");
  await ask.waitFor({ state: "hidden", timeout: 5000 });
  ok((await lastAlt()) === "A grey test card", `the description was not saved on the image: ${await lastAlt()}`);
  await p.waitForFunction(() => document.querySelector("#hm-be [name=content]").value.includes('alt="A grey test card"'), null, { timeout: 10000 });
  ok(await p.evaluate(() => !!document.activeElement?.closest(".ProseMirror")), "focus did not go back to the editor");
});

await check("a pasted screenshot is uploaded and asks for the description", async () => {
  const before = await figures().count();
  await paste(["screenshot.png"]);
  await ask.waitFor({ state: "visible", timeout: 15000 });
  ok((await figures().count()) === before + 1, "the pasted image is not in the text");
  await nextToImage();
  await ask.getByRole("button", { name: "Skip" }).click();
  await ask.waitFor({ state: "hidden", timeout: 5000 });
  ok((await figures().count()) === before + 1, "Skip removed the image");
  ok((await lastAlt()) === "", "Skip changed the description");
});

await check("a browser's Copy image (html <img> and the address as text) uploads the file", async () => {
  const before = await figures().count();
  await paste(["image.png"], { html: '<meta charset="utf-8"><img src="https://example.com/pic.png">', text: "https://example.com/pic.png" });
  await ask.waitFor({ state: "visible", timeout: 15000 });
  ok((await figures().count()) === before + 1, "the copied image is not in the text");
  ok(!(await content()).includes("example.com/pic.png"), "the remote address was pasted instead of the file");
  await p.keyboard.press("Escape");
  await ask.waitFor({ state: "hidden", timeout: 5000 });
  ok(await p.evaluate(() => !!document.activeElement?.closest(".ProseMirror")), "Esc did not hand focus back to the editor");
});

await check("two pasted images are asked about one after the other", async () => {
  const before = await figures().count();
  await paste(["one.png", "two.png"]);
  await ask.waitFor({ state: "visible", timeout: 15000 });
  await p.waitForFunction((n) => document.querySelectorAll(".ProseMirror figure.hm-fig").length === n, before + 2, { timeout: 15000 });
  await altField.fill("First");
  await altField.press("Enter");
  await p.waitForFunction(() => document.querySelector("dialog.hm-ed__linkpop[open] input")?.value === "", null, { timeout: 5000 });
  await ask.waitFor({ state: "visible", timeout: 5000 });
  await altField.fill("Second");
  await ask.getByRole("button", { name: "Save description" }).click();
  await ask.waitFor({ state: "hidden", timeout: 5000 });
  const alts = await figures().evaluateAll((fs) => fs.map((f) => f.querySelector("img").alt));
  ok(alts.includes("First") && alts.includes("Second"), `each image did not get its own description: ${alts}`);
});

await check("a click outside or the close button dismisses the question", async () => {
  const before = await figures().count();
  await paste(["outside.png"]);
  await ask.waitFor({ state: "visible", timeout: 15000 });
  await p.mouse.click(5, 450);
  await ask.waitFor({ state: "hidden", timeout: 5000 });
  await paste(["closebutton.png"]);
  await ask.waitFor({ state: "visible", timeout: 15000 });
  await ask.getByRole("button", { name: "Close" }).click();
  await ask.waitFor({ state: "hidden", timeout: 5000 });
  ok((await figures().count()) === before + 2, "dismissing removed an image");
});

await check("a library pick goes in at once, prefilled with the library's description", async () => {
  const before = await figures().count();
  await pm.locator("p").last().click();
  await p.evaluate(() => document.querySelector('.hm-ed__bar [aria-label="Insert image from the library"]').click());
  const tile = p.locator("#hm-media-picker[open] [data-hm-pick]").first();
  await tile.waitFor({ timeout: 10000 });
  const saved = (await tile.getAttribute("data-hm-pick-alt")) ?? "";
  await tile.click();
  await ask.waitFor({ state: "visible", timeout: 10000 });
  ok((await figures().count()) === before + 1, "the picked image is not in the text");
  ok((await altField.inputValue()) === saved, `the field does not start with the library's description "${saved}"`);
  await ask.getByRole("button", { name: "Skip" }).click();
  await ask.waitFor({ state: "hidden", timeout: 5000 });
});

fs.rmSync(tmp, { recursive: true, force: true });
if (errors.length) {
  bad++;
  console.log(`FAIL console errors:\n  ${errors.join("\n  ")}`);
} else console.log("no console errors");
await b.close();
process.exit(bad ? 1 : 0);
