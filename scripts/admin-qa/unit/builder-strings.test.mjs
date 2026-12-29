// The builder's script strings (#792) read through the pack. Run: node --test scripts/admin-qa/unit/builder-strings.test.mjs
import { register } from "node:module";
import { readFileSync } from "node:fs";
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
  "admin.js.bs_saved": "[p] Saved",
  "admin.js.bs_status_saved": "[p] {status} saved",
  "admin.js.bs_saved_at": "[p] at {at}",
  "admin.js.bs_session_ended": "[p] ended",
  "admin.js.bs_field_guard": "[p] guard",
  "admin.js.bs_where": "[p] {name}",
  "admin.js.saving": "[p] Saving",
  "admin.js.bs_restore_title": "[p] {name}",
  "admin.js.bs_keys_insert": "[p] Insert",
  "admin.js.bs_key_undo": "[p] Undo",
  "admin.js.bs_sheet_title": "[p] Shortcuts",
};
let owner = "[data-hm-bs-t]";
globalThis.document = {
  querySelector: (s) => (s.split(",").includes(owner) ? { dataset: { hmT: JSON.stringify(pack) }, ownerDocument: { documentElement: { lang: "en" } } } : null),
};

const sync = await import(new URL("../../../backend/web/admin/js/builder/sync.js", import.meta.url));
const reply = await import(new URL("../../../backend/web/admin/js/builder/savereply.js", import.meta.url));
const selinfo = await import(new URL("../../../backend/web/admin/js/builder/selinfo.js", import.meta.url));
const card = await import(new URL("../../../backend/web/admin/js/builder/sectioncard.js", import.meta.url));

test("the save state line, short line and time read the pack", () => {
  assert.equal(sync.stateLine({ state: "saved" }, {}), "[p] Saved");
  assert.equal(sync.stateLine({ state: "saving" }, {}), "[p] Saving");
  assert.equal(sync.shortLine({ state: "saved" }, "Draft"), "[p] Draft saved");
  assert.equal(sync.savedTime("14:02"), "[p] at 14:02");
});

test("mapSaveReply finds the builder owner and the forms owner", () => {
  assert.equal(reply.mapSaveReply(401, {}).message, "[p] ended");
  owner = "[data-hm-fd-t]";
  assert.equal(reply.mapSaveReply(401, {}).message, "[p] ended");
  owner = "[data-hm-bs-t]";
});

test("the restore title reads the pack", async () => {
  const nr = await import(new URL("../../../backend/web/admin/js/builder/noderestore.js", import.meta.url));
  assert.equal(nr.restoreTitle("", "Heading"), "[p] Heading");
});

test("the field guard and the card tooltip read the pack", () => {
  assert.equal(selinfo.fieldGuard("remove", {}), "[p] guard");
  assert.equal(card.whereText({ name: "Hero" }), "[p] Hero");
});

test("the shortcut sheet groups and descriptions read the pack", async () => {
  const { GROUPS } = await import(new URL("../../../backend/web/admin/js/builder/keys.js", import.meta.url));
  assert.equal(GROUPS[0][0], "[p] Insert");
  assert.equal(GROUPS.at(-1)[1][0][1], "[p] Undo");
});

const FILES = ["sync", "selinfo", "sectioncard", "screen", "banners", "noderestore", "phone", "startpanel", "coachmarks", "savedialog", "keys"];
test("every converted file defines its owner getter with the exact selector", () => {
  for (const f of FILES) {
    const src = readFileSync(new URL(`../../../backend/web/admin/js/builder/${f}.js`, import.meta.url), "utf8");
    assert.ok(src.includes('const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");'), f);
  }
  const keys = readFileSync(new URL("../../../backend/web/admin/js/builder/keys.js", import.meta.url), "utf8");
  assert.ok(keys.includes('const ownerT = () => globalThis.document?.querySelector?.("[data-hm-bs-t],[data-hm-fd-t]");'));
  const sr = readFileSync(new URL("../../../backend/web/admin/js/builder/savereply.js", import.meta.url), "utf8");
  assert.ok(sr.includes('const ownerT = () => globalThis.document?.querySelector?.("[data-hm-bs-t],[data-hm-fd-t]");'));
});
