// The Content tab of a component node: the theme section's own form, rendered and
// decoded by the server (POST /builder/component, one decoder shared with the no-JS
// outline). This module never reads a field name or value: it inserts the HTML the
// server sent, posts the form's FormData back untouched (plus the type, node id and
// the current content) and applies the content the server decoded.
import { h } from "@hm/builder/dom";
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

const DEBOUNCE_MS = 300;
const LOADING = tx(bsT(), "admin.js.bs_fields_loading", "Loading the section form…");

/** Warm the section-form chunks (editor kit included) when idle; errors are swallowed, adopt() retries. */
export function prefetch() {
  import("@hm/editor/mount").then((m) => m.loadKit()).catch(() => {});
  import("@hm/repeater").catch(() => {});
  import("@hm/content").catch(() => {});
}

/** [[path, value], ...] of the string leaves that differ between two content values, or null when anything else differs (a key added or removed, a non-string value). */
export function textChanges(a, b, base = "", out = []) {
  if (typeof a === "string" && typeof b === "string") {
    if (a !== b) out.push([base, b]);
    return out;
  }
  if (!a || !b || typeof a !== "object" || typeof b !== "object" || Array.isArray(a) !== Array.isArray(b)) return a === b ? out : null;
  const ka = Object.keys(a);
  const kb = Object.keys(b);
  if (ka.length !== kb.length || ka.some((k) => !Object.hasOwn(b, k))) return null;
  for (const k of ka) if (!textChanges(a[k], b[k], base ? `${base}.${k}` : k, out)) return null;
  return out;
}

const INVALID = ".hm-field--invalid, .hm-field__error, [aria-invalid=\"true\"]";

/**
 * Shows only the top-level form blocks that hold the content field `keys` ([key, ...aliases]) of component `node`, and hides the rest
 * (the other fields and the group headings). Hidden, never removed or disabled: a hidden control is still submitted, so the decode keeps every other value.
 * A block belongs to the field when one of its controls (or the block itself) is named, or has data-path, "n.<node>.c.<key>" or below it.
 */
export function applyOnly(form, node, keys) {
  const names = keys.map((k) => `n.${node}.c.${k}`);
  const owns = (name) => {
    const n = (name ?? "").replace(/^_[a-z]+\./, ""); // _present., _add., _move. markers name the same field
    return names.some((p) => n === p || n.startsWith(`${p}.`));
  };
  const mine = (el) => [el, ...el.querySelectorAll("[name], [data-path]")].some((x) => owns(x.getAttribute("name")) || owns(x.getAttribute("data-path")));
  for (const el of Array.from(form.children)) {
    const show = mine(el) || !!el.querySelector(INVALID); // an error is never hidden: the decode refuses to commit while it stands
    el.hidden = !show;
    el.style.display = show ? "" : "none"; // the CSSOM (CSP-safe): a theme class may override the hidden attribute
  }
}

/**
 * Enter in a one-line input would submit the form through its first submit button, a repeater's add, remove or move (possibly in a hidden block). Cancel it.
 * An input of another form nested in this one (the rich text editor's Link and Image rows) submits that form itself: leave it be.
 * Returns true when it cancelled the key.
 */
export function noImplicitSubmit(e) {
  const t = e.target;
  if (e.key !== "Enter" || e.defaultPrevented || t?.tagName !== "INPUT" || /^(submit|button|reset|checkbox|radio)$/.test(t.type)) return false;
  if (t.form && t.form !== e.currentTarget) return false;
  e.preventDefault();
  return true;
}

/**
 * mountFields(host, {node, type, getContent, urls, csrf, onContent, only}) -> {destroy}
 * only: [key, ...aliases] of one content field: the form shows just that field (applyOnly), again after every adopt().

 * onReady(form): called once, after the first adopt() has finished and the form is no longer busy.
 * onContent(content): a decoded content object to commit as the node's content.
 * destroy() sends any pending edit before it leaves, so a selection change loses nothing.
 */
export function mountFields(host, { node, type, getContent, urls, csrf, onContent, only = null, onReady = null }) {
  const form = h("form", { class: "hm-bs-fields", novalidate: true, "aria-busy": "true" });
  const status = h("p", { class: "hm-muted", role: "status", text: LOADING });
  host.append(status, form);
  let timer = 0;
  let dirty = false;
  let readied = false;
  let gone = false;
  let seq = 0;
  let errKey = "";

  const post = async (fields, extra) => {
    const fd = new FormData(fields);
    fd.set("mode", "decode");
    fd.set("type", type);
    fd.set("node", node);
    fd.set("prev", JSON.stringify(getContent() ?? {}));
    if (extra) fd.set(extra.name, extra.value);
    return fetch(urls.component, { method: "POST", credentials: "same-origin", headers: { "X-CSRF-Token": csrf() }, body: fd });
  };

  // Server HTML goes in as given; the widgets (editors, repeaters, pickers) start on it.
  async function adopt(html) {
    const focus = document.activeElement && form.contains(document.activeElement) ? document.activeElement : null;
    const at = focus?.id;
    const range = focus && "selectionStart" in focus ? [focus.selectionStart, focus.selectionEnd] : null;
    form.innerHTML = html;
    if (only) applyOnly(form, node, only); // before the widgets start: the other fields never flash
    window.htmx?.process(form);
    form.dispatchEvent(new CustomEvent("htmx:afterSettle", { bubbles: true, detail: {} }));
    // Loaded on first use, after the settle event above: initialise them explicitly (the inits are idempotent).
    // Whatever loaded still starts; a failed chunk leaves a note and never a form stuck busy.
    const mods = await Promise.allSettled([import("@hm/editor/mount"), import("@hm/repeater"), import("@hm/content")]);
    const [mount, repeater, content] = mods.map((m) => m.value);
    repeater?.init(form);
    content?.init(form);
    let editorsErr = null;
    try {
      await mount?.enhanceEditors(form);
    } catch (err) {
      editorsErr = err;
    }
    form.removeAttribute("aria-busy");
    if (!readied) {
      readied = true;
      onReady?.(form);
    }
    const failed = mods.find((m) => m.status === "rejected") ?? (editorsErr && { reason: editorsErr });
    if (failed) {
      console.error("hatamoto builder: section form", failed.reason);
      status.textContent = tx(bsT(), "admin.js.bs_fields_part_failed", "Part of the section form could not be loaded. Reload the page to try again.");
      if (!status.isConnected) host.prepend(status);
    }
    if (at) {
      const back = Array.from(form.querySelectorAll("[id]")).find((e) => e.id === at);
      if (back) {
        back.focus();
        if (range && "setSelectionRange" in back) back.setSelectionRange(...range);
      }
    }
  }

  async function decode(extra) {
    clearTimeout(timer);
    dirty = false;
    const mine = ++seq;
    try {
      const res = await post(form, extra);
      if (!res.ok) throw new Error(`component ${res.status}`);
      const body = await res.json();
      if (mine !== seq) return;
      const errors = body.errors && Object.keys(body.errors).length ? JSON.stringify(body.errors) : "";
      // a newer keystroke wins: the error markup is swapped in on the next decode instead
      const swap = body.html && !gone && (body.structural || (errors !== errKey && !dirty));
      if (swap) await adopt(body.html);
      if (swap || !body.html || errors === errKey) errKey = errors;
      if (!errors && body.content) onContent(body.content);
      else if (body.structural && body.content) onContent(body.content);
    } catch (err) {
      console.error("hatamoto builder: section form", err);
    }
  }

  const later = () => {
    dirty = true;
    clearTimeout(timer);
    timer = setTimeout(() => decode(), DEBOUNCE_MS);
  };
  form.addEventListener("input", later);
  form.addEventListener("change", later);
  form.addEventListener("keydown", noImplicitSubmit);
  form.addEventListener("focusout", () => dirty && decode());
  // Repeater buttons (add, remove, move) post as the clicked button: its name/value ride along untouched.
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    const b = e.submitter;
    if (b?.name) decode({ name: b.name, value: b.value });
  });

  (async () => {
    try {
      const fd = new FormData();
      fd.set("mode", "form");
      fd.set("type", type);
      fd.set("node", node);
      fd.set("prev", JSON.stringify(getContent() ?? {}));
      const res = await fetch(urls.component, { method: "POST", credentials: "same-origin", headers: { "X-CSRF-Token": csrf() }, body: fd });
      if (!res.ok) throw new Error(`component ${res.status}`);
      const body = await res.json();
      if (gone) return;
      await adopt(body.html ?? "");
      if (status.textContent === LOADING) status.remove();
    } catch (err) {
      status.textContent = tx(bsT(), "admin.js.bs_fields_failed", "The section form could not be loaded.");
      console.error("hatamoto builder: section form", err);
    }
  })();

  return {
    /**
     * The content changed outside the form (a field typed on the canvas): shows the new text in the form's own controls,
     * so the next decode posts it, not the old value. False when the form cannot show it in place (still loading, an edit
     * of its own pending, or a change other than plain text in a one-line or plain multi-line control): the caller redraws.
     */
    sync(content, prev) {
      if (!readied || dirty || form.getAttribute("aria-busy")) return false;
      const changed = textChanges(prev ?? {}, content ?? {});
      if (!changed) return false;
      const controls = [];
      for (const [path, value] of changed) {
        const el = Array.from(form.querySelectorAll("[name]")).find((x) => x.getAttribute("name") === `n.${node}.c.${path}`);
        if (!el || !(el.tagName === "INPUT" || el.tagName === "TEXTAREA") || (el.type && !/^(text|search|url|email|tel|textarea)$/.test(el.type))) return false;
        if (el.closest(".hm-field")?.querySelector('[contenteditable="true"]')) return false; // a rich editor shows this textarea: it reads it only when it mounts
        controls.push([el, value]);
      }
      for (const [el, value] of controls) if (el !== document.activeElement) el.value = value;
      return true;
    },
    destroy() {
      const pending = dirty;
      gone = true;
      if (pending) decode();
    },
  };
}
