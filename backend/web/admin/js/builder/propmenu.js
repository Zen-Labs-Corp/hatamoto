// The per-property menu of an inspector row: the sizes the property applies to (Desktop, Tablet, Phone) and, for a bindable prop, Use data.
// A lazy chunk: it imports only the DOM helper and the breakpoint names.
// Run: node --test scripts/admin-qa/unit/builder-propmenu.test.mjs
import { h } from "@hm/builder/dom";
import { BP_NAME, BREAKPOINT_MAX, BPS } from "@hm/builder/bp";
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

let seq = 0;
const scope = { base: BP_NAME.base, md: `${BP_NAME.md} (≤${BREAKPOINT_MAX.md}px)`, sm: `${BP_NAME.sm} (≤${BREAKPOINT_MAX.sm}px)` };

/** The items, DOM-free (unit-tested): one device item per size when setAt is given, then a data item when data is true. */
export function menuModel({ device, setAt = null, data = false }) {
  const items = (setAt ? BPS : []).map((bp) => ({ kind: "device", bp, text: setAt(bp) ? tx(bsT(), "admin.js.bs_pm_scope_set", "{scope} · set", { scope: scope[bp] }) : scope[bp], checked: bp === device, set: !!setAt(bp) }));
  return data ? [...items, { kind: "data", text: tx(bsT(), "admin.js.bs_pm_use_data", "Use data…") }] : items;
}

/** propMenu({name, device, setAt?, onDevice?, onData?}) -> {button, menu} | null. The button carries data-set when Tablet or Phone has its own value. */
export function propMenu({ name, device, setAt = null, onDevice = null, onData = null }) {
  if (!onDevice && !onData) return null;
  const items = menuModel({ device, setAt: onDevice ? setAt ?? (() => false) : null, data: !!onData });
  const id = `hm-bs-pm${++seq}`;
  const rows = [];
  const run = (fn) => () => {
    menu.hidePopover?.();
    fn();
  };
  const devices = items.filter((i) => i.kind === "device");
  if (devices.length) rows.push(h("div", { class: "hm-bs-pm__cap", role: "presentation", text: tx(bsT(), "admin.js.bs_pm_applies", "Applies to") }));
  const deviceRows = devices.map((i) => h("button", { type: "button", class: "hm-menu__item", role: "menuitemradio", "aria-checked": String(i.checked), text: i.text, onclick: run(() => onDevice(i.bp)) }));
  rows.push(...deviceRows);
  const data = items.find((i) => i.kind === "data");
  if (data) {
    if (devices.length) rows.push(h("div", { role: "separator" }));
    rows.push(h("div", { class: "hm-bs-pm__cap", role: "presentation", text: tx(bsT(), "admin.js.bs_pm_data", "Data") }), h("button", { type: "button", class: "hm-menu__item", role: "menuitem", text: data.text, onclick: run(onData) }));
  }
  const menu = h("div", { class: "hm-menu", id, popover: "auto", role: "menu", "aria-label": tx(bsT(), "admin.js.bs_pm_aria", "{name}: sizes and data", { name }) }, ...rows);
  const button = h("button", { type: "button", class: "hm-bs-pm", "aria-label": tx(bsT(), "admin.js.bs_pm_aria", "{name}: sizes and data", { name }), "aria-haspopup": "menu", "aria-expanded": "false", popovertarget: id, title: tx(bsT(), "admin.js.bs_pm_title", "Sizes and data") });
  const icon = document.querySelector("template[data-hm-bs-ico]")?.content?.querySelector('[data-ico="monitor"]')?.cloneNode(true);
  if (icon) button.append(icon);
  // Edits repaint the inspector in place: the "set" marks are read again when the menu opens.
  const paint = () => {
    menuModel({ device, setAt }).forEach((i, n) => {
      deviceRows[n].textContent = i.text;
      deviceRows[n].setAttribute("aria-checked", String(i.checked));
    });
    if (setAt && (setAt("md") || setAt("sm"))) button.setAttribute("data-set", "");
    else button.removeAttribute("data-set");
  };
  if (setAt) paint();
  menu.addEventListener("beforetoggle", (e) => setAt && e.newState === "open" && deviceRows.length && paint());
  menu.addEventListener("toggle", (e) => button.setAttribute("aria-expanded", String(e.newState === "open")));
  return { button, menu };
}
