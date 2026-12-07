// The editor's markup builders must produce the Go fixtures byte for byte: the same strings the
// server sanitiser keeps (entity/testdata/longform/*.html). A small serialiser stands in for
// ProseMirror's DOMSerializer and innerHTML: text escapes & < > and U+00A0, attributes & and ".
// Run: node --test scripts/admin-qa/unit/editor-longform-fixtures.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const root = new URL("../../../backend/web/admin/js/editor/", import.meta.url);
const L = await import(new URL("longform.js", root));
const fixture = (name) => readFileSync(new URL(`../../../backend/internal/entity/testdata/longform/${name}.html`, import.meta.url), "utf8").trim();

const VOID = new Set(["img", "br", "hr"]);
const text = (s) => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/\u00a0/g, "&nbsp;");
const attr = (s) => String(s).replace(/&/g, "&amp;").replace(/"/g, "&quot;");
function html(spec) {
  if (typeof spec === "string") return text(spec);
  const [tag, attrs, ...kids] = spec;
  const a = Object.entries(attrs).map(([k, v]) => ` ${k}="${attr(v)}"`).join("");
  return VOID.has(tag) ? `<${tag}${a}>` : `<${tag}${a}>${kids.map(html).join("")}</${tag}>`;
}

test("footnotes", () => {
  const p = ["p", {}, "Margins came from 61 roasters.", L.footnoteRefSpec(1), " Smaller batches won.", L.footnoteRefSpec(2)];
  assert.equal(html(p) + html(L.footnotesSpec(["Survey method: an online form.", "Batches under 20 kg."])), fixture("footnotes"));
});

test("pull quote", () => {
  assert.equal(html(["blockquote", { class: L.CLASSES.pullquote }, ["p", {}, "Smaller batches won."]]), fixture("pullquote"));
});

test("gallery", () => {
  const images = [
    { src: "/media/a.jpg", alt: "Roastery floor", caption: "The roastery floor" },
    { src: "/media/b.jpg", alt: "Green beans", caption: "Green beans" },
    { src: "/media/c.jpg", alt: "", caption: "" },
  ];
  assert.equal(html(L.gallerySpec(3, images)), fixture("gallery"));
});

test("audio", () => {
  assert.equal(html(L.audioSpec("/media/episode.mp3")), fixture("audio"));
});

test("file", () => {
  const meta = L.fileMeta("application/pdf", "report.pdf", 2516582);
  assert.equal(html(L.fileSpec("/media/report.pdf", "Margins report 2027", meta)), fixture("file"));
});
