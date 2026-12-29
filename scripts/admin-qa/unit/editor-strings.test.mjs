// Pack text for the editor scripts: the hidden [data-hm-editor-t] element carries it in
// data-hm-t, and an id it does not list falls back to the English text.
// Run: node --test scripts/admin-qa/unit/editor-strings.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";

const js = new URL("../../../backend/web/admin/js/", import.meta.url);
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s === "@hm/shelllogic") return { url: ${JSON.stringify(new URL("shelllogic.js", js).href)}, shortCircuit: true };
      return next(s, c);
    }`),
);

globalThis.document = {
  querySelector: (s) =>
    s === "[data-hm-editor-t]" ? { dataset: { hmT: JSON.stringify({ "admin.js.ed_link_empty": "[p] Enter an address." }) } } : null,
};
const { validateLinkURL } = await import(new URL("editor/links.js", js));

test("link validation reads the pack text, else English", () => {
  assert.equal(validateLinkURL("").error, "[p] Enter an address.");
  assert.equal(validateLinkURL("a b").error, "The address cannot contain spaces.");
});
