// Reference picker for schemaform entityref fields: chips with the linked entries' names, and a
// search box limited to the referenced type. The comma-separated text input stays the form
// value (it is all the server reads); without this script it is a plain ID box.
import { tx, txn } from "@hm/shelllogic";

/** parseIds splits a comma-separated id list, trimming and dropping empties. */
export function parseIds(value) {
  return String(value || "").split(",").map((s) => s.trim()).filter(Boolean);
}

/** addRef adds id to ids unless present; a single-value field is replaced by it. */
export function addRef(ids, id, multiple) {
  if (!multiple) return [id];
  return ids.includes(id) ? ids.slice() : [...ids, id];
}

/** removeRef drops id from ids. */
export function removeRef(ids, id) {
  return ids.filter((x) => x !== id);
}

function init(root) {
  root.querySelectorAll("[data-hm-entityref]").forEach((box) => {
    if (box.dataset.hmReady) return;
    box.dataset.hmReady = "1";
    const field = box.querySelector("input[type=text]");
    const chips = box.querySelector(".hm-tokens__chips");
    if (!field || !chips) return;
    const multiple = box.hasAttribute("data-multiple");
    const labels = new Map();
    chips.querySelectorAll("[data-value]").forEach((li) => labels.set(li.dataset.value, li.firstElementChild.textContent));
    let ids = parseIds(field.value);
    const fieldID = field.id;
    field.type = "hidden";
    field.removeAttribute("id");
    field.removeAttribute("placeholder");

    const input = document.createElement("input");
    input.type = "search";
    input.className = "hm-tokens__input";
    input.id = fieldID;
    input.autocomplete = "off";
    input.setAttribute("role", "combobox");
    input.setAttribute("aria-autocomplete", "list");
    input.setAttribute("aria-expanded", "false");
    input.setAttribute("aria-controls", `${fieldID}-list`);
    input.placeholder = box.dataset.placeholder || "";
    if (field.disabled) input.disabled = true;
    if (field.hasAttribute("aria-invalid")) input.setAttribute("aria-invalid", field.getAttribute("aria-invalid"));
    if (field.hasAttribute("aria-describedby")) input.setAttribute("aria-describedby", field.getAttribute("aria-describedby"));
    const list = document.createElement("ul");
    list.className = "hm-searchselect__list";
    list.id = `${fieldID}-list`;
    list.setAttribute("role", "listbox");
    list.hidden = true;
    const status = document.createElement("p");
    status.className = "hm-visually-hidden";
    status.setAttribute("role", "status");
    status.setAttribute("aria-live", "polite");
    const wrap = document.createElement("div"); // chips and the search box share one bordered row, as in the tag input
    wrap.className = "hm-tokens__box";
    chips.before(wrap);
    wrap.append(chips, input);
    box.append(list, status);

    let timer = 0;
    let seq = 0;
    const sync = (user) => {
      field.value = ids.join(", ");
      if (user) field.dispatchEvent(new Event("input", { bubbles: true })); // the form's dirty tracking
      chips.replaceChildren();
      ids.forEach((id) => {
        const name = labels.get(id) || id;
        const li = document.createElement("li");
        li.className = "hm-chip";
        li.dataset.value = id;
        const text = document.createElement("span");
        text.textContent = name;
        li.append(text);
        if (!field.disabled) {
          const rm = document.createElement("button");
          rm.type = "button";
          rm.className = "hm-chip__x";
          rm.textContent = "×";
          rm.setAttribute("aria-label", tx(box, "admin.js.remove_name", "Remove {name}", { name }));
          rm.addEventListener("click", () => {
            ids = removeRef(ids, id);
            sync(true);
            input.focus();
          });
          li.append(rm);
        }
        chips.append(li);
      });
    };
    const close = () => {
      list.hidden = true;
      list.replaceChildren();
      list.removeAttribute("aria-busy");
      status.textContent = "";
      input.setAttribute("aria-expanded", "false");
      input.removeAttribute("aria-activedescendant");
    };
    const options = () => [...list.querySelectorAll("[role=option]")];
    const mark = (i) => {
      const opts = options();
      opts.forEach((o, k) => o.setAttribute("aria-selected", String(k === i)));
      if (opts[i]) {
        input.setAttribute("aria-activedescendant", opts[i].id);
        opts[i].scrollIntoView({ block: "nearest" });
      }
    };
    const pick = (opt) => {
      labels.set(opt.dataset.value, opt.dataset.label);
      ids = addRef(ids, opt.dataset.value, multiple);
      input.value = "";
      sync(true);
      close();
    };
    const show = (items) => {
      list.replaceChildren();
      if (items.length === 0) {
        const li = document.createElement("li");
        li.className = "hm-searchselect__none";
        li.textContent = tx(box, "admin.js.no_results", "No results");
        li.setAttribute("role", "presentation");
        list.append(li);
      }
      items.forEach((it, k) => {
        const li = document.createElement("li");
        li.id = `${fieldID}-opt-${k}`;
        li.setAttribute("role", "option");
        li.setAttribute("aria-selected", "false");
        li.className = "hm-searchselect__option";
        li.dataset.value = it.value;
        li.dataset.label = it.label;
        const name = document.createElement("span");
        name.textContent = it.label;
        li.append(name);
        if (it.hint) {
          const hint = document.createElement("span");
          hint.className = "hm-searchselect__hint";
          hint.textContent = it.hint;
          li.append(hint);
        }
        li.addEventListener("mousedown", (e) => { e.preventDefault(); pick(li); });
        list.append(li);
      });
      list.hidden = false;
      list.removeAttribute("aria-busy");
      status.textContent = items.length === 0 ? tx(box, "admin.js.no_results", "No results") : txn(box, "admin.js.ss_results", items.length, "{n} results", "{n} result");
      input.setAttribute("aria-expanded", "true");
    };
    const search = async () => {
      const mine = ++seq;
      list.setAttribute("aria-busy", "true");
      const url = `${box.dataset.src}&q=${encodeURIComponent(input.value.trim())}`;
      try {
        const res = await fetch(url, { headers: { Accept: "application/json" }, credentials: "same-origin" });
        if (!res.ok || mine !== seq) return;
        show(await res.json());
      } catch {
        /* no list; the typed ids stay editable through the hidden value on save */
      }
      if (mine === seq) list.removeAttribute("aria-busy");
    };

    sync();
    input.addEventListener("input", () => {
      clearTimeout(timer);
      timer = setTimeout(search, 200);
    });
    input.addEventListener("focus", () => { if (!input.value) search(); });
    input.addEventListener("blur", () => setTimeout(close, 100));
    input.addEventListener("keydown", (e) => {
      const opts = options();
      const cur = opts.findIndex((o) => o.getAttribute("aria-selected") === "true");
      if (e.key === "ArrowDown") { e.preventDefault(); if (list.hidden) search(); else mark(Math.min(cur + 1, opts.length - 1)); }
      else if (e.key === "ArrowUp") { e.preventDefault(); mark(Math.max(cur - 1, 0)); }
      else if (e.key === "Enter" && !list.hidden && cur >= 0) { e.preventDefault(); pick(opts[cur]); }
      else if (e.key === "Enter") e.preventDefault(); // Enter in the search box must not submit the form
      else if (e.key === "Backspace" && input.value === "" && ids.length > 0) { ids = ids.slice(0, -1); sync(true); }
      else if (e.key === "Escape" && !list.hidden) { e.preventDefault(); e.stopPropagation(); close(); }
    });
  });
}

if (typeof document !== "undefined") {
  init(document);
  document.addEventListener("htmx:afterSettle", (evt) => init(evt.target));
}
export { init };
