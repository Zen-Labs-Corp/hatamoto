// The save confirmation of an entry other pages use. Run: node --test scripts/admin-qa/unit/usageconfirm.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";

const { needsConfirm } = await import(new URL("../../../backend/web/admin/js/usageconfirm.js", import.meta.url));

test("a live entry confirms every save", () => {
  assert.equal(needsConfirm({ live: true, status: "published", submitter: "save" }), true);
  assert.equal(needsConfirm({ live: true, status: undefined, submitter: "" }), true);
});

test("an unpublish of a live entry confirms", () => {
  assert.equal(needsConfirm({ live: true, status: "draft", submitter: "" }), true);
});

test("a draft that stays a draft does not", () => {
  assert.equal(needsConfirm({ live: false, status: "draft", submitter: "save" }), false);
  assert.equal(needsConfirm({ live: false, status: undefined, submitter: "" }), false);
});

test("a draft going live confirms", () => {
  assert.equal(needsConfirm({ live: false, status: "published", submitter: "" }), true);
  assert.equal(needsConfirm({ live: false, status: undefined, submitter: "publish" }), true);
});

test("preview never confirms", () => {
  assert.equal(needsConfirm({ live: true, status: "published", submitter: "preview" }), false);
});
