// The forms designer's script strings under a pack. Run: node --test scripts/admin-qa/unit/forms-strings.test.mjs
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

const pack = {
  "admin.js.fd_hint_text": "[p] Hint",
  "admin.js.fd_type_text": "[p] Short",
  "admin.js.fd_check_email": "[p] Email",
  "admin.js.fd_rule_filled": "[p] {name} filled",
};
globalThis.document = {
  querySelector: (s) => (s === "[data-hm-fd-t]" ? { dataset: { hmT: JSON.stringify(pack) }, ownerDocument: { documentElement: { lang: "en" } } } : null),
};

const { TYPES, typeLabel } = await import(new URL("forms/types.js", root));
const { newField } = await import(new URL("forms/ops.js", root));
const { formCheck } = await import(new URL("forms/check.js", root));
const { ruleNote } = await import(new URL("forms/canvas.js", root));
const { paletteItems } = await import(new URL("forms/palette.js", root));

test("a module-level array, call-time functions and the English content defaults", () => {
  assert.equal(TYPES.text.hint, "[p] Hint");
  assert.equal(typeLabel("text"), "[p] Short");
  assert.equal(typeLabel("nope"), undefined);
  assert.equal(TYPES.text.label, "Short text");
  assert.equal(newField("text", []).label, "Short text");
  assert.equal(formCheck({ fields: [], settings: {} })[0].label, "[p] Email");
  assert.equal(paletteItems([{ type: "text" }])[0].name, "[p] Short");
  assert.equal(ruleNote({ logic: { field_id: "a", op: "filled" } }, [{ id: "a", label: "Email" }]), "[p] Email filled");
  assert.equal(ruleNote({ logic: { field_id: "a", op: "empty" } }, [{ id: "a", label: "Email" }]), "Shows when Email is empty");
});
