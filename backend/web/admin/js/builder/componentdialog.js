// The Make component dialog (lazy, loaded with reuse.js): a name, the values that can differ in each use, Linked or
// Copy, and a way to replace similar elements. Same shell as the name dialog: Cancel then the primary action, Esc cancels.
import { chip, h } from "@hm/builder/dom";
import { clone } from "@hm/builder/savedialog";
import { keyOk, MAX_PROPS } from "@hm/builder/componentops";
import { tx, txn } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

const radio = (id, value) => h("input", { class: "hm-radiocard__input", type: "radio", id, name: "hm-bs-comp-mode", value });
const card = (input, id, title, text) =>
  h(
    "label",
    { class: "hm-radiocard", for: id },
    input,
    h("span", { class: "hm-radiocard__body" }, h("span", { class: "hm-radiocard__title", text: title }), h("span", { class: "hm-muted", text })),
  );

/**
 * makeComponentDialog({candidates, similar = 0, similarFor, initial = ""}, onSubmit) -> Promise<result | null>
 * candidates come from propCandidates. similarFor(picks) -> how many similar elements the chosen picks leave (default: the fixed `similar`). onSubmit({name, picks: [{...candidate, key}], mode: "linked" | "copy", replace}) may
 * be async and may throw: the message shows in the dialog and it stays open; if it returns, the dialog closes with that result.
 */
export function makeComponentDialog({ candidates, similar = 0, similarFor, initial = "" }, onSubmit) {
  return new Promise((resolve) => {
    let result = null;
    const name = h("input", { type: "text", class: "hm-field__control", id: "hm-bs-comp-name", maxlength: "255", autocomplete: "off", value: initial });
    const problem = h("p", { class: "hm-field__error", role: "alert", hidden: true });
    const rows = candidates.map((c) => {
      const box = h("input", { type: "checkbox", class: "hm-field__box", "aria-label": tx(bsT(), "admin.js.bs_cd_use_prop", "Use {label} as a prop", { label: c.label }) });
      box.checked = c.type === "text" || c.type === "link";
      const key = h("input", { type: "text", class: "hm-field__control", "aria-label": tx(bsT(), "admin.js.bs_cd_prop_name", "Prop name for {label}", { label: c.label }), maxlength: "32", autocomplete: "off", value: c.key });
      const li = h("li", { class: "hm-bs-proppick__row" }, box, key, chip(c.type), h("span", { class: "hm-muted hm-bs-proppick__sample", text: c.type === "toggle" ? c.label : c.sample }));
      return { c, box, key, li };
    });
    const linkedIn = radio("hm-bs-comp-linked", "linked");
    const copyIn = radio("hm-bs-comp-copy", "copy");
    const linked = card(linkedIn, "hm-bs-comp-linked", tx(bsT(), "admin.js.bs_cd_linked", "Linked"), tx(bsT(), "admin.js.bs_cd_linked_text", "Edit the master once and every use updates."));
    const copy = card(copyIn, "hm-bs-comp-copy", tx(bsT(), "admin.js.bs_cd_copy", "Copy"), tx(bsT(), "admin.js.bs_cd_copy_text", "Save a copy as a template under Patterns. Your page is not changed."));
    linkedIn.checked = true;
    const replaceBox = similar > 0 || similarFor ? h("input", { type: "checkbox", class: "hm-field__box", id: "hm-bs-comp-replace" }) : null;
    if (replaceBox) replaceBox.checked = false;
    const replaceText = h("span");
    const replaceRow = h("label", { class: "hm-field__check", for: "hm-bs-comp-replace" }, replaceBox, replaceText);
    const chosen = () => rows.filter((r) => r.box.checked).map((r) => ({ ...r.c, key: r.key.value.trim() }));
    const cancel = clone("act", tx(bsT(), "admin.common.cancel", "Cancel"), { type: "button" });
    const save = clone("actp", tx(bsT(), "admin.js.bs_cd_create", "Create component"), { type: "submit" });
    const list = h("ul", { class: "hm-bs-proppick" }, ...rows.map((r) => r.li));
    const form = h(
      "form",
      { method: "dialog", class: "hm-dialog__panel" },
      h("h2", { class: "hm-dialog__title", id: "hm-bs-comp-t", text: tx(bsT(), "admin.js.bs_cd_title", "Make component") }),
      h(
        "div",
        { class: "hm-dialog__body" },
        h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_cd_intro", "Save this element so it can be reused. You choose what can differ between uses.") }),
        h("div", { class: "hm-field" }, h("label", { class: "hm-field__label", for: "hm-bs-comp-name", text: tx(bsT(), "admin.common.name", "Name") }), name),
        h(
          "fieldset",
          { class: "hm-field" },
          h("legend", { class: "hm-field__label", text: tx(bsT(), "admin.js.bs_cd_what_changes", "What can change in each use") }),
          rows.length ? list : h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_cd_no_props", "Nothing in this element can change per use yet. It will be saved without props.") }),
        ),
        h("fieldset", { class: "hm-radiocards hm-radiocards--2" }, h("legend", { class: "hm-field__label", text: tx(bsT(), "admin.js.bs_cd_how_saved", "How it is saved") }), linked, copy),
        replaceBox && replaceRow,
        problem,
      ),
      h("div", { class: "hm-dialog__foot" }, cancel, save),
    );
    const dlg = h("dialog", { class: "hm-dialog", "aria-labelledby": "hm-bs-comp-t", "data-size": "md" }, form);
    const isCopy = () => copyIn.checked;
    const sync = () => {
      (save.querySelector?.("span") ?? save).textContent = isCopy() ? tx(bsT(), "admin.js.bs_save_template_btn", "Save template") : tx(bsT(), "admin.js.bs_cd_create", "Create component");
      for (const r of rows) r.box.disabled = r.key.disabled = isCopy();
      if (!replaceBox) return;
      replaceBox.disabled = isCopy();
      const n = similarFor ? similarFor(chosen()) : similar;
      replaceText.textContent = txn(bsT(), "admin.js.bs_cd_replace_n", n, "Replace the {n} similar elements on this page", "Replace the {n} similar element on this page");
      replaceRow.hidden = n === 0;
      if (n === 0) replaceBox.checked = false;
    };
    for (const input of [linkedIn, copyIn, ...rows.map((r) => r.box)]) input.addEventListener("change", sync);
    sync();
    const busy = (b) => {
      for (const el of [name, cancel, save]) el.disabled = b;
      save.setAttribute("aria-busy", String(b));
    };
    const fail = (msg, field) => {
      for (const r of rows) r.key.removeAttribute("aria-invalid");
      name.removeAttribute("aria-invalid");
      problem.textContent = msg;
      problem.hidden = false;
      if (!field) return;
      field.setAttribute("aria-invalid", "true");
      field.focus();
    };
    const check = () => {
      if (!name.value.trim()) return [tx(bsT(), "admin.js.bs_enter_name", "Enter a name."), name];
      if (isCopy()) return null;
      const on = rows.filter((r) => r.box.checked);
      if (on.length > MAX_PROPS) return [txn(bsT(), "admin.js.bs_cd_max_props", MAX_PROPS, "A component can have at most {n} props.", "A component can have at most {n} prop."), on[MAX_PROPS].key];
      const bad = on.find((r) => !keyOk(r.key.value.trim()));
      if (bad) return [tx(bsT(), "admin.js.bs_cd_key_rule", "Use lowercase letters, digits and _ for prop names, starting with a letter."), bad.key];
      const seen = new Set();
      const dup = on.find((r) => (seen.has(r.key.value.trim()) ? true : (seen.add(r.key.value.trim()), false)));
      return dup ? [tx(bsT(), "admin.js.bs_cd_key_dup", "Each prop needs its own name."), dup.key] : null;
    };
    form.addEventListener("submit", async (e) => {
      e.preventDefault();
      const bad = check();
      if (bad) return fail(...bad);
      problem.hidden = true;
      for (const el of [name, ...rows.map((r) => r.key)]) el.removeAttribute("aria-invalid");
      const out = {
        name: name.value.trim(),
        picks: isCopy() ? [] : chosen(),
        mode: isCopy() ? "copy" : "linked",
        replace: !isCopy() && !!replaceBox?.checked,
      };
      busy(true);
      try {
        await onSubmit?.(out);
        result = out;
        dlg.close();
      } catch (err) {
        busy(false);
        fail(err.message); // a server failure is not known to be about the name
      }
    });
    cancel.addEventListener("click", () => dlg.close());
    dlg.addEventListener("close", () => {
      dlg.remove();
      resolve(result);
    });
    document.body.append(dlg);
    dlg.showModal();
    name.focus();
  });
}
