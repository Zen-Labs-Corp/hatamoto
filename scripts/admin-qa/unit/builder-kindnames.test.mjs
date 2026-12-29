// The one label map: boot labels win, fixes cover compound kinds, the rest is title-cased.
// Run: node --test scripts/admin-qa/unit/builder-kindnames.test.mjs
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

const { makeKindNames, refName, SEP } = await import(new URL("../../../backend/web/admin/js/builder/kindnames.js", import.meta.url));

test("boot label wins over the fallback", () => {
  const name = makeKindNames([{ kind: "richtext", label: "Rich text block" }, { kind: "heading" }]);
  assert.equal(name("richtext"), "Rich text block");
  assert.equal(name("heading"), "Heading");
});

test("compound kinds and unknown kinds read plainly", () => {
  const name = makeKindNames();
  assert.equal(name("accorditem"), "Accordion item");
  assert.equal(name("tabpanel"), "Tab panel");
  assert.equal(name("spacer"), "Spacer");
});

test("ref names and separator", () => {
  assert.equal(refName("Footer"), "Component: Footer");
  assert.equal(makeKindNames([])("component"), "Theme section");
  assert.equal(makeKindNames([])("ref"), "Component");
  assert.equal(SEP, " · ");
});
