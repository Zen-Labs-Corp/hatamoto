// Breakpoint names and the pure style helpers the first-paint shell needs (navigator, screen,
// inspector). The Style tab body itself is a lazy chunk (builder/style).
// Names are getters: this file is first paint, so text is read when used, never at import.

import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

/** The device's name through the pack (moved from navigator.js; BP_NAME reads it). */
export const deviceName = (bp) => (bp === "md" ? tx(bsT(), "admin.js.bs_ck_tablet", "Tablet") : bp === "sm" ? tx(bsT(), "admin.js.bs_ck_phone", "Phone") : tx(bsT(), "admin.js.bs_ck_desktop", "Desktop"));
// Getters: bp.js is first paint, so names are read through tx when used, never at import.
export const BP_NAME = { get base() { return deviceName("base"); }, get md() { return deviceName("md"); }, get sm() { return deviceName("sm"); } };
// Mirrors breakpointMaxWidth in internal/builder/style.go (a Go test pins it).
export const BREAKPOINT_MAX = { md: 1024, sm: 640 };
/** "Tablet ≤1024": the device name with its max width. */
const widthLabel = (bp) => tx(bsT(), "admin.js.bs_bp_device_max", "{device} ≤{px}", { device: deviceName(bp), px: BREAKPOINT_MAX[bp] });
export const DEVICE_LABEL = { get base() { return deviceName("base"); }, get md() { return widthLabel("md"); }, get sm() { return widthLabel("sm"); } };
export const BPS = ["base", "md", "sm"];
const STATE_NAME = {
  get hover() { return tx(bsT(), "admin.js.bs_cx_hover", "Hover"); },
  get focus() { return tx(bsT(), "admin.js.bs_cx_focus", "Focus"); },
  get active() { return tx(bsT(), "admin.js.bs_cx_pressed", "Pressed"); },
  get "parent-hover"() { return tx(bsT(), "admin.js.bs_cx_parent_hover", "Parent hover"); },
};
/** "Tablet" for md, "Hover, Tablet" for md:hover. */
export const atLabel = (at) => {
  const [b, st] = at.split(":");
  return st ? tx(bsT(), "admin.js.bs_bp_at", "{state}, {device}", { state: STATE_NAME[st], device: BP_NAME[b] }) : BP_NAME[b];
};
const WIDER = { base: [], md: ["base"], sm: ["md", "base"] };

// Getters (first paint). style.js adds the v2 names with Object.assign: those keys must never repeat a key here (a getter-only key cannot be assigned).
export const NAMES = {
  get dir() { return tx(bsT(), "admin.js.bs_sn_dir", "Direction"); },
  get ai() { return tx(bsT(), "admin.js.bs_sn_ai", "Align items"); },
  get jc() { return tx(bsT(), "admin.js.bs_sn_jc", "Justify"); },
  get wrap() { return tx(bsT(), "admin.js.bs_sn_wrap", "Wrap"); },
  get cols() { return tx(bsT(), "admin.js.bs_sn_cols", "Columns"); },
  get rows() { return tx(bsT(), "admin.js.bs_sn_rows", "Rows"); },
  get gap() { return tx(bsT(), "admin.js.bs_sn_gap", "Gap"); },
  get span() { return tx(bsT(), "admin.js.bs_sn_span", "Column span"); },
  get as() { return tx(bsT(), "admin.js.bs_sn_as", "Align self"); },
  get pt() { return tx(bsT(), "admin.js.bs_sn_pt", "Padding top"); },
  get pb() { return tx(bsT(), "admin.js.bs_sn_pb", "Padding bottom"); },
  get pl() { return tx(bsT(), "admin.js.bs_sn_pl", "Padding left"); },
  get pr() { return tx(bsT(), "admin.js.bs_sn_pr", "Padding right"); },
  get mt() { return tx(bsT(), "admin.js.bs_sn_mt", "Margin top"); },
  get mb() { return tx(bsT(), "admin.js.bs_sn_mb", "Margin bottom"); },
  get maxw() { return tx(bsT(), "admin.js.bs_sn_maxw", "Max width"); },
  get w() { return tx(bsT(), "admin.js.bs_sn_w", "Width"); },
  get minh() { return tx(bsT(), "admin.js.bs_sn_minh", "Min height"); },
  get bg() { return tx(bsT(), "admin.js.bs_sn_bg", "Background"); },
  get color() { return tx(bsT(), "admin.js.bs_sn_color", "Text colour"); },
  get radius() { return tx(bsT(), "admin.js.bs_sn_radius", "Corners"); },
  get fs() { return tx(bsT(), "admin.js.bs_sn_fs", "Font size"); },
  get ta() { return tx(bsT(), "admin.js.bs_sn_ta", "Text align"); },
  get hide() { return tx(bsT(), "admin.js.bs_sn_hide", "Hide on"); },
};

/** The value set at exactly bp, or null. */
export const ownValue = (node, bp, key) => node.s?.[bp]?.[key] ?? null;

/** The nearest wider breakpoint's value for key: {value, bp} or null. */
export function inheritedValue(node, bp, key) {
  for (const b of WIDER[bp] ?? []) {
    const v = node.s?.[b]?.[key];
    if (v !== undefined && v !== null) return { value: v, bp: b };
  }
  return null;
}

/**
 * Whether node is not shown at bp. Walks desktop-first: within one width hide wins, else
 * display re-shows (or "none" hides); a width with neither keeps what the wider one gave.
 */
export function hiddenAt(node, bp) {
  let hidden = false;
  for (const b of BPS.slice(0, BPS.indexOf(bp) + 1)) {
    const s = node.s?.[b];
    if (s?.hide) hidden = true;
    else if (s?.display) hidden = s.display === "none";
  }
  return hidden;
}

/**
 * The display value node has when shown at bp: the nearest wider display the author set (not none), else
 * the kind's own (kindDisplay, from the server's kinds table; a container follows its layout prop).
 */
export function natural(node, bp, kindDisplay) {
  for (const b of WIDER[bp] ?? []) {
    const d = node.s?.[b]?.display;
    if (d && d !== "none") return d;
  }
  if (node.t === "container") return node.p?.layout === "grid" ? "grid" : "flex";
  return kindDisplay ?? (node.t === "button" ? "inline-block" : "block");
}
