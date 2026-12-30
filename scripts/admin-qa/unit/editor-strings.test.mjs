// Pack text for the editor scripts: the hidden [data-hm-editor-t] element carries it in
// data-hm-t, and an id it does not list falls back to the English text.
// Run: node --test scripts/admin-qa/unit/editor-strings.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";

const js = new URL("../../../backend/web/admin/js/", import.meta.url);
const stub = "data:text/javascript,export default {}; export const Extension={create:()=>({})}; export const PluginKey=class{}; export const TextSelection={};";
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s.startsWith("@tiptap/")) return { url: ${JSON.stringify(stub)}, shortCircuit: true };
      if (s === "@hm/editor/slash") return { url: ${JSON.stringify(new URL("editor/slash.js", js).href)}, shortCircuit: true };
      if (s === "@hm/shelllogic") return { url: ${JSON.stringify(new URL("shelllogic.js", js).href)}, shortCircuit: true };
      if (s === "@hm/editor/longform") return { url: ${JSON.stringify(new URL("editor/longform.js", js).href)}, shortCircuit: true };
      return next(s, c);
    }`),
);

globalThis.document = {
  querySelector: (s) =>
    s === "[data-hm-editor-t]" ? { dataset: { hmT: JSON.stringify({ "admin.js.ed_link_empty": "[p] Enter an address.", "admin.js.ed_bold": "[p] Bold", "admin.js.ed_cmd_text": "[p] Zorp", "admin.js.ed_group_basic": "[p] Basic", "admin.js.cv_move_up": "[p] Up", "admin.js.ed_embed_unknown": "[p] Unknown" }) } } : null,
};
const { BUBBLE_ITEMS } = await import(new URL("editor/bubble.js", js));
const { SLASH_COMMANDS, filterCommands, groupTitle } = await import(new URL("editor/slash.js", js));
const { validateLinkURL } = await import(new URL("editor/links.js", js));
const { validateEmbedURL } = await import(new URL("editor/embed.js", js));
const { toolbarModel } = await import(new URL("canvas/chromemodel.js", js));
const { fieldName } = await import(new URL("editor/mount.js", js));

test("link validation reads the pack text, else English", () => {
  assert.equal(validateLinkURL("").error, "[p] Enter an address.");
  assert.equal(validateLinkURL("a b").error, "The address cannot contain spaces.");
});

test("the selection bubble reads the pack title, else English", () => {
  assert.equal(BUBBLE_ITEMS[0].title, "[p] Bold");
  assert.equal(BUBBLE_ITEMS[1].title, "Italic");
});

test("the slash menu reads pack labels and groups, and searches the translated label", () => {
  assert.equal(SLASH_COMMANDS[0].label, "[p] Zorp");
  assert.equal(groupTitle("basic"), "[p] Basic");
  assert.equal(groupTitle("media"), "Media and blocks");
  assert.equal(filterCommands("[p] zo")[0].id, "text");
});

test("the canvas toolbar reads pack aria names, else English", () => {
  const { buttons } = toolbarModel({ kind: "x", name: "n", parentId: "p", canUp: true });
  assert.equal(buttons.find((b) => b.act === "moveup").aria, "[p] Up");
  assert.equal(buttons.find((b) => b.act === "movedown").aria, "Move down");
});

test("the embed address errors read the pack text, else English", () => {
  assert.equal(validateEmbedURL("https://nope.example/x").error, "[p] Unknown");
  assert.match(validateEmbedURL("https://bsky.app/profile/alice.example/post/3kabc").error ?? "", /handle|Unknown/);
});

test("the field name drops the required marker in any language", () => {
  const label = (marker) => ({
    querySelector: (s) => (s === ".hm-field__req" ? marker : null),
    childNodes: [{ textContent: "Body" }, { textContent: " " }, marker],
  });
  assert.equal(fieldName(label({ textContent: "([p] Required)" })), "Body");
  assert.equal(fieldName(label({ textContent: "(Required)" })), "Body");
  assert.equal(fieldName({ querySelector: () => null, textContent: " Title " }), "Title");
  assert.equal(fieldName(undefined), "");
});
