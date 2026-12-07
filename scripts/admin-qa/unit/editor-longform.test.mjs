// Pure long-form markup helpers (longform.js has no imports, so no resolver is needed).
// Run: node --test scripts/admin-qa/unit/editor-longform.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";

const root = new URL("../../../backend/web/admin/js/editor/", import.meta.url);
const L = await import(new URL("longform.js", root));

const SPOTIFY_PLAYER = "https://open.spotify.com/embed/{kind}/{id}";
const YOUTUBE_LINK = "https://www.youtube.com/watch?v={id}";
const SOUNDCLOUD_PLAYER = "https://w.soundcloud.com/player/?url=https%3A%2F%2Fsoundcloud.com%2F{user}%2F{track}";

test("numberNotes renumbers after the first of two is removed", () => {
  assert.deepEqual(L.numberNotes(["first", "second"]), [{ n: 1, note: "first" }, { n: 2, note: "second" }]);
  assert.deepEqual(L.numberNotes(["second"]), [{ n: 1, note: "second" }]);
});

test("clampColumns stays within 2..4", () => {
  assert.equal(L.clampColumns(1), 2);
  assert.equal(L.clampColumns(9), 4);
  assert.equal(L.clampColumns("x"), 3);
  assert.equal(L.clampColumns(4), 4);
});

test("humanSize mirrors the Go helper", () => {
  assert.equal(L.humanSize(0), "0 bytes");
  assert.equal(L.humanSize(1023), "1023 bytes");
  assert.equal(L.humanSize(1024), "1 KB");
  assert.equal(L.humanSize(1536), "2 KB");
  assert.equal(L.humanSize(2560), "2 KB");
  assert.equal(L.humanSize(2516582), "2.4 MB");
});

test("fileKind and fileMeta always give TYPE, SIZE", () => {
  assert.equal(L.fileKind("application/pdf", "report.pdf"), "PDF");
  assert.equal(L.fileKind("audio/mpeg", "x.mp3"), "MP3");
  assert.equal(L.fileKind("", "noext"), "FILE");
  assert.equal(L.fileMeta("application/pdf", "report.pdf", 2516582), "PDF, 2.4 MB");
  assert.equal(L.fileMeta("", "noext", 10), "FILE, 10 bytes");
});

test("specs carry the canonical attributes", () => {
  assert.deepEqual(L.audioSpec("/media/a.mp3"), ["figure", { class: "hm-audio" }, ["audio", { controls: "", src: "/media/a.mp3" }]]);
  assert.deepEqual(L.footnoteRefSpec(2), ["sup", { class: "hm-fn-ref" }, ["a", { href: "#fn-2", id: "fnref-2" }, "2"]]);
  assert.equal(L.gallerySpec(9, [])[1].class, "hm-gallery hm-gallery--4");
  const g = L.gallerySpec(3, [{ src: "/a.jpg", alt: "A", caption: "Cap" }, { src: "/b.jpg" }]);
  assert.equal(g[2].length, 4);
  assert.equal(g[3].length, 3);
  assert.deepEqual(L.fileSpec("/f.pdf", "Report", "PDF, 2.4 MB").slice(2), [["a", { href: "/f.pdf" }, "Report"], " ", ["span", {}, "(PDF, 2.4 MB)"]]);
});

test("playerRegExp is a host-exact prefix match", () => {
  const re = L.playerRegExp(SPOTIFY_PLAYER);
  assert.ok(re.test("https://open.spotify.com/embed/track/abc"));
  assert.ok(!re.test("https://open.spotify.com.evil.example/embed/x"));
  assert.ok(!re.test("http://open.spotify.com/embed/track/abc"));
});

test("linkRegExp captures placeholders", () => {
  const m = L.linkRegExp(YOUTUBE_LINK).exec("https://youtube.com/watch?v=dQw4w9WgXcQ&t=3");
  assert.equal(m.groups.id, "dQw4w9WgXcQ");
  assert.equal(L.linkRegExp(YOUTUBE_LINK).exec("https://evil.example/watch?v=x"), null);
});

test("fillTemplate encodes and refuses dot segments", () => {
  assert.equal(
    L.fillTemplate(SOUNDCLOUD_PLAYER, { user: "a b", track: "t/1" }),
    "https://w.soundcloud.com/player/?url=https%3A%2F%2Fsoundcloud.com%2Fa%20b%2Ft%2F1",
  );
  assert.equal(L.fillTemplate(SPOTIFY_PLAYER, { kind: "..", id: "x" }), null);
  assert.equal(L.fillTemplate(SPOTIFY_PLAYER, { kind: "track" }), null);
});
