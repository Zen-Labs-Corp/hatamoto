// Theme component fields edited on the canvas. Text typed in place goes into the node's content without a re-render,
// so the caret stays (typingTo): a plain text field (hm:edit) is set by path (setField); one text node of an html or
// rich text field (hm:edit-text) is replaced by the server, builder/component mode=text, with the walk that stamped it.
// What cannot be applied that way (not a component, a path that does not hold a string, a node that changed) sends the
// person to the inspector instead: focusField opens it on the field. A lazy chunk: the section form arrives from the
// server after the panel draws, so focusField waits for the field.
import { tx } from "@hm/shelllogic";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

/** The form field name of a component's content path (the outline form and the inspector post under the same prefix). */
export const fieldName = (id, path) => `n.${id}.c.${path}`;

const SEG = /^(?:0|[1-9][0-9]{0,5}|[A-Za-z_][A-Za-z0-9_-]{0,63})$/;

/**
 * A copy of content with the string at `path` (the data-hm-field grammar: keys and list indexes joined by dots)
 * set to value, or null when the path is malformed or does not already hold a string (nothing is created).
 */
export function setField(content, path, value) {
  if (typeof value !== "string" || typeof path !== "string" || !content || typeof content !== "object") return null;
  const segs = path.split(".");
  if (!segs.length || segs.length > 12 || !segs.every((s) => SEG.test(s))) return null;
  const out = structuredClone(content);
  let at = out;
  for (let i = 0; i < segs.length - 1; i++) {
    const s = segs[i];
    const next = Array.isArray(at) ? (/^[0-9]+$/.test(s) ? at[Number(s)] : undefined) : Object.hasOwn(at, s) ? at[s] : undefined;
    if (!next || typeof next !== "object") return null;
    at = next;
  }
  const last = segs[segs.length - 1];
  if (Array.isArray(at) ? !/^[0-9]+$/.test(last) || typeof at[Number(last)] !== "string" : !Object.hasOwn(at, last) || typeof at[last] !== "string") return null;
  at[Array.isArray(at) ? Number(last) : last] = value;
  return out;
}

const TRIES = 50; // 5 s at 100 ms: the form is fetched after the panel draws

/** Opens the Content group of the inspector `root` and focuses the field at `path` of component `id` (the rich editor in front of its textarea) once the form has it. */
export function focusField(root, id, path, announce) {
  root.querySelector('[data-hm-bs-chap="content"][aria-expanded="false"]')?.click();
  const name = fieldName(id, path);
  let left = TRIES;
  const timer = setInterval(() => {
    const named = [...root.querySelectorAll("[name]")].map((el) => [el, el.getAttribute("name")]);
    const field = (named.find(([, n]) => n === name) ?? named.find(([, n]) => n.startsWith(`${name}.`)))?.[0]; // a list or object key has only its leaf controls
    if (!field && --left > 0) return;
    clearInterval(timer);
    if (!field) return announce(tx(bsT(), "admin.js.bs_edit_in_inspector", "Edit this field in the inspector"));
    const target = field.closest(".hm-field")?.querySelector('[contenteditable="true"]') ?? field;
    target.scrollIntoView?.({ block: "nearest" });
    target.focus();
    announce(tx(bsT(), "admin.js.bs_edit_in_inspector", "Edit this field in the inspector"));
  }, 100);
}

const getAt = (v, path) => path.split(".").reduce((o, k) => (o && typeof o === "object" ? o[k] : undefined), v);

/**
 * typingTo({node(id), url, csrf(), edited(id, path), commit(id, content, coalesceKey)}) -> {field, text}
 * Commits text typed on the canvas into a component's content: one undo step per field per typing session, in the
 * order typed. Keys typed while a text node request is out are not sent one by one: the next request carries the
 * latest text and expects what the last one stored.
 */
export function typingTo({ node, url, csrf, edited, commit }) {
  let last = "";
  let seq = 0;
  let chain = Promise.resolve();
  const content = (id) => {
    const n = node(id);
    return n?.t === "component" ? (n.p?.content ?? null) : null;
  };
  // value is the content with the typed text, built on the content as it is now (a commit made meanwhile stays)
  const put = (id, path, prev, value) => {
    const at = `${id}:${path}`;
    if (at !== last) (last = at), seq++;
    if (JSON.stringify(value) !== JSON.stringify(prev)) commit(id, value, `field:${at}:${seq}`);
  };
  const field = (id, path, value) => {
    chain = chain.then(() => {
      const prev = content(id);
      const next = prev && setField(prev, path, value);
      return next ? put(id, path, prev, next) : edited(id, path);
    });
  };
  const pending = new Map(); // "id|path|index" -> {base: the text stored now, want: the text in the frame}
  async function send(id, path, index, t) {
    while (t.want !== t.base) {
      const n = node(id);
      if (n?.t !== "component" || !url) return false;
      const value = t.want;
      const body = new FormData();
      for (const [k, v] of Object.entries({ mode: "text", type: n.p?.type ?? "", node: id, prev: JSON.stringify(n.p?.content ?? {}), path, index: String(index), expect: t.base, value })) body.set(k, v);
      const res = await fetch(url, { method: "POST", credentials: "same-origin", headers: { "X-CSRF-Token": csrf() }, body });
      const html = getAt(res.ok ? (await res.json())?.content : null, path);
      const prev = content(id);
      const next = typeof html === "string" && prev && setField(prev, path, html);
      if (!next) return false;
      t.base = value;
      put(id, path, prev, next);
    }
    return true;
  }
  const text = (id, path, index, value, expect) => {
    const key = `${id}|${path}|${index}`;
    const busy = pending.get(key);
    if (busy) return void (busy.want = value);
    const t = { base: expect, want: value };
    pending.set(key, t);
    send(id, path, index, t)
      .catch(() => false)
      .then((ok) => {
        pending.delete(key); // the next keys start again from what the frame says is stored
        if (!ok) edited(id, path);
      });
  };
  return { field, text };
}
