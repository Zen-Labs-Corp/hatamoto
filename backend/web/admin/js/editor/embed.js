// Embeds, provider-driven. A pasted address is turned into the one iframe address a provider
// from Settings > Embeds allows; anything else is refused, so no arbitrary iframe can be
// authored here. The server is authoritative: its sanitiser keeps an iframe only when the
// src matches an enabled provider (or HATAMOTO_EMBED_HOSTS), so a src it refuses is dropped.
import { playerRegExp, linkRegExp, fillTemplate } from "@hm/editor/longform";
import { tx } from "@hm/shelllogic";

const editorT = () => globalThis.document?.querySelector?.("[data-hm-editor-t]");

const P = (name, link, player) => ({ name, link, player, enabled: true });
// Fallback when the page gave no list (unit tests, other editors). Mirrors the server defaults.
const DEFAULTS = [
  P("YouTube", "https://www.youtube.com/watch?v={id}", "https://www.youtube-nocookie.com/embed/{id}"),
  P("Vimeo", "https://vimeo.com/{id}", "https://player.vimeo.com/video/{id}"),
  P("Spotify", "https://open.spotify.com/{kind}/{id}", "https://open.spotify.com/embed/{kind}/{id}"),
  P("Apple Podcasts", "https://podcasts.apple.com/{country}/podcast/{show}/{id}", "https://embed.podcasts.apple.com/{country}/podcast/{show}/{id}"),
  P("SoundCloud", "https://soundcloud.com/{user}/{track}", "https://w.soundcloud.com/player/?url=https%3A%2F%2Fsoundcloud.com%2F{user}%2F{track}"),
  P("Bluesky", "https://bsky.app/profile/{did}/post/{id}", "https://embed.bsky.app/embed/{did}/app.bsky.feed.post/{id}"),
  P("X", "https://x.com/{user}/status/{id}", "https://platform.twitter.com/embed/Tweet.html?id={id}"),
  P("Datawrapper", "https://datawrapper.dwcdn.net/{id}/", "https://datawrapper.dwcdn.net/{id}/"),
  P("Apple Music", "https://music.apple.com/{country}/album/{name}/{id}", "https://embed.music.apple.com/{country}/album/{name}/{id}"),
  P("Bandcamp album", "https://bandcamp.com/EmbeddedPlayer/album={id}", "https://bandcamp.com/EmbeddedPlayer/album={id}/"),
  P("Bandcamp track", "https://bandcamp.com/EmbeddedPlayer/track={id}", "https://bandcamp.com/EmbeddedPlayer/track={id}/"),
];

let providers = DEFAULTS;

/**
 * Replaces the provider list ({name, link, player, enabled}). Like the server, an empty list means
 * no embeds at all; the defaults apply only when no list is given (null, undefined, not an array).
 */
export function setEmbedProviders(list) {
  providers = Array.isArray(list) ? list : DEFAULTS;
}
export function embedProviders() {
  return providers;
}

const YOUTUBE_ID = /^[A-Za-z0-9_-]{11}$/;
const VIMEO_ID = /^\d{5,12}$/;
const hostOf = (template) => {
  try {
    return new URL(String(template).replace(/\{[a-z]{1,20}\}/g, "x")).hostname;
  } catch {
    return "";
  }
};

/** Today's YouTube and Vimeo forms (youtu.be, shorts, live, m., player urls), unchanged. */
function parseLegacy(u, want) {
  const host = u.hostname.toLowerCase().replace(/^www\./, "");
  const parts = u.pathname.split("/").filter(Boolean);
  let youtube = "";
  let vimeo = "";
  if (host === "youtube.com" || host === "m.youtube.com" || host === "youtube-nocookie.com") {
    if (parts[0] === "watch") youtube = u.searchParams.get("v") ?? "";
    else if (["embed", "shorts", "live", "v"].includes(parts[0])) youtube = parts[1] ?? "";
  } else if (host === "youtu.be") {
    youtube = parts[0] ?? "";
  } else if (host === "vimeo.com") {
    vimeo = /^\d+$/.test(parts[0] ?? "") ? parts[0] : "";
  } else if (host === "player.vimeo.com" && parts[0] === "video") {
    vimeo = parts[1] ?? "";
  }
  if (want("www.youtube-nocookie.com") && YOUTUBE_ID.test(youtube)) {
    return { provider: "youtube", id: youtube, src: `https://www.youtube-nocookie.com/embed/${youtube}`, title: "YouTube video" };
  }
  if (want("player.vimeo.com") && VIMEO_ID.test(vimeo)) {
    return { provider: "vimeo", id: vimeo, src: `https://player.vimeo.com/video/${vimeo}`, title: "Vimeo video" };
  }
  return null;
}

/**
 * {provider, id, src, title} or null. By default only enabled providers count (the insert
 * path); { any: true } also accepts disabled ones, so an existing embed survives opening.
 */
export function parseEmbedURL(input, { any = false } = {}) {
  const raw = String(input ?? "").trim();
  if (/[\s"'<>]/.test(raw)) return null;
  let u;
  try {
    u = new URL(raw);
  } catch {
    return null;
  }
  if (u.protocol !== "https:" && u.protocol !== "http:") return null;
  if (u.username || u.password) return null;
  const usable = providers.filter((p) => any || p.enabled);
  const legacy = parseLegacy(u, (playerHost) => usable.some((p) => hostOf(p.player) === playerHost));
  if (legacy) return legacy;
  for (const p of usable) {
    const title = `${p.name} embed`;
    const player = new RegExp(playerRegExp(p.player).source + "[^\\s\"'<>]*$");
    if (u.protocol === "https:" && u.hostname === hostOf(p.player) && player.test(raw)) {
      return { provider: p.name, id: u.pathname.split("/").filter(Boolean).pop() ?? "", src: raw, title };
    }
    const m = linkRegExp(p.link).exec(raw);
    if (!m) continue;
    const src = fillTemplate(p.player, m.groups);
    if (src && new URL(src).protocol === "https:" && new URL(src).hostname === hostOf(p.player)) {
      return { provider: p.name, id: m.groups?.id ?? "", src, title };
    }
  }
  return null;
}

/**
 * A link that fills a {did} slot with a handle (bsky.app/profile/alice.example/post/...):
 * the embed service accepts only the account's did:plc: address, so it would show an error frame.
 */
function handleForDid(input) {
  const raw = String(input ?? "").trim();
  return providers.some((p) => {
    if (!p.enabled || !/\{did\}/.test(p.link)) return false;
    const did = linkRegExp(p.link).exec(raw)?.groups?.did;
    return did !== undefined && !did.startsWith("did:");
  });
}

/** Validator for askRow: {ok, value} or {ok:false, error}. */
export function validateEmbedURL(input) {
  if (handleForDid(input)) {
    return { ok: false, error: tx(editorT(), "admin.js.ed_embed_handle", "This link names the account by handle, and the embed needs its did:plc: address. Put the did:plc: address in the link where the handle is.") };
  }
  const e = parseEmbedURL(input);
  return e ? { ok: true, value: e.src } : { ok: false, error: tx(editorT(), "admin.js.ed_embed_unknown", "Use the address of a post, video or chart from a provider in {page}.", { page: "Settings > Embeds" }) };
}
