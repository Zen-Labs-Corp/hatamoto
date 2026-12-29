// How the plugin page bridge reads core's answer: JSON passes through, anything else is a readable error.
// Run: node --test scripts/admin-qa/unit/pluginframe-answer.test.mjs
import { register } from "node:module";
import { test } from "node:test";
import assert from "node:assert/strict";

register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s === "@hm/shelllogic") return { url: ${JSON.stringify(new URL("../../../backend/web/admin/js/shelllogic.js", import.meta.url).href)}, shortCircuit: true };
      if (s.startsWith("@hm/")) return { url: "data:text/javascript,export default {};", shortCircuit: true };
      return next(s, c);
    }`),
);
const { bridgeAnswer } = await import("../../../backend/web/admin/js/pluginframe.js");

const messages = {
  signedOut: "You are signed out of the admin. Reload the page to sign in again.",
  expired: "Your admin session ended or this page is out of date. Reload the page and try again.",
  failed: "The admin could not answer (HTTP 502). Reload the page and try again.",
};
const html = "<!doctype html><title>Request blocked</title>";
const json = "application/json; charset=utf-8";
const answer = (o) => bridgeAnswer({ status: 200, contentType: json, text: "{}", redirected: false, ...o }, messages);

test("a JSON answer passes through unchanged", () => {
  assert.deepEqual(answer({ text: '{"status":200,"content_type":"text/plain","body":"hi"}' }), { status: 200, content_type: "text/plain", body: "hi" });
});

test("a JSON 403 from the bridge is still the plugin's answer", () => {
  const body = { ok: false, error: { code: "permission_denied", message: "no" } };
  assert.deepEqual(answer({ status: 403, text: JSON.stringify(body) }), body);
});

test("an HTML 403 is a readable error, not a parse failure", () => {
  assert.throws(() => answer({ status: 403, contentType: "text/html; charset=utf-8", text: html }), (e) => {
    assert.match(e.message, /session ended or this page is out of date/);
    assert.doesNotMatch(e.message, /Unexpected token|doctype|Request blocked/);
    return true;
  });
});

test("an HTML page after a redirect says the admin is signed out", () => {
  assert.throws(() => answer({ contentType: "text/html", text: html, redirected: true }), /signed out of the admin/);
});

test("any other non-JSON answer names the status only", () => {
  assert.throws(() => answer({ status: 502, contentType: "text/html", text: html }), (e) => {
    assert.match(e.message, /could not answer/);
    assert.doesNotMatch(e.message, /doctype|Request blocked/);
    return true;
  });
});

test("a JSON content type with a broken body falls to the status message", () => {
  assert.throws(() => answer({ status: 500, text: "<html>" }), /could not answer/);
});

test("the messages are the caller's, so a translation reaches the page", () => {
  const m = { signedOut: "a", expired: "b", failed: "c" };
  assert.throws(() => bridgeAnswer({ status: 403, contentType: "text/html", text: html, redirected: false }, m), /^Error: b$/);
});
