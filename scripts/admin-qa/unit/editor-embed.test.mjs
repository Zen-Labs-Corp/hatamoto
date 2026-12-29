// Provider-driven embed parsing. Resolver hook maps @hm/editor/longform to the real file.
// Run: node --test scripts/admin-qa/unit/editor-embed.test.mjs
import { register } from "node:module";
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

const root = new URL("../../../backend/web/admin/js/editor/", import.meta.url);
register(
  "data:text/javascript," +
    encodeURIComponent(`export async function resolve(s, c, next) {
      if (s === "@hm/editor/longform") return { url: ${JSON.stringify(new URL("longform.js", root).href)}, shortCircuit: true };
      if (s === "@hm/shelllogic") return { url: ${JSON.stringify(new URL("../shelllogic.js", root).href)}, shortCircuit: true };
      return next(s, c);
    }`),
);
const E = await import(new URL("embed.js", root));
const src = (url, opts) => E.parseEmbedURL(url, opts)?.src ?? null;

beforeEach(() => E.setEmbedProviders(null));

test("YouTube forms give the nocookie player, as before", () => {
  const want = "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ";
  assert.equal(src("https://www.youtube.com/watch?v=dQw4w9WgXcQ"), want);
  assert.equal(src("https://youtu.be/dQw4w9WgXcQ"), want);
  assert.equal(src("https://www.youtube.com/shorts/dQw4w9WgXcQ"), want);
  assert.equal(E.parseEmbedURL("https://youtu.be/dQw4w9WgXcQ").title, "YouTube video");
});

test("Vimeo", () => {
  assert.equal(src("https://vimeo.com/123456789"), "https://player.vimeo.com/video/123456789");
  assert.equal(E.parseEmbedURL("https://vimeo.com/123456789").title, "Vimeo video");
});

test("provider links become player addresses", () => {
  assert.equal(src("https://open.spotify.com/track/abc123?si=x"), "https://open.spotify.com/embed/track/abc123");
  assert.equal(src("https://x.com/someone/status/12345"), "https://platform.twitter.com/embed/Tweet.html?id=12345");
  assert.equal(src("https://datawrapper.dwcdn.net/AbCdE/"), "https://datawrapper.dwcdn.net/AbCdE/");
  assert.equal(src("https://soundcloud.com/artist/track-one"), "https://w.soundcloud.com/player/?url=https%3A%2F%2Fsoundcloud.com%2Fartist%2Ftrack-one");
  assert.equal(src("https://bsky.app/profile/someone.bsky.social/post/3kabc"), "https://embed.bsky.app/embed/someone.bsky.social/app.bsky.feed.post/3kabc");
  assert.equal(src("https://music.apple.com/us/album/some-album/1708308989?i=1708309000"), "https://embed.music.apple.com/us/album/some-album/1708308989");
  assert.equal(src("https://bandcamp.com/EmbeddedPlayer/track=456"), "https://bandcamp.com/EmbeddedPlayer/track=456/");
});

test("player addresses round trip", () => {
  for (const s of [
    "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
    "https://player.vimeo.com/video/123456789",
    "https://open.spotify.com/embed/track/abc123",
    "https://embed.podcasts.apple.com/us/podcast/show/id1",
    "https://platform.twitter.com/embed/Tweet.html?id=12345",
    "https://embed.music.apple.com/us/album/some-album/1708308989",
    "https://bandcamp.com/EmbeddedPlayer/album=123/size=large/bgcol=ffffff/linkcol=0687f5/tracklist=false/artwork=small/transparent=true/",
  ]) assert.equal(src(s), s);
});

test("other hosts and schemes are refused", () => {
  assert.equal(src("https://evil.example/embed/x"), null);
  assert.equal(src("https://open.spotify.com.evil.example/track/x"), null);
  assert.equal(src("javascript:alert(1)"), null);
  assert.equal(src("https://open.spotify.com/embed/track/abc\" onload=\"x"), null);
  assert.equal(E.validateEmbedURL("nope").ok, false);
  assert.equal(E.validateEmbedURL("https://x.com/a/status/1").ok, true);
  const handle = E.validateEmbedURL("https://bsky.app/profile/alice.example/post/3kabc");
  assert.equal(handle.ok, false);
  assert.match(handle.error, /did:plc:/);
  const did = E.validateEmbedURL("https://bsky.app/profile/did:plc:abc123/post/3kabc");
  assert.equal(did.ok, true);
  assert.equal(did.value, "https://embed.bsky.app/embed/did%3Aplc%3Aabc123/app.bsky.feed.post/3kabc");
});

test("a disabled provider refuses insert but keeps an existing embed", () => {
  E.setEmbedProviders(E.embedProviders().map((p) => (p.name === "Spotify" ? { ...p, enabled: false } : p)));
  assert.equal(src("https://open.spotify.com/track/abc123"), null);
  assert.equal(src("https://open.spotify.com/embed/track/abc123"), null);
  assert.equal(src("https://open.spotify.com/embed/track/abc123", { any: true }), "https://open.spotify.com/embed/track/abc123");
});

test("a custom list replaces the defaults", () => {
  E.setEmbedProviders([{ name: "Charts", link: "https://charts.example/{id}", player: "https://charts.example/embed/{id}", enabled: true }]);
  assert.equal(src("https://charts.example/abc"), "https://charts.example/embed/abc");
  assert.equal(src("https://vimeo.com/123456789"), null);
});

test("an empty list means no embeds, like the server; only a missing list gives the defaults", () => {
  E.setEmbedProviders([]);
  assert.equal(E.embedProviders().length, 0);
  assert.equal(src("https://vimeo.com/123456789"), null);
  assert.equal(src("https://vimeo.com/123456789", { any: true }), null);
  for (const none of [null, undefined, "x"]) {
    E.setEmbedProviders(none);
    assert.ok(E.embedProviders().length > 0);
    assert.equal(src("https://vimeo.com/123456789"), "https://player.vimeo.com/video/123456789");
  }
});
