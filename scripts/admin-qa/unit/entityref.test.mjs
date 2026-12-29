// Pure helpers of the entity reference picker.
// Run: node --test scripts/admin-qa/unit/entityref.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";

register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s === "@hm/shelllogic") return { url: ${JSON.stringify(new URL("../../../backend/web/admin/js/shelllogic.js", import.meta.url).href)}, shortCircuit: true };
      return next(s, c);
    }`),
);
const { addRef, removeRef, parseIds } = await import("../../../backend/web/admin/js/entityref.js");

test("parseIds trims, drops empties", () => {
  assert.deepEqual(parseIds(" a, b ,, c ,"), ["a", "b", "c"]);
  assert.deepEqual(parseIds(""), []);
  assert.deepEqual(parseIds(undefined), []);
});

test("addRef dedupes in a multiple field", () => {
  assert.deepEqual(addRef(["a"], "b", true), ["a", "b"]);
  assert.deepEqual(addRef(["a", "b"], "a", true), ["a", "b"]);
});

test("addRef replaces in a single field", () => {
  assert.deepEqual(addRef(["a"], "b", false), ["b"]);
});

test("removeRef drops one id and does not mutate", () => {
  const ids = ["a", "b", "c"];
  assert.deepEqual(removeRef(ids, "b"), ["a", "c"]);
  assert.deepEqual(ids, ["a", "b", "c"]);
  assert.deepEqual(removeRef(ids, "z"), ["a", "b", "c"]);
});
