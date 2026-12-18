// The long-form blocks in the blog editor, end to end in a real browser: footnotes, pull quote,
// gallery, audio and file are inserted from the slash menu, saved, reloaded and found again with
// byte-identical markup; deleting a footnote marker renumbers the list.
// Needs a published post ("QA Post 1"). Uploads its own audio, PDF and image fixtures.
// Screenshots go to SHOTS (default shots-out next to this script).
// PG_BIN=... bash scripts/admin-qa/run-local.sh editor-longform.mjs   Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";
import { launch, newSession, resolvePath, base, admin, here } from "./lib.mjs";

const shots = process.env.SHOTS || path.join(here, "shots-out");
fs.mkdirSync(shots, { recursive: true });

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
const errors = [];
p.on("pageerror", (e) => errors.push(String(e)));
p.on("console", (m) => {
  if (m.type() === "error") errors.push(m.text());
});
p.on("dialog", (d) => d.accept().catch(() => {}));

const postPath = await resolvePath(p, "/admin/entities/{post}/edit");
ok(postPath, "could not resolve the seeded post");

// ---- fixtures -------------------------------------------------------------------------------
const png = (rgb) => {
  // A 1x1 PNG: signature, IHDR, one IDAT, IEND. CRCs and the zlib stream are fixed per colour.
  const crc = (buf) => {
    let c, crcv = 0xffffffff;
    for (const byte of buf) {
      c = (crcv ^ byte) & 0xff;
      for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
      crcv = (crcv >>> 8) ^ c;
    }
    return (crcv ^ 0xffffffff) >>> 0;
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
  ihdr.writeUInt32BE(1, 0);
  ihdr.writeUInt32BE(1, 4);
  ihdr[8] = 8;
  ihdr[9] = 2;
  const zlib = requireZlib();
  const raw = Buffer.from([0, ...rgb]);
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk("IHDR", ihdr), chunk("IDAT", zlib.deflateSync(raw)), chunk("IEND", Buffer.alloc(0))]);
};
function requireZlib() {
  return zlibModule;
}
import zlibModule from "node:zlib";

const mp3 = Buffer.concat([Buffer.from("ID3\x03\x00\x00\x00\x00\x00\x00", "latin1"), Buffer.alloc(2048)]);
const pdf = Buffer.from("%PDF-1.4\n1 0 obj<</Type/Catalog>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n");
const files = [
  { name: "episode.mp3", mimeType: "audio/mpeg", buffer: mp3 },
  { name: "report.pdf", mimeType: "application/pdf", buffer: pdf },
  { name: "qa-gallery-a.png", mimeType: "image/png", buffer: png([200, 40, 40]) },
  { name: "qa-gallery-b.png", mimeType: "image/png", buffer: png([40, 40, 200]) },
];

await check("fixtures upload to the library", async () => {
  await p.goto(`${base}${admin}/media`);
  const csrf = await p.getAttribute('meta[name="csrf-token"]', "content");
  for (const f of files) {
    // From the page, like the library's own dropzone: same origin, cookies and CSRF header.
    const res = await p.evaluate(
      async ([url, token, name, type, b64]) => {
        const body = new FormData();
        body.append("_csrf", token);
        body.append("file", new Blob([Uint8Array.from(atob(b64), (c) => c.charCodeAt(0))], { type }), name);
        const r = await fetch(url, { method: "POST", body, headers: { "X-CSRF-Token": token }, credentials: "same-origin" });
        return { status: r.status, text: await r.text() };
      },
      [`${admin}/media/upload?json=1`, csrf, f.name, f.mimeType, f.buffer.toString("base64")],
    );
    ok(res.status === 200 && res.text.includes('"url"'), `upload of ${f.name} failed: ${res.status} ${res.text.slice(0, 200)}`);
  }
});

// ---- helpers --------------------------------------------------------------------------------
const content = () => p.inputValue("#hm-be [name=content]");
const pm = p.locator(".ProseMirror");
const slash = async (query, { afterText = false } = {}) => {
  // The menu opens at the start of a line or after a space.
  await p.keyboard.type(`${afterText ? " " : ""}/${query}`);
  await p.waitForSelector('.hm-slash [role="option"]', { state: "visible", timeout: 5000 });
  await p.keyboard.press("Enter");
};
const askNote = async (text) => {
  const field = p.getByRole("textbox", { name: "Footnote text" });
  await field.waitFor({ state: "visible", timeout: 5000 });
  await field.fill(text);
  await field.press("Enter");
  // The row hands focus back to the editor; typing before that lands nowhere.
  await p.waitForFunction(() => !!document.activeElement?.closest(".ProseMirror"), null, { timeout: 5000 });
};
// Picks the library tile whose name matches (the dialog stays on the type the opener asked for).
const pickTile = async (name) => {
  const dlg = p.locator("#hm-media-picker");
  await dlg.waitFor({ state: "visible", timeout: 10000 });
  const tile = dlg.locator(".hm-pickertile", { hasText: name }).first();
  await tile.waitFor({ state: "visible", timeout: 10000 });
  await tile.click();
  await dlg.waitFor({ state: "hidden", timeout: 5000 });
};
// Puts the caret in the paragraph just above the footnote list (each block insert leaves an empty one there).
const caretInEmptyParagraph = async () => {
  await pm.locator("xpath=./ol[contains(@class,'hm-ed__footnotes')]/preceding-sibling::p[1]").click();
};
const synced = (needle) => p.waitForFunction(([n]) => document.querySelector("#hm-be [name=content]").value.includes(n), [needle], { timeout: 10000 });

await check("insert the five blocks from the slash menu", async () => {
  await p.goto(base + postPath);
  await p.waitForSelector(".ProseMirror");
  await pm.click();
  await p.keyboard.press("Control+End");
  await p.keyboard.press("Enter");
  await p.keyboard.type("Margins came from 61 roasters.");
  await slash("foot", { afterText: true });
  await askNote("Survey method: an online form.");
  await p.keyboard.type(" Smaller batches won.");
  await slash("foot", { afterText: true });
  await askNote("Batches under 20 kg.");
  await synced('id="fn-2"');

  // gallery: the first image from the picker, then columns, a second image and a caption
  await p.keyboard.press("Enter");
  await slash("gal");
  await pickTile("qa-gallery-a.png");
  const gallery = pm.locator(".hm-ed__gallery").first();
  await gallery.waitFor({ state: "visible", timeout: 5000 });
  await gallery.getByLabel("Images per row").selectOption("2");
  await gallery.getByRole("button", { name: "Add an image" }).click();
  await pickTile("qa-gallery-b.png");
  await gallery.getByRole("button", { name: /^Alt text and caption for image 2/ }).click();
  const details = p.locator("dialog.hm-ed__linkpop[open]");
  await details.waitFor({ state: "visible", timeout: 5000 });
  await details.getByLabel("Caption").fill("Green beans");
  await details.getByRole("button", { name: "Save" }).click();
  await details.waitFor({ state: "hidden", timeout: 5000 });
  await synced("hm-gallery--2");

  // audio: the picker lists the MP3 and no image
  await caretInEmptyParagraph();
  await slash("aud");
  const dlg = p.locator("#hm-media-picker");
  await dlg.waitFor({ state: "visible", timeout: 10000 });
  await dlg.locator(".hm-pickertile", { hasText: "episode.mp3" }).first().waitFor({ timeout: 10000 });
  ok((await dlg.locator(".hm-pickertile", { hasText: "qa-gallery-a.png" }).count()) === 0, "the audio picker lists an image");
  await pickTile("episode.mp3");

  // file: PDFs only
  await caretInEmptyParagraph();
  await slash("file");
  await pickTile("report.pdf");

  // pull quote in the last empty paragraph
  await caretInEmptyParagraph();
  await slash("pull");
  await p.keyboard.type("Smaller batches won.");
  await synced("hm-pullquote");
  await p.screenshot({ path: path.join(shots, "longform-editor.png"), fullPage: false });
});

const expected = ['class="hm-fn-ref"', 'id="fn-2"', "hm-pullquote", "hm-gallery hm-gallery--2", '<audio controls="" src="', 'class="hm-file"'];
let saved = "";
await check("the markup has every block", async () => {
  saved = await content();
  for (const s of expected) ok(saved.includes(s), `missing ${s} in:\n${saved}`);
  // Footnote syncing must not leave empty paragraphs behind: none before the list, one trailing at most after the text typed here.
  ok(!/<p>\s*<\/p>\s*<ol class="hm-footnotes"/.test(saved), `an empty paragraph sits right before the footnote list:\n${saved}`);
  ok((saved.slice(saved.indexOf("Margins came")).match(/<p>\s*<\/p>/g) || []).length <= 1, `more than the one trailing empty paragraph:\n${saved}`);
  ok(/<span>\(PDF, \d+(\.\d)? (bytes|KB|MB)\)<\/span>/.test(saved), "the file span does not read (TYPE, SIZE)");
});

await check("save, reload: the same markup, byte for byte", async () => {
  const saving = p.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === postPath, { timeout: 15000 });
  await p.evaluate(() => {
    const f = document.querySelector("#hm-be");
    f.requestSubmit(f.querySelector("button[name=_op][value=save]"));
  });
  const res = await saving;
  ok(res.status() < 400 || res.status() === 303, `save answered ${res.status()}`);
  await p.waitForLoadState("load");
  await p.goto(base + postPath);
  await p.waitForSelector(".ProseMirror");
  const after = await content();
  for (const s of expected) ok(after.includes(s), `missing ${s} after reload in:\n${after}`);
  ok(after === saved, `the reloaded textarea differs from the saved one:\n--- before ---\n${saved}\n--- after ---\n${after}`);
});

await check("deleting the first footnote marker renumbers the list", async () => {
  const before = await content();
  ok(before.includes('<li id="fn-2">'), "the two notes are not there");
  const ref = pm.locator("sup.hm-fn-ref").first();
  // A click on the marker selects it as one unit; retry if the click only moved the caret.
  for (let i = 0; i < 4; i++) {
    await ref.click({ position: { x: 2, y: 2 } });
    if (await ref.evaluate((e) => e.classList.contains("ProseMirror-selectednode"))) break;
  }
  ok(await ref.evaluate((e) => e.classList.contains("ProseMirror-selectednode")), "the first marker could not be selected");
  await p.keyboard.press("Delete");
  await p.waitForFunction(() => !document.querySelector("#hm-be [name=content]").value.includes('id="fn-2"'), null, { timeout: 10000 }).catch(async () => {
    throw new Error(`the marker was not deleted; editor html: ${(await pm.innerHTML()).slice(0, 900)} | selection: ${await p.evaluate(() => String(getSelection()))}`);
  });
  const now = await content();
  ok((now.match(/<li id="fn-/g) || []).length === 1, `expected one list item:\n${now}`);
  ok(/<li id="fn-1">Batches under 20 kg\./.test(now), `the remaining note is not the old second one:\n${now}`);
  await p.screenshot({ path: path.join(shots, "longform-footnote-renumbered.png") });
});

ok(true, "");
console.log(errors.length ? `console errors: ${errors.join(" | ")}` : "no console errors");
if (errors.length) bad++;
await b.close();
process.exit(bad ? 1 : 0);
