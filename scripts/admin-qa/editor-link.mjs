// The link popover in the blog editor, in a real browser: the bubble's link button opens the
// "Link address" field right under the selected words (not at the top of the editor) as a
// modal popover, the bubble is gone and nothing covers "Add link", the close button and a
// click outside close it without a link, Enter
// links exactly the words that were selected, and a caret inside a link edits or removes it.
// Needs a published post ("QA Post 1"). Screenshots go to SHOTS (default shots-out).
// PG_BIN=... bash scripts/admin-qa/run-local.sh editor-link.mjs   Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";
import { launch, newSession, resolvePath, base, here } from "./lib.mjs";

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
await p.setViewportSize({ width: 1440, height: 900 });
const errors = [];
p.on("pageerror", (e) => errors.push(String(e)));
p.on("console", (m) => {
  if (m.type() === "error") errors.push(m.text());
});

const postPath = await resolvePath(p, "/admin/entities/{post}/edit");
ok(postPath, "could not resolve the seeded post");

const pm = p.locator(".ProseMirror");
const pop = p.locator("dialog.hm-ed__linkpop");
const field = pop.getByLabel("Link address");
const content = () => p.inputValue("#hm-be [name=content]");
const word = () => pm.locator("p", { hasText: "Read the field notes today." }).last();
// Selects "field notes" in the last paragraph with the mouse, which brings up the bubble.
const selectWords = async () => {
  const para = word();
  await para.scrollIntoViewIfNeeded();
  await p.evaluate(() => {
    const ps = [...document.querySelectorAll(".ProseMirror p")].filter((e) => e.textContent.includes("Read the field notes today."));
    const t = ps.at(-1).firstChild;
    const i = t.textContent.indexOf("field notes");
    const r = document.createRange();
    r.setStart(t, i);
    r.setEnd(t, i + "field notes".length);
    document.querySelector(".ProseMirror").focus();
    getSelection().removeAllRanges();
    getSelection().addRange(r);
  });
  await p.waitForSelector(".hm-bubble", { state: "visible", timeout: 5000 });
};
const openFromBubble = async () => {
  await selectWords();
  await p.locator(".hm-bubble").getByRole("button", { name: "Link" }).click();
  await pop.waitFor({ state: "visible", timeout: 5000 });
};
const wordsRect = () =>
  p.evaluate(() => {
    const ps = [...document.querySelectorAll(".ProseMirror p")].filter((e) => e.textContent.includes("Read the field notes today."));
    const t = ps.at(-1).querySelector(".hm-ed__pending") ?? ps.at(-1);
    const r = t.getBoundingClientRect();
    return { top: r.top, bottom: r.bottom, left: r.left };
  });

await check("a paragraph far down the post", async () => {
  await p.goto(base + postPath);
  await p.waitForSelector(".ProseMirror");
  await pm.click();
  await p.keyboard.press("Control+End");
  for (let i = 0; i < 25; i++) {
    await p.keyboard.press("Enter");
    await p.keyboard.type(`Filler line ${i + 1}.`);
  }
  await p.keyboard.press("Enter");
  await p.keyboard.type("Read the field notes today.");
});

await check("the bubble's link button opens the field under the selected words", async () => {
  await openFromBubble();
  ok(await field.evaluate((e) => e === document.activeElement), "the address field does not have focus");
  const w = await wordsRect();
  const f = await pop.boundingBox();
  const below = f.y >= w.bottom - 1 && f.y - w.bottom < 40;
  const above = f.y + f.height <= w.top + 1 && w.top - (f.y + f.height) < 40; // flipped: no room under the words
  ok(below || above, `the popover is not next to the words: words ${w.top}-${w.bottom}, popover ${f.y}-${f.y + f.height}`);
  ok(f.y + f.height <= 900, "the popover runs off the screen");
  ok(!(await p.locator(".hm-bubble").isVisible()), "the bubble is still showing over the popover");
  ok(await pm.locator(".hm-ed__pending", { hasText: "field notes" }).count(), "the selected words are not marked while the field has focus");
  const apply = await pop.getByRole("button", { name: "Add link" }).boundingBox();
  const hit = await p.evaluate(([x, y]) => document.elementFromPoint(x, y)?.textContent, [apply.x + apply.width / 2, apply.y + apply.height / 2]);
  ok(hit === "Add link", `something covers Add link: ${hit}`);
  ok(await p.evaluate(() => document.querySelector("dialog.hm-ed__linkpop")?.matches(":modal")), "the popover is not modal");
  ok(!(await pop.getByRole("button", { name: "Remove" }).isVisible()), "Remove shows for words that are not a link");
  await p.screenshot({ path: path.join(shots, "editor-link-popover.png") });
});

await check("a click outside closes it and links nothing", async () => {
  await field.fill("https://example.com/notes");
  await p.mouse.click(5, 450);
  await pop.waitFor({ state: "hidden", timeout: 5000 });
  ok(!(await content()).includes("example.com/notes"), "a click outside created a link");
  ok((await pm.locator(".hm-ed__pending").count()) === 0, "the words are still marked after closing");
});

await check("the close button closes it and links nothing", async () => {
  await openFromBubble();
  await field.fill("https://example.com/closed");
  await pop.getByRole("button", { name: "Close" }).click();
  await pop.waitFor({ state: "hidden", timeout: 5000 });
  ok(!(await content()).includes("example.com/closed"), "the close button created a link");
});

await check("Enter links exactly the selected words", async () => {
  await openFromBubble();
  await field.fill("https://example.com/notes");
  await field.press("Enter");
  await pop.waitFor({ state: "hidden", timeout: 5000 });
  await p.waitForFunction(() => document.querySelector("#hm-be [name=content]").value.includes("example.com/notes"), null, { timeout: 10000 });
  const html = await content();
  ok(/Read the <a [^>]*href="https:\/\/example\.com\/notes"[^>]*>field notes<\/a> today\./.test(html), `the link is not on "field notes": ${html.slice(html.lastIndexOf("Read the"), html.lastIndexOf("Read the") + 200)}`);
  ok(await p.evaluate(() => !!document.activeElement?.closest(".ProseMirror")), "focus did not go back to the editor");
});

await check("a caret inside the link edits the whole link, Remove unlinks it", async () => {
  await word().locator("a").click();
  await p.evaluate(() => document.querySelector('.hm-ed__bar [aria-label="Link"]').click());
  await pop.waitFor({ state: "visible", timeout: 5000 });
  ok((await field.inputValue()) === "https://example.com/notes", "the field does not show the current address");
  ok(await pop.getByRole("button", { name: "Update link" }).isVisible(), "the primary button does not say Update link for an existing link");
  await pop.getByRole("button", { name: "Remove" }).click();
  await pop.waitFor({ state: "hidden", timeout: 5000 });
  await p.waitForFunction(() => !document.querySelector("#hm-be [name=content]").value.includes("example.com/notes"), null, { timeout: 10000 });
});

await check("Esc closes it and hands focus back to the editor", async () => {
  await openFromBubble();
  await p.keyboard.press("Escape");
  await pop.waitFor({ state: "hidden", timeout: 5000 });
  ok(await p.evaluate(() => !!document.activeElement?.closest(".ProseMirror")), "focus did not go back to the editor");
});

console.log(errors.length ? `console errors: ${errors.join(" | ")}` : "no console errors");
if (errors.length) bad++;
await b.close();
process.exit(bad ? 1 : 0);
