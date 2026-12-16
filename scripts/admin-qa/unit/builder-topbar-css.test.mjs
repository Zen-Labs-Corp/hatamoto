// Source guards for the builder top bar's media queries (a layout bug here only shows at one exact width).
// Run: node --test scripts/admin-qa/unit/builder-topbar-css.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const css = readFileSync(new URL("../../../backend/web/admin/css/pages/builder.css", import.meta.url), "utf8");

test("the grid bar and the phone bar never match at the same width (640px belongs to the phone)", () => {
  assert.match(css, /@media \(max-width: 40rem\) \{/);
  assert.doesNotMatch(css, /@media \(min-width: 40rem\)/, "an inclusive min-width overlaps the phone rules at exactly 640px");
  assert.match(css, /@media not all and \(max-width: 40rem\) \{[^\n]*\n\s*\.hm-editor-bar:has\(\[data-hm-bs-title\]\) \{ display: grid;/);
});

test("forced colors keep the Update dot and the hint's resize glyph (both are backgrounds)", () => {
  const i = css.indexOf("@media (forced-colors: active) { /* a background");
  assert.ok(i > 0, "no forced-colors block for the dot");
  const block = css.slice(i, css.indexOf("\n}\n", i));
  assert.match(block, /\[data-hm-bs-dirty\]::after \{ forced-color-adjust: none; background: ButtonText;/);
  const base = css.indexOf("\n.hm-bs-hint__bar {");
  const glyph = css.indexOf("@media (forced-colors: active)", base);
  assert.ok(base > 0 && glyph > base, "the glyph's forced-colors rule must come after its base rule (same specificity: the later one wins)");
  assert.match(css.slice(glyph, css.indexOf("\n}\n", glyph)), /\.hm-bs-hint__bar \{ forced-color-adjust: none; background: CanvasText;/);
  assert.doesNotMatch(css, /so it also works in forced colours/);
});

test("the right group of the two-column grid bar is never narrower than its content (an equal 1fr column overflowed at laptop widths)", () => {
  assert.match(css, /grid-template-columns: minmax\(0, 1fr\) minmax\(max-content, auto\);/);
});

test("the page title is plain at rest and boxed on hover and focus, scoped to the builder hook", () => {
  assert.match(css, /\.hm-editor-bar \[data-hm-bs-title\] \{ border-color: transparent; background: transparent;/);
  assert.match(css, /\[data-hm-bs-title\]:hover \{ border-color: var\(--border-field\)/);
  assert.match(css, /\[data-hm-bs-title\]:focus-visible \{[^}]*outline: var\(--focus-ring\)/);
  assert.match(css, /forced-colors: active\) \{ \.hm-editor-bar \[data-hm-bs-title\] \{ border-color: ButtonBorder/);
});

test("the hint bar is a zero-height sticky anchor with the box above it, the glyph in the padding guide colour, and blocks keep a 56px minimum", () => {
  assert.match(css, /\.hm-bs-hint \{ position: sticky; inset-block-end: var\(--space-4\);[^}]*block-size: 0;/);
  assert.match(css, /\.hm-bs-hint__box \{ position: absolute; inset-block-end: 0;[^}]*border: 1px solid var\(--border\)/);
  assert.match(css, /\.hm-bs-hint__bar \{[^}]*background: var\(--color-guide-pad\)/);
  assert.match(css, /\.hm-bs-pal__blk \{ min-block-size: 56px;/);
  assert.match(css, /\.hm-bs-pal__card--dark \.hm-bs-thumb \{ background: var\(--color-inverse-bg\)/);
});
