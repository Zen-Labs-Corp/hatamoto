// "Insert fact" (lazy): a two-step modal that picks one field of one entry. Step 1 searches entries
// (GET {admin}/pick/entities), step 2 lists that entry's scalar fields with a live preview of the stored
// value (GET {admin}/pick/fact-fields). Only textContent is used for server values.
import { h } from "@hm/builder/dom";
import { tx } from "@hm/shelllogic";

const editorT = () => globalThis.document?.querySelector?.("[data-hm-editor-t]");

let seq = 0;

/** getJSON fetches a same-origin JSON document and rejects on a non-2xx answer. */
const getJSON = (url) => fetch(url, { credentials: "same-origin", headers: { accept: "application/json" } }).then((r) => (r.ok ? r.json() : Promise.reject(new Error(String(r.status)))));

/**
 * pickFact({adminPath, current}) opens the Insert fact dialog and resolves
 * {entry, field, entryLabel, fieldLabel, preview}, or null when it is cancelled. With current.entry it opens on
 * step 2 for that entry (current.field preselected). Focus returns to the element that opened it.
 */
export function pickFact({ adminPath = "", current = {} } = {}) {
  return new Promise((resolve) => {
    const opener = document.activeElement;
    const id = `hm-fact-${++seq}`;
    let result = null;
    let entry = null; // {value, label} chosen in step 1
    let fields = [];
    let debounce = 0;
    let active = -1;
    let options = [];

    const title = h("h2", { class: "hm-dialog__title", id: `${id}-t` });
    const body = h("div", { class: "hm-dialog__body" });
    const cancel = h("button", { type: "button", class: "hm-btn hm-btn--sm", text: tx(editorT(), "admin.js.ed_fact_cancel", "Cancel") });
    const back = h("button", { type: "button", class: "hm-btn hm-btn--sm", text: tx(editorT(), "admin.js.ed_fact_back", "Back"), hidden: true });
    const next = h("button", { type: "button", class: "hm-btn hm-btn--sm hm-btn--primary", text: tx(editorT(), "admin.js.ed_fact_next", "Next"), disabled: true });
    const insert = h("button", { type: "submit", class: "hm-btn hm-btn--sm hm-btn--primary", text: tx(editorT(), "admin.js.ed_fact_insert", "Insert"), hidden: true, disabled: true });
    const form = h("form", { method: "dialog", class: "hm-dialog__panel" }, title, body, h("div", { class: "hm-dialog__foot" }, cancel, back, next, insert));
    const dlg = h("dialog", { class: "hm-dialog", "aria-labelledby": `${id}-t`, "data-size": "sm" }, form);

    const heading = (n, what) => (title.textContent = `${tx(editorT(), "admin.js.ed_fact_title", "Insert fact")}. ${tx(editorT(), "admin.js.ed_fact_step", "Step {n} of 2: {what}", { n, what })}`);
    const finish = (value) => {
      result = value;
      dlg.close();
    };

    // Step 1: search entries.
    const step1 = () => {
      heading(1, tx(editorT(), "admin.js.ed_fact_entry", "Choose an entry"));
      back.hidden = insert.hidden = true;
      next.hidden = false;
      next.disabled = !entry;
      const input = h("input", { type: "text", class: "hm-field__control", id: `${id}-q`, role: "combobox", "aria-autocomplete": "list", "aria-expanded": "true", "aria-controls": `${id}-list`, autocomplete: "off", placeholder: tx(editorT(), "admin.js.ed_fact_search", "Search entries") });
      const list = h("ul", { class: "hm-searchselect__list", id: `${id}-list`, role: "listbox" });
      const status = h("p", { class: "hm-visually-hidden", role: "status" });
      body.replaceChildren(h("label", { class: "hm-field__label", for: `${id}-q`, text: tx(editorT(), "admin.js.ed_fact_entry", "Choose an entry") }), input, list, status);
      const mark = () => {
        options.forEach((li) => li.setAttribute("aria-selected", String(li.dataset.value === entry?.value)));
        if (options[active]) input.setAttribute("aria-activedescendant", options[active].id);
        else input.removeAttribute("aria-activedescendant");
      };
      const choose = (li) => {
        entry = { value: li.dataset.value, label: li.dataset.label };
        next.disabled = false;
        mark();
      };
      const show = (items) => {
        active = -1;
        options = items.map((it, k) => {
          const li = h("li", { id: `${id}-opt-${k}`, role: "option", class: "hm-searchselect__option", "aria-selected": "false", "data-value": it.value, "data-label": it.label }, h("span", { text: it.label }), it.hint ? h("span", { class: "hm-searchselect__hint", text: it.hint }) : null);
          li.addEventListener("click", () => choose(li));
          return li;
        });
        list.replaceChildren(...options);
        status.textContent = options.length ? "" : tx(editorT(), "admin.js.ed_fact_none_found", "No entries found");
        mark();
      };
      const search = () => getJSON(`${adminPath}/pick/entities?q=${encodeURIComponent(input.value.trim())}`).then(show, () => show([]));
      input.addEventListener("input", () => {
        clearTimeout(debounce);
        debounce = setTimeout(search, 200);
      });
      input.addEventListener("keydown", (e) => {
        if (e.key === "ArrowDown" || e.key === "ArrowUp") {
          e.preventDefault();
          if (!options.length) return;
          active = (active + (e.key === "ArrowDown" ? 1 : -1) + options.length) % options.length;
          mark();
        } else if (e.key === "Enter") {
          e.preventDefault();
          if (options[active]) choose(options[active]);
          else if (entry) next.click();
        }
      });
      search();
      input.focus();
    };

    // Step 2: choose a field of the entry.
    const step2 = () => {
      heading(2, tx(editorT(), "admin.js.ed_fact_field", "Choose a field"));
      next.hidden = true;
      back.hidden = false;
      insert.hidden = false;
      insert.disabled = true;
      body.replaceChildren(h("p", { class: "hm-muted", role: "status", text: entry.label }));
      getJSON(`${adminPath}/pick/fact-fields?entry=${encodeURIComponent(entry.value)}`).then(
        (data) => {
          fields = data.fields || [];
          if (data.entry?.label) entry.label = data.entry.label;
          if (!fields.length) {
            body.replaceChildren(h("p", { class: "hm-muted", role: "status", text: tx(editorT(), "admin.js.ed_fact_none", "This entry has no fields that can be shown as a fact.") }));
            return;
          }
          const sel = h("select", { class: "hm-field__control", id: `${id}-f`, "aria-describedby": `${id}-p` }, ...fields.map((f, k) => h("option", { value: String(k), selected: f.path === current.field && entry.value === current.entry, text: f.label })));
          const preview = h("p", { class: "hm-muted", id: `${id}-p`, role: "status" });
          const update = () => {
            const f = fields[Number(sel.value)];
            preview.textContent = tx(editorT(), "admin.js.ed_fact_preview", "Preview: {value}", { value: f?.value ?? "" });
            insert.disabled = !f;
          };
          sel.addEventListener("change", update);
          body.replaceChildren(h("p", { class: "hm-muted", text: entry.label }), h("label", { class: "hm-field__label", for: `${id}-f`, text: tx(editorT(), "admin.js.ed_fact_field", "Choose a field") }), sel, preview);
          update();
          sel.focus();
        },
        () => body.replaceChildren(h("p", { class: "hm-field__error", role: "alert", text: tx(editorT(), "admin.js.ed_fact_none", "This entry has no fields that can be shown as a fact.") })),
      );
    };

    cancel.addEventListener("click", () => finish(null));
    back.addEventListener("click", step1);
    next.addEventListener("click", () => entry && step2());
    form.addEventListener("submit", (e) => {
      e.preventDefault();
      const f = fields[Number(form.querySelector?.(`#${id}-f`)?.value ?? -1)];
      if (!f || !entry) return;
      finish({ entry: entry.value, field: f.path, entryLabel: entry.label, fieldLabel: f.label, preview: f.value });
    });
    dlg.addEventListener("close", () => {
      clearTimeout(debounce);
      dlg.remove();
      opener?.focus?.();
      resolve(result);
    });

    document.body.append(dlg);
    dlg.showModal();
    if (current.entry) {
      entry = { value: current.entry, label: current.entryLabel || "" };
      step2();
    } else step1();
  });
}
