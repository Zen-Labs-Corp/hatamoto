// The per-property menu model: which sizes it lists, which is checked, which are set, and when Use data shows.
// Run: node --test scripts/admin-qa/unit/builder-propmenu.test.mjs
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
const { menuModel } = await import(new URL("builder/propmenu.js", root));

test("the current device is checked and the sizes read Desktop, Tablet, Phone", () => {
  const items = menuModel({ device: "md", setAt: () => false });
  assert.deepEqual(items.map((i) => [i.bp, i.checked]), [["base", false], ["md", true], ["sm", false]]);
  assert.match(items[0].text, /^Desktop/);
  assert.match(items[1].text, /^Tablet/);
  assert.match(items[2].text, /^Phone/);
});

test("a size with its own value reads set", () => {
  const items = menuModel({ device: "base", setAt: (bp) => bp === "sm" });
  assert.deepEqual(items.map((i) => i.set), [false, false, true]);
  assert.ok(items[2].text.endsWith(" · set"));
  assert.ok(!items[0].text.includes("set"));
});

test("Use data appears only with data: true", () => {
  assert.ok(!menuModel({ device: "base", setAt: () => false }).some((i) => i.kind === "data"));
  const items = menuModel({ device: "base", setAt: () => false, data: true });
  assert.deepEqual(items.at(-1), { kind: "data", text: "Use data…" });
});

test("no setAt and no data gives no items; data alone gives just Use data", () => {
  assert.deepEqual(menuModel({ device: "base" }), []);
  assert.deepEqual(menuModel({ device: "base", data: true }), [{ kind: "data", text: "Use data…" }]);
});
