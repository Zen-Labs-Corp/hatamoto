// Which kinds show the inspector's Content group: decided from the kind, never from the DOM after a lazy mount.
// Run: node --test scripts/admin-qa/unit/builder-inspcontent.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";

const root = new URL("../../../backend/web/admin/js/", import.meta.url).href;
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s.startsWith("@hm/")) return { url: ${JSON.stringify(root)} + s.slice(4) + ".js", shortCircuit: true };
      return next(s, c);
    }`),
);

globalThis.document = { createElement: () => ({}) };
const { hasContent } = await import(new URL("builder/inspcontent.js", root));

const kind = (...keys) => ({ props: keys.map((key) => ({ key, type: "string" })) });

test("a heading has a Content group (its text and level)", () => {
  assert.equal(hasContent({ t: "heading" }, kind("text", "level", "tag")), true);
});

test("a button and an image have a Content group", () => {
  assert.equal(hasContent({ t: "button" }, kind("text", "href")), true);
  assert.equal(hasContent({ t: "image" }, kind("src", "alt")), true);
});

test("a theme section and a reusable block have one before their form or panel has loaded", () => {
  assert.equal(hasContent({ t: "component", p: { type: "intro" } }, kind("type", "content")), true);
  assert.equal(hasContent({ t: "ref" }, undefined), true);
});

test("an items kind has one even with no plain prop", () => {
  assert.equal(hasContent({ t: "tabs" }, kind()), true);
});

test("a kind whose props all live under Advanced or are not plain controls has none", () => {
  assert.equal(hasContent({ t: "divider" }, kind("hidden", "tag")), false);
  assert.equal(hasContent({ t: "spacer" }, undefined), false);
});

test("the inspector hides the Content chapter by kind, not by querying the mounted DOM", async () => {
  const { readFile } = await import("node:fs/promises");
  const src = await readFile(new URL("builder/inspector.js", root), "utf8");
  assert.match(src, /c\.hasContent\(node\)/);
  assert.doesNotMatch(src, /contentSlot\.querySelector/);
});
