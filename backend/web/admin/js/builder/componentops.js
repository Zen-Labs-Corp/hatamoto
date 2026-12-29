// Component helpers (pure, no DOM, no fetch): the names the wire format uses for component props and per-use values,
// and the ops the editor builds from them. Lazy: loaded with reuse.js. Run: node --test scripts/admin-qa/unit/builder-components.test.mjs
import { locate, siblings } from "@hm/builder/store";
import { refNode } from "@hm/builder/reuseops";
import { makeKindNames } from "@hm/builder/kindnames";
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");
export const PROPS = "props"; // ref p key: {key: string | boolean}; absent = default; removing it resets
export const DOC_PROPS = "props"; // block doc defs [{key, type, label}] (no stored default); GET/make replies add `default`
export const PROP_TYPES = ["text", "link", "image", "toggle"];
export const TOGGLE_FIELD = "hidden"; // a toggle binds only p.hidden, on = shown
export const MAX_PROPS = 32;
export const LABEL_MAX = 80;
export const BIND_TYPE = { text: "text", url: "link", image: "image" }; // element prop `bind` class -> prop type
const PREFIX = "prop.";
export const bindOf = (key) => PREFIX + key;
export const keyOf = (src) => (typeof src === "string" && src.startsWith(PREFIX) ? src.slice(PREFIX.length) : null);
export const keyOk = (k) => /^[a-z][a-z0-9_]{0,31}$/.test(k);
export const detachURL = (urls, id) => `${urls.blocks}/${encodeURIComponent(id)}/detach`;
/** {key: default} from a reply's props ([{key, type, label, default}]). */
export const defaultsOf = (items) => Object.fromEntries((items ?? []).map((p) => [p.key, p.default]));


const ENTITIES = { "&amp;": "&", "&lt;": "<", "&gt;": ">", "&quot;": '"', "&#39;": "'", "&nbsp;": " " };
const stripTags = (html) => String(html ?? "").replace(/<[^>]*>/g, "").replace(/&(?:amp|lt|gt|quot|#39|nbsp);/g, (m) => ENTITIES[m]);
const hasSlot = (n) => n.t === "slot" || (n.c ?? []).some(hasSlot);
const words = (key) => key.replace(/_/g, " ").replace(/^./, (c) => c.toUpperCase());

/** The text a node holds for a field: p[field], or for "text" the html with tags stripped. */
const textOf = (p, field) => {
  const v = p?.[field];
  if (typeof v === "string" && v !== "") return v;
  return field === "text" ? stripTags(p?.html) : "";
};

/**
 * [{node, path, field, type, key, label, sample}]: values in the subtree at nodeId that can become props. kinds = boot.kinds.
 * A field qualifies when its element prop has `bind` text|url|image and holds a value (a text field may hold only p.html), or it is
 * TOGGLE_FIELD on an element that declares a boolean `hidden`. Fields already bound are skipped. path = child index path from the
 * subtree root. At most MAX_PROPS candidates.
 */
export function propCandidates(doc, nodeId, kinds) {
  const root = locate(doc, nodeId);
  if (!root) return [];
  const out = [];
  const used = new Map();
  const kindName = makeKindNames(kinds);
  const keyFor = (field) => {
    const n = (used.get(field) ?? 0) + 1;
    used.set(field, n);
    return n === 1 ? field : `${field}_${n}`;
  };
  const walk = (n, path) => {
    const def = (kinds ?? []).find((k) => k.kind === n.t);
    for (const prop of def?.props ?? []) {
      if (out.length >= MAX_PROPS || n.b?.[prop.key]) continue;
      const type = BIND_TYPE[prop.bind];
      let sample;
      if (type) {
        sample = textOf(n.p, prop.key);
        if (sample === "") continue;
      } else if (prop.key === TOGGLE_FIELD && prop.type === "boolean") sample = n.p?.[TOGGLE_FIELD] === true ? tx(bsT(), "admin.js.bs_cp_hidden", "Hidden") : tx(bsT(), "admin.js.bs_cp_shown", "Shown");
      else continue;
      const key = keyFor(type ? prop.key : "show");
      out.push({ node: n.id, path, field: prop.key, type: type ?? "toggle", key, label: (type ? words(key) : tx(bsT(), "admin.js.bs_cp_show", "Show: {name}", { name: kindName(n.t) })).slice(0, LABEL_MAX), sample: type ? sample.slice(0, 60) : sample });
    }
    (n.c ?? []).forEach((c, i) => walk(c, [...path, i]));
  };
  walk(root.node, []);
  return out;
}

// Kinds whose content is not a bindable prop: siblings count as similar only when they are identical.
const OPAQUE = new Set(["code", "html", "richtext", "form", "menu", "loop"]);
const hasOpaque = (n) => OPAQUE.has(n.t) || (n.c ?? []).some(hasOpaque);

/** The node without ids and without the picked fields (a text pick also drops p.html): equal strings mean equal but for the picks. */
function fingerprint(n, picks, path = []) {
  const drop = new Set();
  for (const pick of picks) {
    if (pick.path.length !== path.length || !pick.path.every((v, i) => v === path[i])) continue;
    drop.add(pick.field);
    if (pick.field === "text") drop.add("html");
  }
  const p = Object.fromEntries(Object.entries(n.p ?? {}).filter(([k]) => !drop.has(k)));
  return JSON.stringify([n.t, p, n.s ?? null, n.b ?? null, (n.c ?? []).map((c, i) => fingerprint(c, picks, [...path, i]))]);
}

/**
 * ids of the siblings of nodeId that differ from it only in the picked fields (same t, p, s, b and children, recursively).
 * With no picks that means identical. Elements holding code, html, rich text, forms, menus or loops are similar only when identical.
 */
export function similarNodes(doc, nodeId, picks = []) {
  const loc = locate(doc, nodeId);
  if (!loc || loc.node.t === "ref" || hasSlot(loc.node)) return [];
  const use = hasOpaque(loc.node) ? [] : picks;
  const want = fingerprint(loc.node, use);
  return siblings(doc, loc.parentId)
    .filter((n) => n.id !== nodeId && n.t !== "ref" && !hasSlot(n) && fingerprint(n, use) === want)
    .map((n) => n.id);
}

/** {key: value} a node of the same shape holds at the picks' paths: strings for text/link/image, boolean `p.hidden !== true` for toggles. */
export function valuesAt(node, picks) {
  const out = {};
  for (const pick of picks) {
    let n = node;
    for (const i of pick.path) n = n?.c?.[i];
    if (!n) continue;
    out[pick.key] = pick.type === "toggle" ? n.p?.[pick.field] !== true : textOf(n.p, pick.field);
  }
  return out;
}

/** Ops that replace each similar node in place by a use of blockId holding its own values where they differ from defaults (from the server). */
export function replaceSimilarOps(doc, ids, blockId, picks, defaults) {
  const ops = [];
  for (const id of ids) {
    const loc = locate(doc, id);
    if (!loc) continue;
    const use = refNode(blockId);
    const diff = Object.entries(valuesAt(loc.node, picks)).filter(([k, v]) => v !== defaults?.[k]);
    if (diff.length) use.p[PROPS] = Object.fromEntries(diff);
    ops.push({ op: "remove", id }, { op: "insert", parent: loc.parentId, index: loc.index, node: use });
  }
  return ops;
}

/** The setProp op for one per-use value: a value equal to def removes the key; an empty map writes null. */
export function setValueOps(ref, key, value, def) {
  const cur = { ...ref?.p?.[PROPS] };
  if (value === def) delete cur[key];
  else cur[key] = value;
  return [{ op: "setProp", id: ref.id, key: PROPS, value: Object.keys(cur).length ? cur : null }];
}

export const hasOverrides = (ref) => !!ref?.p?.[PROPS] && Object.keys(ref.p[PROPS]).length > 0;
export const resetOps = (refId) => [{ op: "setProp", id: refId, key: PROPS, value: null }];
/** The make request's props: [{key, type, label, node, field}] for the chosen picks. */
export const requestProps = (picks) => picks.map(({ key, type, label, node, field }) => ({ key, type, label: (label || key).slice(0, LABEL_MAX), node, field }));
