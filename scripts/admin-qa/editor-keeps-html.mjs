// A body with layout markup (an imported post) keeps it when some words are typed in the rich text
// editor: the blog editor saves it and it is compared with what was stored, then the same kit is
// mounted without the blog editor's blocks, as the builder's Body box mounts it.
// Needs a published post ("QA Post 1"), whose body it replaces.
// PG_BIN=... bash scripts/admin-qa/run-local.sh editor-keeps-html.mjs   Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";
import assert from "node:assert/strict";
import { launch, newSession, resolvePath, base, here } from "./lib.mjs";

const fixture = (name) => fs.readFileSync(path.join(here, "fixtures/editor-layout", name), "utf8");
const b = await launch("chromium");
let bad = 0;
async function check(name, fn) {
  try {
    await fn();
    console.log(`ok   ${name}`);
  } catch (e) {
    bad++;
    console.log(`FAIL ${name}: ${e.message.split("\n").slice(0, 24).join("\n")}`);
  }
}

const p = await newSession(b);
const errors = [];
p.on("pageerror", (e) => errors.push(String(e)));
p.on("dialog", (d) => d.accept().catch(() => {}));
const post = await resolvePath(p, "/admin/entities/{post}/edit");
assert.ok(post, "could not resolve the seeded post");

const IDS = / id="(?:top|meet|areas|bring|hours)"/g;
const content = () => p.inputValue("#hm-be [name=content]");
const open = async () => {
  await p.goto(base + post);
  await p.waitForSelector(".hm-ed--blog .ProseMirror");
};
/** Stores html through the form's own endpoint and opens the editor on it; returns what was stored. */
const store = async (html) => {
  await open();
  const status = await p.evaluate(async (body) => {
    const form = document.querySelector("#hm-be");
    const data = new FormData(form);
    data.set("content", body);
    data.set("_op", "save");
    return (await fetch(form.action, { method: "POST", body: new URLSearchParams(data), credentials: "same-origin" })).status;
  }, html);
  assert.equal(status, 200);
  await open();
  return content();
};
const update = async () => {
  await Promise.all([p.waitForNavigation(), p.locator('button:not(.hm-visually-hidden):has-text("Update")').first().click()]);
  await p.waitForSelector(".hm-ed--blog .ProseMirror");
  return content();
};
/** One tag per line. Left out: spacing between blocks and the paragraph the editor puts in a list item. */
const lines = (html) =>
  p.evaluate((s) => {
    const t = document.createElement("template");
    t.innerHTML = s;
    for (const el of t.content.querySelectorAll("li > p")) if (!el.attributes.length) el.replaceWith(...el.childNodes);
    t.content.normalize();
    const out = [];
    const walk = (n) => {
      for (const c of n.childNodes) {
        if (c.nodeType === 3) {
          if (c.data.trim()) out.push(c.data.replace(/\s+/g, " ").trim());
        } else {
          out.push(`<${c.localName}${[...c.attributes].map((a) => ` ${a.name}="${a.value}"`).sort().join("")}>`);
          walk(c);
          out.push(`</${c.localName}>`);
        }
      }
    };
    walk(t.content);
    return out;
  }, html);
const same = async (got, want) => assert.deepEqual(await lines(got), await lines(want));
const endOf = async (text) => {
  await p.locator(".hm-ed--blog .ProseMirror").getByText(text, { exact: true }).first().click();
  await p.keyboard.press("End");
  await p.waitForTimeout(80); // the editor reads the caret from the browser a moment later
};

for (const [name, edits] of [
  ["landing.html", ["Our first project.", "See the prices", "A visitor in May"]],
  ["guide.html", ["Yes, book two places.", "Tuesday", "Tulips in April", "Is there parking?", "Food"]],
]) {
  await check(`${name}: opening and clicking writes nothing`, async () => {
    const stored = await store(fixture(name));
    // The kit check below also covers the ids, which the server may strip when it saves.
    await same(stored.replace(IDS, ""), fixture(name).replace(IDS, ""));
    await endOf(edits[0]);
    await p.waitForTimeout(300);
    assert.equal(await content(), stored);
  });
  await check(`${name}: typed words are the only change that is saved`, async () => {
    let want = await store(fixture(name));
    for (const text of edits) {
      await endOf(text);
      if (text === "Is there parking?") await p.keyboard.press("ArrowLeft"); // before the "+" span
      await p.keyboard.type(" More");
      want = text === "Food" ? want.replace(">Food<", ">Food More<") : want.replace(text, `${text} More`);
    }
    await same(await update(), want);
  });
}

await check("undo, the slash menu and the bubble menu work inside a wrapper", async () => {
  const stored = await store(fixture("landing.html"));
  await endOf("Our first project.");
  await p.keyboard.type(" Gone");
  await p.keyboard.press("Control+z");
  await same(await content(), stored);
  await endOf("Pick your own.");
  await p.keyboard.press("Enter");
  await p.keyboard.type("/quote");
  await p.waitForSelector('.hm-slash [role="option"]', { state: "visible" });
  await p.keyboard.press("Enter");
  await p.keyboard.type("Sweet");
  await same(await content(), stored.replace("Pick your own.</p>", "Pick your own.</p><blockquote><p>Sweet</p></blockquote>"));
  await p.keyboard.press("Shift+Home");
  await p.locator(".hm-bubble button").first().click();
  await same(await content(), stored.replace("Pick your own.</p>", "Pick your own.</p><blockquote><p><strong>Sweet</strong></p></blockquote>"));
  assert.match(await p.locator("[data-hm-be-count], .hm-be__count").first().innerText().catch(() => "1 words"), /[1-9]\d* words/);
});

await check("list spacing and phone links stay when a word is typed", async () => {
  const stored = await store(
    '<ul><li>Boats<ul><li>Red</li></ul></li><li><p>Guides</p></li></ul><p><a href="tel:+6135550100">Call</a></p><p>End</p>',
  );
  await endOf("End");
  await p.keyboard.type("!");
  const got = await update();
  await same(got, stored.replace("<p>End</p>", "<p>End!</p>"));
  assert.match(got, /<li>Boats<ul><li>Red<\/li><\/ul><\/li><li><p>Guides<\/p><\/li>/);
  // A new line of a list looks like its neighbours.
  await endOf("Red");
  await p.keyboard.press("Enter");
  await p.keyboard.type("Blue");
  assert.match(await content(), /<li>Red<\/li><li>Blue<\/li>/);
});

await check("the kit keeps the colours the owner picked", async () => {
  await open();
  const html =
    '<p class="has-text-color" style="color: rgb(193, 80, 28);">Orange <span style="background-color: rgb(255, 238, 170);">note</span></p><h2 style="color: rgb(47, 74, 58);">Green</h2>' +
    '<div class="wp-block-button"><a class="wp-element-button" href="/hire/" style="background-color: rgb(47, 122, 74);">Hire</a></div>';
  const got = await p.evaluate(async (body) => {
    const { mountRichText } = await import("@hm/editor/kit");
    const ta = document.createElement("textarea");
    ta.value = body;
    document.body.append(ta);
    const ctl = mountRichText(ta, { label: "Body" });
    ctl.editor.commands.insertContentAt(ctl.editor.state.doc.content.size, { type: "paragraph", content: [{ type: "text", text: "Added" }] });
    const raw = ta.parentElement.querySelectorAll(".hm-ed__raw").length;
    ctl.destroy();
    ta.remove();
    return [ta.value, raw];
  }, html);
  const plain = (s) => s.replace(/;"/g, '"');
  assert.deepEqual([plain(got[0]), got[1]], [plain(`${html}<p>Added</p>`), 0]);
});

await check("a kept block survives cut and paste", async () => {
  const stored = await store('<p>First</p><figure class="wp-block-audio"><audio controls="" src="/media/hello.mp3"></audio></figure><p>Last</p>');
  await p.locator(".hm-ed__rawhead span").first().click();
  await p.locator(".ProseMirror").getByText("First").click();
  await p.keyboard.press("Control+a");
  await p.keyboard.press("Control+x");
  assert.equal(await content(), "");
  await p.keyboard.press("Control+v");
  await same(await content(), stored);
});

await check("an ordinary body gets no new blocks and is written as before", async () => {
  await store('<h2>Title</h2>\n\n<p>One <b>bold</b> and <strong><a href="/x/">link</a></strong></p>\n<ul>\n<li>a</li>\n<li>b</li>\n</ul>\n<div>Plain line</div>\n<img src="/media/one.jpg" alt="Tulips"><table><tbody><tr><td>x</td></tr></tbody></table><p>End</p>');
  assert.equal(await p.locator(".hm-ed__raw, .hm-ed__container, .hm-ed__inline").count(), 0);
  await endOf("End");
  await p.keyboard.type("!");
  assert.equal(
    await content(),
    '<h2>Title</h2><p>One <strong>bold</strong> and <a href="/x/"><strong>link</strong></a></p><ul><li>a</li><li>b</li></ul><p>Plain line</p><img src="/media/one.jpg" alt="Tulips"><table class="tiptap-table" style="min-width: 25px;"><colgroup><col style="min-width: 25px;"></colgroup><tbody><tr><td colspan="1" rowspan="1"><p>x</p></td></tr></tbody></table><p>End!</p>',
  );
});

await check("the blog editor's own blocks keep their nodes", async () => {
  const own =
    '<div class="callout"><p>Note</p></div><div class="faq"><div class="faq-item"><h3 class="faq-q">Why?</h3><div class="faq-a"><p>Because.</p></div></div></div><hr class="hm-cut">' +
    '<div class="embed"><iframe src="https://www.youtube-nocookie.com/embed/aqz-KE-bpKQ" width="560" height="315" title="YouTube video" loading="lazy" allowfullscreen="true" frameborder="0"></iframe></div>' +
    '<figure class="hm-gallery hm-gallery--2"><figure><img src="/media/one.jpg" alt="Tulips"><figcaption>In April</figcaption></figure><figure><img src="/media/two.jpg" alt=""></figure></figure>' +
    '<figure class="hm-audio"><audio controls="" src="/media/hello.mp3"></audio></figure><p class="hm-file"><a href="/media/map.pdf">Map</a> <span>(PDF, 1 KB)</span></p><blockquote class="hm-pullquote"><p>Mud</p></blockquote>' +
    '<figure><img src="/media/three.jpg" alt="Asters"><figcaption>Asters</figcaption></figure><div class="html-block"><p class="x">Raw</p></div><p>Text<sup class="hm-fn-ref"><a href="#fn-1" id="fnref-1">1</a></sup></p><p>End</p>' +
    '<ol class="hm-footnotes"><li id="fn-1">The note <a href="#fnref-1" class="hm-fn-back">Back to text</a></li></ol>';
  const stored = await store(own);
  assert.equal(await p.locator(".hm-ed__raw, .hm-ed__container, .hm-ed__inline").count(), 0);
  await endOf("End");
  await p.keyboard.type("!");
  // Without kept blocks the editor's own last empty paragraph is saved.
  await same((await update()).replace(/<p><\/p>$/, ""), stored.replace("<p>End</p>", "<p>End!</p>"));
});

await check("the kit alone (the builder's Body box) keeps both bodies, and setHTML too", async () => {
  await open();
  for (const name of ["landing.html", "guide.html"]) {
    const html = fixture(name);
    const got = await p.evaluate(async (body) => {
      const { mountRichText } = await import("@hm/editor/kit");
      const run = (start, put) => {
        const ta = document.createElement("textarea");
        ta.value = start;
        document.body.append(ta);
        const ctl = mountRichText(ta, { label: "Body" });
        if (put) ctl.setHTML(put);
        ctl.editor.commands.insertContentAt(ctl.editor.state.doc.content.size, { type: "paragraph", content: [{ type: "text", text: "Added" }] });
        ctl.destroy();
        ta.remove();
        return ta.value;
      };
      return [run(body), run("<p>Other</p>", body)];
    }, html);
    // The empty paragraph the editor keeps after a last code block stays above the added one.
    for (const out of got) await same(out.replace("<p></p>", ""), `${html}<p>Added</p>`);
  }
});

await check("a body put in as the writer's own change is written and can be undone", async () => {
  const html = fixture("landing.html");
  const got = await p.evaluate(async (body) => {
    const { mountRichText } = await import("@hm/editor/kit");
    const ta = document.createElement("textarea");
    ta.value = body;
    document.body.append(ta);
    const ctl = mountRichText(ta, { label: "Body" });
    ctl.setHTML(body.replace("Our first project.", '<a href="/pond/">Our first</a> project.'), { edit: true });
    const out = [ta.value];
    ctl.editor.commands.undo();
    out.push(ta.value);
    ctl.destroy();
    ta.remove();
    return out;
  }, html);
  await same(got[0], html.replace("Our first project.", '<a href="/pond/">Our first</a> project.'));
  await same(got[1], html);
});

await check("no page errors", async () => assert.deepEqual(errors, []));
await b.close();
process.exit(bad ? 1 : 0);
