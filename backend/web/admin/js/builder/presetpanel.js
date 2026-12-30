// The class logic behind the inspector header (a lazy chunk): the header menu's "Apply class..." and
// "Save as class..." reveal a small editor under the header; the drift note ("Differs from class", reset,
// detach) sits under the Design tab's context line and only exists while a class is set. Every edit is one
// batch from designops.js. The stored key stays `preset`; "class" is the word people see.
import { h, actButton, warnNote } from "@hm/builder/dom";
import { NAMES, atLabel } from "@hm/builder/bp";
import { drift } from "@hm/builder/design";
import { applyOps, resetOps, detachOps, savePresetOps, presetBodyFrom } from "@hm/builder/designops";
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");
/** English lowercases a property name inside a sentence; a pack's name keeps its own case (the owner exists only under a pack). */
const lowerEn = (s) => (bsT()?.dataset?.hmT ? s : s.toLowerCase());

const styleName = (k) => NAMES[k] ?? k.charAt(0).toUpperCase() + k.slice(1);

/** The class select's options: None, every preset, and the one the node names when it no longer exists. */
export function presetOptions(presets, current) {
  const out = [["", tx(bsT(), "admin.js.bs_pp_none", "None")], ...presets.map((p) => [p.name, p.label || p.name])];
  if (current && !presets.some((p) => p.name === current)) out.push([current, tx(bsT(), "admin.js.bs_pp_removed_name", "{name} (removed)", { name: current })]);
  return out;
}

/** The drift list rows: [{bp, key, text}] for each own value that differs from the preset. */
export const driftRows = (d) => d.overrides.map(({ bp, key, own, preset, at }) => {
  const args = { prop: styleName(key), at: atLabel(bp), own, preset };
  return { bp, key, text: at && at !== bp ? tx(bsT(), "admin.js.bs_pp_drift_on", "{prop} ({at}): {own}, class has {preset} on {from}", { ...args, from: atLabel(at) }) : tx(bsT(), "admin.js.bs_pp_drift", "{prop} ({at}): {own}, class has {preset}", args) };
});

/**
 * presetPanel(...) -> {el, note, paint, actions: {apply(), save()}, label}
 * el: the class editor (select, save form), hidden until apply()/save() reveals it; note: the drift note host (empty without a class);
 * paint: repaints the note after a style edit; label: the class name for the header chip ("" without a class).
 * Commits are one batch each and redraw the panel, then put focus back.
 */
export function presetPanel(node, current, { api, commit, draw, root, id, ready = () => Promise.resolve() }) {
  const design = api.design;
  const act = (ops, focus, name) => {
    if (!ops.length || !commit(ops, { label: name })) return false;
    draw();
    // The redrawn panel fills its Preset section once the lazy chunks are in: focus the named control then, else the header menu or the tab (a hidden control cannot take focus), never <body>.
    const shown = (el) => el && !el.closest("[hidden]");
    ready().then(() => [`[data-focus="${focus}"]`, ".hm-bs-more", '[role="tab"][tabindex="0"]'].map((q) => root.querySelector(q)).find(shown)?.focus());
    return true;
  };
  const select = h("select", { id, class: "hm-field__control", "data-focus": "select", "aria-describedby": `${id}-d` });
  for (const [v, text] of presetOptions(design.presets, node.p?.preset)) select.append(h("option", { value: v, text }));
  select.value = node.p?.preset ?? "";
  select.addEventListener("change", () => act(applyOps(current(), select.value), "select", tx(bsT(), "admin.js.bs_pp_hl_apply", "Apply class")));
  const info = h("div", { id: `${id}-d`, class: "hm-bs-drift" });
  const note = h("div", { class: "hm-bs-classnote" });
  const btn = (text, focus, run, aria) => actButton(text, { "data-focus": focus, ...(aria ? { "aria-label": aria } : {}), onclick: run });
  function paint() {
    const n = current();
    if (!n) return;
    if (!n.p?.preset) return note.replaceChildren();
    const d = drift(n, design.presets, api.styleTable(), { tokens: design.tokens });
    const preset = design.presets.find((p) => p.name === n.p?.preset);
    const kids = [];
    if (d.state === "missing") {
      kids.push(h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_pp_removed_note", "This class was removed, so its styles no longer apply.") }), btn(tx(bsT(), "admin.js.bs_pp_detach", "Detach"), "detach", () => act(detachOps(n, null), "select", tx(bsT(), "admin.js.bs_pp_hl_detach", "Detach class"))));
    } else if (preset) {
      if (d.overrides.length) {
        kids.push(warnNote(tx(bsT(), "admin.js.bs_pp_differs", "Differs from class:")));
        kids.push(
          h(
            "ul",
            { class: "hm-bs-driftlist" },
            ...driftRows(d).map((r) => h("li", {}, r.text, " ", btn(tx(bsT(), "admin.js.bs_pp_reset", "Reset"), `reset-${r.bp}-${r.key}`, () => act(resetOps(current(), preset).filter((o) => o.key === r.key), "select", tx(bsT(), "admin.js.bs_pp_hl_reset", "Reset to class")), tx(bsT(), "admin.js.bs_pp_reset_aria", "Reset {prop} to the class on all screen sizes", { prop: lowerEn(styleName(r.key)) })))),
          ),
        );
        kids.push(btn(tx(bsT(), "admin.js.bs_pp_reset_class", "Reset to class"), "resetall", () => act(resetOps(n, preset), "select", tx(bsT(), "admin.js.bs_pp_hl_reset", "Reset to class"))));
      }
      kids.push(btn(tx(bsT(), "admin.js.bs_pp_detach_custom", "Detach to custom"), "detach", () => act(detachOps(n, preset), "select", tx(bsT(), "admin.js.bs_pp_hl_detach", "Detach class"))));
    }
    if (design.tokens && d.literals.length) kids.push(h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_pp_custom_values", "Custom values: {names}.", { names: [...new Set(d.literals.map((l) => styleName(l.key)))].join(", ") }) }));
    info.replaceChildren(...kids);
    note.replaceChildren(info);
  }
  paint();
  const row = h("div", { class: "hm-bs-classrow" }, h("label", { class: "hm-field__label", for: id, text: tx(bsT(), "admin.js.bs_pp_class", "Class") }), select);
  const applyBox = h("div", {}, row); // `hidden` on the flex row itself would lose to its display rule
  const el = h("div", { class: "hm-bs-class", hidden: true }, applyBox);
  const form = design.canCreate ? saveForm(api, node, current, act, id) : null;
  if (form) {
    form.hidden = true;
    el.append(form);
  }
  /** Shows the editor part named by `which`, hides the other, and moves focus into it. */
  const reveal = (which) => {
    el.hidden = false;
    applyBox.hidden = which !== "apply";
    if (form) form.hidden = which !== "save";
    (which === "apply" ? select : form?.querySelector("input"))?.focus();
  };
  const preset = design.presets.find((p) => p.name === node.p?.preset);
  return { el, note, paint, actions: { apply: () => reveal("apply"), save: () => form && reveal("save") }, label: node.p?.preset ? preset?.label || node.p.preset : "" };
}

/** "Save as class": the node's own styles become a new preset (created on the server, never updated from here). */
function saveForm(api, node, current, act, id) {
  const input = h("input", { id: `${id}-n`, class: "hm-field__control", type: "text", autocomplete: "off", spellcheck: "false", maxlength: "32", "aria-describedby": `${id}-m` });
  const msg = h("span", { class: "hm-bs-err", id: `${id}-m`, role: "status", hidden: true });
  const go = actButton(tx(bsT(), "admin.js.bs_pp_save_class", "Save class"));
  go.addEventListener("click", async () => {
    const n = current();
    const name = input.value.trim().toLowerCase();
    const fail = (text) => {
      msg.textContent = text;
      msg.hidden = !text;
      if (text) input.setAttribute("aria-invalid", "true");
      else input.removeAttribute("aria-invalid");
    };
    if (!n || go.disabled) return;
    if (!name) return fail(tx(bsT(), "admin.js.bs_pp_name_needed", "Give the class a name (lowercase letters, digits, hyphens)."));
    go.disabled = true;
    try {
      const label = name.charAt(0).toUpperCase() + name.slice(1).replaceAll("-", " ");
      const res = await fetch(api.urls.presets, { method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json", "X-CSRF-Token": api.csrf() }, body: JSON.stringify({ name, label, ...presetBodyFrom(n) }) });
      const data = await res.json().catch(() => ({}));
      if (res.status !== 201) return fail(data.error || tx(bsT(), "admin.js.bs_pp_save_failed", "The class could not be saved."));
      fail("");
      const fresh = current();
      api.design.presets.push({ name: data.name, label: data.label, s: data.s });
      api.design.presets.sort((a, b) => (a.name < b.name ? -1 : 1));
      if (fresh && act(savePresetOps(fresh, data.name, data), "select", tx(bsT(), "admin.js.bs_pp_hl_save_as", "Save as class"))) api.reload();
    } catch {
      fail(tx(bsT(), "admin.js.bs_pp_save_offline", "The class could not be saved. Check your connection and try again."));
    } finally {
      go.disabled = false;
    }
  });
  return h("div", { class: "hm-field hm-bs-field hm-bs-classform" }, h("label", { class: "hm-field__label", for: `${id}-n`, text: tx(bsT(), "admin.js.bs_pp_new_name", "Name for the new class") }), input, go, msg);
}

