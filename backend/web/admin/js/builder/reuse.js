// Reuse in the builder screen (a lazy chunk: first paint only needs reusecore.js): the palette's Patterns and Components groups
// (boot data, no fetch until one is inserted), the actions under the palette
// (save a selection or the page as a template, make a component from a selection) and component/part
// mode. The ops come from reuseops.js; every action is one commit, so one undo step.
// Names are asked in a small dialog (savedialog.js, no prompt()), server ids are only ever put in URLs.
import { adminURL } from "@hm/adminpath";
import { h, actButton, switchRow } from "@hm/builder/dom";
import { canMakeBlock, detachOps, makeBlockOps, refNode, templateSource } from "@hm/builder/reuseops";
import { locate } from "@hm/builder/store";
import { UUID, refState, wantsSlot } from "@hm/builder/reusecore";
import { refName } from "@hm/builder/kindnames";
import { ask } from "@hm/builder/savedialog";
import { makeComponentDialog } from "@hm/builder/componentdialog";
import { PROPS, defaultsOf, detachURL, hasOverrides, resetOps, setValueOps, propCandidates, replaceSimilarOps, requestProps, similarNodes } from "@hm/builder/componentops";

const enc = encodeURIComponent;

/** Component replies by block id ({id, name, nodes?, props with defaults}), filled when one is made or first read. */
export const blockCache = new Map();

/** A JSON request to the admin: the parsed body, or an Error with the server's own message. */
async function call(url, init = {}) {
  const res = await fetch(url, { credentials: "same-origin", ...init });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.error || "That did not work. Try again.");
  return body;
}

/** The usage line: "Used on 1 page", "Used on 3 pages", "Used on 200+ pages", "Not used on any page yet". */
export const usageSummary = (n, capped) => (n === 0 ? "Not used on any page yet" : `Used on ${n}${capped ? "+" : ""} ${n === 1 && !capped ? "page" : "pages"}`);

/** The component's reply ({id, name, nodes, props with defaults}), read once per block id unless fresh: "Edit component" changes it elsewhere. */
function loadBlock(base, id, fresh = false) {
  if (fresh) blockCache.delete(id);
  if (!blockCache.has(id)) {
    const p = call(`${base}/${enc(id)}`);
    blockCache.set(id, p);
    p.catch(() => blockCache.delete(id));
  }
  return blockCache.get(id);
}

/**
 * The Content panel of a ref node: a component card (name, Edit component, Detach, Reset, usage list) and the
 * Props group, which writes only this use's values. reuse is boot.reuse; commit(ops, opts) -> bool; select(id);
 * announce(msg); csrf() -> token for the Detach POST. A block missing from the boot list is looked up once
 * before it is called missing.
 */
export function refPanel(node, { reuse, getDoc, commit, select, announce, csrf }) {
  const blocks = reuse?.blocks ?? [];
  const base = reuse?.urls?.blocks ?? "";
  const st = refState(node, blocks);
  const current = () => locate(getDoc(), node.id)?.node ?? node;
  let busy = false;
  let defs = null;
  const head = h("p", { class: "hm-bs-refname" });
  const msg = h("p", { class: "hm-muted", role: "status" });
  const edit = h("a", { target: "_blank", rel: "noopener", "aria-label": "Edit component (opens in a new tab)", text: "Edit component" });
  const detach = actButton("Detach", { onclick: () => doDetach() });
  const reset = actButton("Reset", { onclick: () => doReset(), "aria-label": "Reset to the component's values" });
  const use = actButton("Where is it used?", { onclick: () => loadUsage() });
  const list = h("ul", { class: "hm-bs-usage" });
  const props = h("section", { class: "hm-bs-compprops", "aria-label": "Props" });
  const ico = document.querySelector?.("template[data-hm-bs-ico]")?.content?.querySelector('[data-ico="component"]')?.cloneNode(true);
  const url = (tail = "") => `${base}/${enc(st.id)}${tail}`;

  function paint() {
    head.textContent = st.missing ? "Missing component. It was deleted, or it is not a component. Remove this element or add another component." : refName(st.name);
    edit.hidden = st.missing;
    if (!st.missing) edit.href = adminURL(`/entities/${st.id}/edit`);
    detach.disabled = use.disabled = st.missing || busy;
    reset.disabled = st.missing || busy || !hasOverrides(current());
    props.hidden = st.missing;
  }

  const note = (text, role) => h("p", { class: "hm-muted", ...(role ? { role } : {}), text });

  function field(def) {
    const label = def.label || def.key;
    const id = `hm-bs-cp-${node.id}-${def.key}`;
    const value = current().p?.[PROPS]?.[def.key] ?? def.default ?? (def.type === "toggle" ? true : "");
    const set = (v, coalesce) => commit(setValueOps(current(), def.key, v, def.default), { label: `Change ${label}`, coalesce }) && paint();
    if (def.type === "toggle") {
      const sw = switchRow(id, `${label}: shown`, { checked: !!value, onchange: (e) => set(e.target.checked, false) });
      return h("div", { class: "hm-field hm-bs-field", "data-prop": def.key }, sw.label);
    }
    const input = h("input", { id, class: "hm-field__control", type: def.type === "text" ? "text" : "url", value, oninput: (e) => set(e.target.value, true) });
    return h("div", { class: "hm-field hm-bs-field", "data-prop": def.key }, h("label", { class: "hm-field__label", for: id, text: label }), def.type === "image" && h("p", { class: "hm-muted", text: "Image address" }), input);
  }

  function paintProps() {
    props.replaceChildren(
      h("h3", { class: "hm-bs-pal__t", text: "Props" }),
      ...(defs.length ? [...defs.map(field), note("Only these change per use. Everything else follows the master.")] : [note("This component has no props. Edit the master to change every use.")]),
    );
  }

  function loadProps() {
    props.replaceChildren(h("h3", { class: "hm-bs-pal__t", text: "Props" }), note("Loading props…"));
    return loadBlock(base, st.id, true)
      .then((b) => {
        defs = b.props ?? [];
        paintProps();
      })
      .catch((err) => props.replaceChildren(h("h3", { class: "hm-bs-pal__t", text: "Props" }), note(err.message, "alert")));
  }

  function doReset() {
    if (busy || st.missing || !commit(resetOps(node.id), { label: "Reset component" })) return;
    announce(`Reset ${st.name}`);
    if (defs) paintProps();
    paint();
  }

  async function doDetach() {
    if (busy || st.missing) return;
    busy = true;
    paint();
    msg.textContent = "Detaching…";
    try {
      const { nodes } = await call(detachURL(reuse.urls, st.id), { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf() }, body: JSON.stringify({ props: current().p?.[PROPS] ?? {} }) });
      if (commit(detachOps(getDoc(), node.id, nodes), { label: "Detach component" })) {
        select(nodes[0]?.id ?? null);
        announce(`Detached ${st.name}`);
      }
      msg.textContent = "";
    } catch (err) {
      msg.textContent = err.message;
    } finally {
      busy = false;
      paint();
    }
  }

  async function loadUsage() {
    if (busy || st.missing) return;
    busy = true;
    paint();
    msg.textContent = "Loading usage…";
    try {
      const { users, capped } = await call(url("/usage"));
      list.replaceChildren(...users.map((u) => h("li", {}, UUID.test(u.id) ? h("a", { href: adminURL(`/entities/${u.id}/edit`), target: "_blank", rel: "noopener", text: u.name || "Untitled" }) : u.name, ` ${u.type}`)));
      msg.textContent = usageSummary(users.length, capped);
    } catch (err) {
      msg.textContent = err.message;
    } finally {
      busy = false;
      paint();
    }
  }

  paint();
  if (!st.missing) loadProps();
  else if (st.valid) {
    msg.textContent = "Checking the component…";
    loadBlock(base, st.id)
      .then((b) => {
        st.name = b.name;
        st.missing = false;
        blocks.push({ id: st.id, name: b.name });
        msg.textContent = "";
        return loadProps();
      })
      .catch(() => {
        msg.textContent = "";
      })
      .finally(paint);
  }
  const card = h("div", { class: "hm-bs-compcard" }, h("div", { class: "hm-bs-compcard__row" }, ico || null, head), h("div", { class: "hm-bs-compcard__row" }, edit, detach, reset, use), msg, list);
  return h("div", { class: "hm-bs-content hm-bs-ref" }, card, props);
}

/**
 * mountReuse(root, {reuse, entity, kinds, csrf, getDoc, getSelected, run, select, announce, repaint}) -> {nodes, refresh}
 * run(ops, opts) commits one history entry (false when refused); repaint() redraws the palette groups.
 * nodes(item) resolves the nodes a template or block inserts; refresh() follows the selection.
 */
export function mountReuse(root, { reuse, kinds, csrf, getDoc, getSelected, run, select, announce, repaint }) {
  const urls = reuse.urls;
  const post = (url, body) => call(url, { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf() }, body: JSON.stringify(body) });

  const status = h("p", { class: "hm-muted hm-bs-reuse__s", role: "status" });
  const say = (msg) => {
    status.textContent = msg;
  };
  const bSel = actButton("Save as template…", { onclick: () => open("tpl-sel") });
  const bPage = actButton("Save page as template…", { onclick: () => open("tpl-page") });
  const bBlk = actButton("Make component…", { onclick: () => open("blk") });
  const note = wantsSlot(reuse) && h("p", { class: "hm-muted", role: "note", text: `Place the Content slot once: it marks where the ${reuse.slot === "archive" ? "list of posts" : "page content"} goes.` });
  root.append(h("div", { class: "hm-bs-reuse" }, h("div", { class: "hm-bs-reuse__row" }, bSel, bPage, bBlk), status, note));

  const ASK = {
    "tpl-sel": { title: "Save as template", label: "Template name", ok: "Save template" },
    "tpl-page": { title: "Save page as template", label: "Template name", ok: "Save template" },
  };

  /** Asks in a dialog, then saves; a failure shows in the dialog and nothing closes. "blk" opens the Make component dialog. */
  function open(m) {
    say("");
    if (m !== "blk") return ask({ ...ASK[m], onSubmit: (name) => saveTemplate(name, m === "tpl-page") });
    const doc = getDoc();
    const nodeId = getSelected();
    const candidates = propCandidates(doc, nodeId, kinds);
    return makeComponentDialog({ candidates, similarFor: (picks) => similarNodes(doc, nodeId, picks).length }, ({ name, picks, mode, replace }) =>
      mode === "copy" ? saveTemplate(name, false) : makeBlock({ name, nodeId, picks, similar: replace ? similarNodes(doc, nodeId, picks) : [] }),
    );
  }

  async function saveTemplate(name, wholePage) {
    const doc = getDoc();
    const src = wholePage ? { page: true } : templateSource(doc, getSelected());
    const t = await post(urls.saveTemplate, { name, ...src, doc });
    (reuse.templates ??= []).push({ id: t.id, name: t.name, kind: "tree" });
    repaint();
    say(`Saved template ${t.name}.`);
    announce(`Saved template ${t.name}`);
  }

  async function makeBlock({ name, nodeId, picks, similar }) {
    const b = await post(urls.makeBlock, { name, nodeId, doc: getDoc(), props: requestProps(picks) });
    const props = b.props ?? [];
    (reuse.blocks ??= []).push({ id: b.id, name: b.name, props: props.map(({ key, type, label }) => ({ key, type, label })) });
    blockCache.set(b.id, Promise.resolve({ id: b.id, name: b.name, props }));
    repaint();
    let ops;
    try {
      ops = makeBlockOps(getDoc(), nodeId, b.id);
      ops.push(...replaceSimilarOps(getDoc(), similar, b.id, picks, defaultsOf(props)));
    } catch {
      return say(`Created the component ${b.name}, but the element changed meanwhile. Add it from Components.`);
    }
    if (!run(ops, { label: "Make component" })) return;
    select(ops[1].node.id);
    say(`Saved component ${b.name}. Find it in Components.`);
    announce(`Saved component ${b.name}`);
  }

  return {
    /** The nodes a palette item inserts: a block is one ref, a template is fetched with fresh ids. */
    async nodes(item) {
      const id = item.key.slice(4);
      if (item.key.startsWith("blk:")) return [refNode(id)];
      const t = await call(`${urls.template}/${enc(id)}`);
      return t.nodes;
    },
    say,
    /** Asks for a name to save the selection as a template ("tpl-sel") or as a component ("blk"). */
    open,
    refresh() {
      const doc = getDoc();
      const sel = getSelected();
      bSel.disabled = !sel;
      bBlk.disabled = !canMakeBlock(doc, sel, kinds);
    },
  };
}
