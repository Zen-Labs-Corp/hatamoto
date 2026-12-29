// One dismissible hint bar (a lazy chunk): how to select, type, resize spacing, insert and step to the parent. It shows
// until it is dismissed or the person makes a first insert, then never again; kept per user in localStorage (blocked
// storage just means the bar shows each visit). A non-modal note: it never takes the focus.
// Run: node --test scripts/admin-qa/unit/builder-coachmarks.test.mjs
import { h } from "@hm/builder/dom";
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

const KEY = "hm-builder-hints:";
const LEGACY = ["select", "add"]; // the two earlier hints: both dismissed counts as the bar dismissed

const read = (storage, user) => {
  try {
    return JSON.parse(storage.getItem(KEY + user) ?? "{}") ?? {};
  } catch {
    return {};
  }
};

export function shouldShow(storage, user) {
  const flags = read(storage, user);
  return !(flags.bar || LEGACY.every((n) => flags[n]));
}

function mark(storage, user, names) {
  try {
    storage.setItem(KEY + user, JSON.stringify({ ...read(storage, user), ...Object.fromEntries(names.map((n) => [n, 1])) }));
  } catch {
    // shows again next visit
  }
}

export const dismiss = (storage, user) => mark(storage, user, ["bar"]);

/** The bar, for good: the person inserted something before the hints had loaded. */
export const dismissAll = (storage, user) => mark(storage, user, ["bar", ...LEGACY]);

const kbd = (text) => h("kbd", { class: "hm-bs-key", text });
/** Pack text with {bar}/{key} slots as h() children: the same child sequence as the English markup. */
const slots = (s, map) => s.split(/(\{(?:bar|key)\})/).filter(Boolean).map((p) => map[p.slice(1, -1)] ?? p);
const ITEMS = [
  () => h("span", { text: tx(bsT(), "admin.js.bs_hint_select", "Click to select") }),
  () => h("span", { text: tx(bsT(), "admin.js.bs_hint_type", "Double-click text to type") }),
  () => h("span", {}, ...slots(tx(bsT(), "admin.js.bs_hint_spacing", "Drag {bar} to resize spacing, {key} snaps to 8"), { bar: h("span", { class: "hm-bs-hint__bar", "aria-hidden": "true" }), key: kbd("Shift") })),
  () => h("span", {}, ...slots(tx(bsT(), "admin.js.bs_hint_insert", "{key} insert"), { key: kbd("/") })),
  () => h("span", {}, ...slots(tx(bsT(), "admin.js.bs_hint_parent", "{key} parent"), { key: kbd("Esc") })),
];

/** The server-rendered icon-only x button <template data-hm-bs-actx>; a plain button when the template is absent. */
function dismissButton(onclick) {
  const e = document.querySelector?.("template[data-hm-bs-actx]")?.content.firstElementChild?.cloneNode(true) ?? h("button", { type: "button", text: "x", "aria-label": tx(bsT(), "admin.js.bs_dismiss_hints", "Dismiss hints") });
  e.addEventListener("click", onclick);
  return e;
}

/**
 * mountCoachmarks({canvasEl, user, empty, storage}) -> {done}
 * One note on the canvas (not on an empty page, where the start panel leads). done() dismisses it for good (the first insert).
 */
export function mountCoachmarks({ canvasEl, user = "", empty = false, storage = globalThis.localStorage }) {
  if (empty || !shouldShow(storage, user)) return { done() {} };
  const box = h("div", { class: "hm-bs-hint__box" }, ...ITEMS.map((f) => f()));
  const note = h("div", { class: "hm-bs-hint", role: "note" }, box);
  const close = () => (dismiss(storage, user), note.remove());
  box.append(dismissButton(close));
  canvasEl?.append(note); // the last child of the scroller: the sticky anchor sits after the page
  return { done: close };
}
