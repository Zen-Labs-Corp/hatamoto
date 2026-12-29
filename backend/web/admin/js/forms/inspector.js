// The designer's inspector. Nothing selected: the Form check and the shortcut list. A field
// selected: its type (switchable within its family) and the section bodies, a lazy chunk loaded
// with a literal import() the first time a field is selected. No draw while a text control in the
// panel has focus (own typing never rebuilds the input being typed in); other inputs are synced.
import { h } from "@hm/builder/dom";
import { tx } from "@hm/shelllogic";
import { lazy } from "@hm/builder/lazy";
import { TYPES, compatible, typeLabel } from "@hm/forms/types";
import { withType } from "@hm/forms/ops";
import { formCheck } from "@hm/forms/check";
import { KEYS, keyCap } from "@hm/forms/shortcuts";
import { icon } from "@hm/forms/palette";

const fdT = () => globalThis.document?.querySelector?.("[data-hm-fd-t]");

const sectionsChunk = lazy(() => import("@hm/forms/inspsections"));

export function mountInspector(root, { getDoc, getSelected, commit, getErrors = () => ({}), announce = () => {} }) {
  let gen = 0; // a later draw makes an earlier, slower section load drop its result
  let shown = null;

  const isTyping = () => {
    const a = document.activeElement;
    return !!a && root.contains(a) && (a.tagName === "TEXTAREA" || (a.tagName === "INPUT" && a.type !== "checkbox" && a.type !== "radio"));
  };

  function idle(doc) {
    const check = formCheck(doc);
    const item = (c) =>
      h("li", { class: "hm-fd-check", "data-ok": String(c.ok) }, h("span", { class: "hm-fd-check__ico", "aria-hidden": "true" }, icon(c.ok ? "check" : "alert-circle")), h("span", { class: "hm-visually-hidden", text: `${c.ok ? tx(fdT(), "admin.js.fd_check_done", "Done:") : tx(fdT(), "admin.js.fd_check_todo", "To do:")} ` }), h("span", { text: c.ok ? c.label : c.hint }));
    const row = ([combos, what]) => h("tr", {}, h("td", {}, ...combos.map((c) => h("kbd", { text: keyCap(c) }))), h("td", { text: what }));
    return [
      h("div", { class: "hm-fd-empty-note" }, h("span", { class: "hm-fd-empty-note__ico", "aria-hidden": "true" }, icon("file-text")), h("b", { text: tx(fdT(), "admin.js.fd_nothing_selected", "Nothing selected") }), h("p", { class: "hm-muted", text: tx(fdT(), "admin.js.fd_nothing_selected_hint", "Click a field on the form to edit it, or drag a new one in from Add a field.") })),
      h("section", { class: "hm-fd-section", "aria-label": tx(fdT(), "admin.js.fd_form_check", "Form check") }, h("h3", { class: "hm-fd-group", text: tx(fdT(), "admin.js.fd_form_check", "Form check") }), h("ul", { class: "hm-fd-checks" }, ...check.map(item))),
      h("section", { class: "hm-fd-section", "aria-label": tx(fdT(), "admin.js.fd_shortcuts", "Shortcuts") }, h("h3", { class: "hm-fd-group", text: tx(fdT(), "admin.js.fd_shortcuts", "Shortcuts") }), h("table", { class: "hm-fd-keys" }, h("tbody", {}, ...KEYS.map(row)))),
    ];
  }

  function header(f) {
    const types = compatible(f.type);
    const sw = h("select", { class: "hm-field__control", "aria-label": tx(fdT(), "admin.js.fd_field_type", "Field type"), disabled: types.length < 2 }, ...types.map((t) => h("option", { value: t, text: typeLabel(t) })));
    sw.value = f.type;
    sw.addEventListener("change", () => commit([{ op: "replaceField", id: f.id, field: withType(f, sw.value) }], { label: "Change type" }));
    return h("div", { class: "hm-fd-type" }, h("span", { class: "hm-fd-tile__ico", "aria-hidden": "true" }, icon(TYPES[f.type]?.icon ?? "pen")), sw);
  }

  function draw() {
    const doc = getDoc();
    const f = doc.fields.find((x) => x.id === getSelected());
    if (f && f.id === shown && isTyping()) {
      for (const el of root.querySelectorAll("[data-fd-key]")) if (el !== document.activeElement) el.value = f[el.dataset.fdKey] ?? "";
      return;
    }
    const mine = ++gen;
    // A rebuild of the same field keeps keyboard focus on the same control (by its position).
    const ctl = () => [...root.querySelectorAll("input, select, textarea, button")];
    const at = f && f.id === shown && root.contains(document.activeElement) ? ctl().indexOf(document.activeElement) : -1;
    shown = f?.id ?? null;
    if (!f) return root.replaceChildren(...idle(doc));
    const slot = h("div", {});
    const busy = setTimeout(() => !slot.firstChild && slot.append(h("p", { class: "hm-muted", role: "status", text: tx(fdT(), "admin.js.fd_loading", "Loading…") })), 150);
    root.replaceChildren(header(f), slot);
    sectionsChunk()
      .then((m) => {
        clearTimeout(busy);
        if (mine === gen) {
          slot.replaceChildren(...m.createSections({ field: f, fields: doc.fields, commit, errors: getErrors() ?? {}, announce }));
          if (at >= 0) ctl()[at]?.focus();
        }
      })
      .catch(() => {
        clearTimeout(busy);
        if (mine === gen) slot.replaceChildren(h("p", { class: "hm-muted", role: "alert", text: tx(fdT(), "admin.js.fd_settings_failed", "The settings could not be loaded. Reload the page to try again.") }));
      });
  }

  return {
    draw,
    focus: () => root.querySelector("input, select, textarea")?.focus(),
  };
}
