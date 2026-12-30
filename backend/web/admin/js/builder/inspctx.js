// The Style tab's one context line: a breakpoint pill, a State dropdown and a short note on what the values set here
// override. Pure text helpers plus the small DOM builder. A lazy chunk (style.js mounts it).
// Run: node --test scripts/admin-qa/unit/builder-inspctx.test.mjs

import { h, chip } from "@hm/builder/dom";
import { BP_NAME, BREAKPOINT_MAX } from "@hm/builder/bp";
import { takesParentHover } from "@hm/builder/store";
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

/** The State choices: [id, name]; "" is Normal. Parent hover needs a parent that is neither a reference nor a component. */
export const STATE_CHOICES = [
  ["", tx(bsT(), "admin.js.bs_cx_normal", "Normal")],
  ["hover", tx(bsT(), "admin.js.bs_cx_hover", "Hover")],
  ["focus", tx(bsT(), "admin.js.bs_cx_focus", "Focus")],
  ["active", tx(bsT(), "admin.js.bs_cx_pressed", "Pressed")],
  ["parent-hover", tx(bsT(), "admin.js.bs_cx_parent_hover", "Parent hover")],
];
export const stateChoices = (parent) => STATE_CHOICES.filter(([id]) => id !== "parent-hover" || takesParentHover(parent));

const stateName = (id) => STATE_CHOICES.find(([s]) => s === id)?.[1] ?? id;

/** What the values set at this breakpoint (and state) do, in one short sentence (a State only swaps the lead, so the line stays one line). */
export function overrideNote(device, state = "") {
  const s = state ? stateName(state) : "";
  if (device === "md") return s ? tx(bsT(), "admin.js.bs_cx_note_md_state", "{state} state only; overrides Desktop on screens ≤{px}px.", { state: s, px: BREAKPOINT_MAX.md }) : tx(bsT(), "admin.js.bs_cx_note_md", "Values set here override Desktop on screens ≤{px}px.", { px: BREAKPOINT_MAX.md });
  if (device === "sm") return s ? tx(bsT(), "admin.js.bs_cx_note_sm_state", "{state} state only; overrides Tablet on screens ≤{px}px.", { state: s, px: BREAKPOINT_MAX.sm }) : tx(bsT(), "admin.js.bs_cx_note_sm", "Values set here override Tablet on screens ≤{px}px.", { px: BREAKPOINT_MAX.sm });
  return s ? tx(bsT(), "admin.js.bs_cx_note_base_state", "{state} state only, on every screen size.", { state: s }) : tx(bsT(), "admin.js.bs_cx_note_base", "Applies to every screen size unless Tablet or Phone override it.");
}

let seq = 0;

/** div.hm-bs-ctx: breakpoint badge (the admin's badge clone; data-device colours it, no device icon template exists on the page), State select (data-hm-bs-ctx-state, aria-label from the pack), note. onState(id) runs on change. */
export function contextLine({ device, state = "", choices = STATE_CHOICES, onState }) {
  const note = h("p", { class: "hm-bs-ctx__note", id: `hm-bs-ctx-note-${++seq}`, text: overrideNote(device, state) });
  const select = h("select", { class: "hm-field__control hm-bs-ctl hm-bs-ctx__state", "data-hm-bs-ctx-state": "", "aria-label": tx(bsT(), "admin.js.bs_cx_state", "State"), "aria-describedby": note.getAttribute("id") }, ...choices.map(([id, name]) => h("option", { value: id, text: name })));
  select.value = state;
  select.addEventListener("change", () => onState?.(select.value));
  return h("div", { class: "hm-bs-ctx" }, chip(BP_NAME[device] ?? BP_NAME.base, { class: "hm-bs-ctx__bp", "data-device": device }), select, note);
}
