// The fact embed node and its keephtml rule. Tiptap and the @hm import map are stubbed.
// Run: node --test scripts/admin-qa/unit/editor-facts.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";

const stub = "data:text/javascript,export const Node={create:(c)=>c}; export const Extension={create:(c)=>c}; export const Plugin=class{}; export const PluginKey=class{};";
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s.startsWith("@tiptap/")) return { url: ${JSON.stringify(stub)}, shortCircuit: true };
      return next(s, c);
    }`),
);
const root = new URL("../../../backend/web/admin/js/editor/", import.meta.url);
const { FactEmbed, chipLabel } = await import(new URL("facts.js", root));

const el = (attrs) => ({ getAttribute: (k) => attrs[k] ?? null });
const attrs = FactEmbed.addAttributes();

test("a span with the two data attributes parses to node attrs", () => {
  assert.deepEqual(FactEmbed.parseHTML(), [{ tag: "span[data-fact-entry]", priority: 60 }]);
  const e = el({ "data-fact-entry": "0b1c2d3e-0000-4000-8000-000000000001", "data-fact-field": "price.amount" });
  assert.equal(attrs.entry.parseHTML(e), "0b1c2d3e-0000-4000-8000-000000000001");
  assert.equal(attrs.field.parseHTML(e), "price.amount");
  assert.equal(attrs.entry.parseHTML(el({})), "");
});

test("renderHTML is an empty span with both attributes and never the preview", () => {
  const a = { entry: "e1", field: "f.g", preview: "€12" };
  const HTMLAttributes = { ...attrs.entry.renderHTML(a), ...attrs.field.renderHTML(a) };
  assert.equal(attrs.preview.rendered, false);
  assert.deepEqual(FactEmbed.renderHTML({ HTMLAttributes }), ["span", { class: "hm-fact", "data-fact-entry": "e1", "data-fact-field": "f.g" }]);
});

test("the chip shows the preview, else the field path", () => {
  assert.equal(chipLabel({ preview: "€12", field: "f" }), "€12");
  assert.equal(chipLabel({ preview: "", field: "f" }), "f");
});

// keephtml.js needs the real Tiptap and ProseMirror, which the unit harness does not install, so
// the rule is checked in the source: without it an attribute-only empty span becomes a raw atom.
test("keephtml.js leaves a fact span to the factEmbed node", async () => {
  const { readFile } = await import("node:fs/promises");
  const src = await readFile(new URL("keephtml.js", root), "utf8");
  assert.match(src, /tag === "span" && ctx\.schema\.nodes\.factEmbed && el\.matches\("span\[data-fact-entry\]"\)\) continue;/);
});
