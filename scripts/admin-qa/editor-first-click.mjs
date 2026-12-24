// The first click into a text longer than the screen leaves the page where it is, so the caret
// lands on the words under the pointer. A small field behind the save bar still scrolls clear of it.
// Needs a published post ("QA Post 1"); nothing is saved.
// PG_BIN=... bash scripts/admin-qa/run-local.sh editor-first-click.mjs   Exit 1 on any problem.
import assert from "node:assert/strict";
import { launch, newSession, resolvePath, base } from "./lib.mjs";

const b = await launch("chromium");
const p = await newSession(b);
p.on("dialog", (d) => d.accept().catch(() => {}));
const edit = await resolvePath(p, "/admin/entities/{post}"); // the form, not the blog editor
assert.ok(edit, "could not resolve a seeded entry");
await p.setViewportSize({ width: 1280, height: 700 });
await p.goto(base + edit);
await p.waitForSelector(".ProseMirror");
await p.evaluate(() => {
  const pm = document.querySelector(".ProseMirror");
  pm.editor.commands.setContent(Array.from({ length: 60 }, (_, i) => `<p>Line ${i + 1}</p>`).join(""));
  document.activeElement?.blur();
  if (!document.querySelector(".hm-savebar")) throw new Error("no save bar on this screen");
});
const third = p.locator(".ProseMirror p").nth(2);
await third.evaluate((el) => window.scrollBy(0, el.getBoundingClientRect().top - 450));
await p.waitForTimeout(200);
const at = () => p.evaluate(() => Math.round(scrollY));
const before = await at();
const box = await third.boundingBox();
await p.mouse.move(box.x + 10, box.y + box.height / 2);
await p.mouse.down();
await p.waitForTimeout(90);
await p.mouse.up();
await p.waitForTimeout(200);
assert.equal(await at(), before, "the click moved the page");
await p.keyboard.press("End");
await p.keyboard.type(" typed");
assert.equal(await third.innerText(), "Line 3 typed");
console.log("ok   the first click leaves the page in place");

// Keyboard focus on a small field that sits under the bar.
const clear = await p.evaluate(() => {
  const bar = document.querySelector(".hm-savebar").getBoundingClientRect();
  const field = document.createElement("input");
  field.style.cssText = `position:absolute;left:300px;height:30px;top:${scrollY + bar.top + 4}px`;
  document.body.append(field);
  field.focus({ preventScroll: true });
  return field.getBoundingClientRect().bottom <= document.querySelector(".hm-savebar").getBoundingClientRect().top;
});
assert.ok(clear, "a focused field stays under the save bar");
console.log("ok   a focused field scrolls clear of the save bar");
await b.close();
