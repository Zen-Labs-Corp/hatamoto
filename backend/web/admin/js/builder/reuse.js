// Reuse in the builder screen (a lazy chunk: first paint only needs reusecore.js): the palette's Patterns and Components groups
// (boot data, no fetch until one is inserted), the actions under the palette
// (save a selection or the page as a template, make a component from a selection) and component/part
// mode. The ops come from reuseops.js; every action is one commit, so one undo step.
// Names are asked in a small dialog (savedialog.js, no prompt()), server ids are only ever put in URLs.
import { adminURL } from "@hm/adminpath";
import { tx, txn } from "@hm/shelllogic";
import { h, actButton, switchRow } from "@hm/builder/dom";
import { canMakeBlock, detachOps, makeBlockOps, refNode, templateSource } from "@hm/builder/reuseops";
import { locate } from "@hm/builder/store";
import { UUID, refState, wantsSlot } from "@hm/builder/reusecore";
import { refName } from "@hm/builder/kindnames";
import { ask } from "@hm/builder/savedialog";
import { makeComponentDialog } from "@hm/builder/componentdialog";
import { PROPS, defaultsOf, detachURL, hasOverrides, resetOps, setValueOps, propCandidates, replaceSimilarOps, requestProps, similarNodes } from "@hm/builder/componentops";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");

const enc = encodeURIComponent;

/** Component replies by block id ({id, name, nodes?, props with defaults}), filled when one is made or first read. */
export const blockCache = new Map();

/** A JSON request to the admin: the parsed body, or an Error with the server's own message. */
async function call(url, init = {}) {
  const res = await fetch(url, { credentials: "same-origin", ...init });
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.error || tx(bsT(), "admin.js.bs_call_failed", "That did not work. Try again."));
  return body;
}

/** The usage line: "Used on 1 page", "Used on 3 pages", "Used on 200+ pages", "Not used on any page yet". */
export const usageSummary = (n, capped) => (n === 0 ? tx(bsT(), "admin.js.bs_used_none", "Not used on any page yet") : capped ? tx(bsT(), "admin.js.bs_used_on_capped", "Used on {n}+ pages", { n }) : txn(bsT(), "admin.js.bs_used_on_n", n, "Used on {n} pages", "Used on {n} page"));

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
  const edit = h("a", { target: "_blank", rel: "noopener", "aria-label": tx(bsT(), "admin.js.bs_ref_edit_aria", "Edit component (opens in a new tab)"), text: tx(bsT(), "admin.js.bs_ref_edit", "Edit component") });
  const detach = actButton(tx(bsT(), "admin.js.bs_ref_detach", "Detach"), { onclick: () => doDetach() });
  const reset = actButton(tx(bsT(), "admin.js.bs_ref_reset", "Reset"), { onclick: () => doReset(), "aria-label": tx(bsT(), "admin.js.bs_ref_reset_aria", "Reset to the component's values") });
  const use = actButton(tx(bsT(), "admin.js.bs_ref_where", "Where is it used?"), { onclick: () => loadUsage() });
  const list = h("ul", { class: "hm-bs-usage" });
  const props = h("section", { class: "hm-bs-compprops", "aria-label": tx(bsT(), "admin.js.bs_ref_props", "Props") });
  const ico = document.querySelector?.("template[data-hm-bs-ico]")?.content?.querySelector('[data-ico="component"]')?.cloneNode(true);
  const url = (tail = "") => `${base}/${enc(st.id)}${tail}`;

  function paint() {
    head.textContent = st.missing ? tx(bsT(), "admin.js.bs_ref_missing", "Missing component. It was deleted, or it is not a component. Remove this element or add another component.") : refName(st.name);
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
    const set = (v, coalesce) => commit(setValueOps(current(), def.key, v, def.default), { label: tx(bsT(), "admin.js.bs_hl_change", "Change {prop}", { prop: label }), coalesce }) && paint();
    if (def.type === "toggle") {
      const sw = switchRow(id, tx(bsT(), "admin.js.bs_ref_prop_shown", "{label}: shown", { label }), { checked: !!value, onchange: (e) => set(e.target.checked, false) });
      return h("div", { class: "hm-field hm-bs-field", "data-prop": def.key }, sw.label);
    }
    const input = h("input", { id, class: "hm-field__control", type: def.type === "text" ? "text" : "url", value, oninput: (e) => set(e.target.value, true) });
    return h("div", { class: "hm-field hm-bs-field", "data-prop": def.key }, h("label", { class: "hm-field__label", for: id, text: label }), def.type === "image" && h("p", { class: "hm-muted", text: tx(bsT(), "admin.js.bs_ref_image_address", "Image address") }), input);
  }

  function paintProps() {
    props.replaceChildren(
      h("h3", { class: "hm-bs-pal__t", text: tx(bsT(), "admin.js.bs_ref_props", "Props") }),
      ...(defs.length ? [...defs.map(field), note(tx(bsT(), "admin.js.bs_ref_props_note", "Only these change per use. Everything else follows the master."))] : [note(tx(bsT(), "admin.js.bs_ref_no_props", "This component has no props. Edit the master to change every use."))]),
    );
  }

  function loadProps() {
    props.replaceChildren(h("h3", { class: "hm-bs-pal__t", text: tx(bsT(), "admin.js.bs_ref_props", "Props") }), note(tx(bsT(), "admin.js.bs_ref_loading_props", "Loading props…")));
    return loadBlock(base, st.id, true)
      .then((b) => {
        defs = b.props ?? [];
        paintProps();
      })
      .catch((err) => props.replaceChildren(h("h3", { class: "hm-bs-pal__t", text: tx(bsT(), "admin.js.bs_ref_props", "Props") }), note(err.message, "alert")));
  }

  function doReset() {
    if (busy || st.missing || !commit(resetOps(node.id), { label: tx(bsT(), "admin.js.bs_hl_reset_component", "Reset component") })) return;
    announce(tx(bsT(), "admin.js.bs_ref_reset_done", "Reset {name}", { name: st.name }));
    if (defs) paintProps();
    paint();
  }

  async function doDetach() {
    if (busy || st.missing) return;
    busy = true;
    paint();
    msg.textContent = tx(bsT(), "admin.js.bs_ref_detaching", "Detaching…");
    try {
      const { nodes } = await call(detachURL(reuse.urls, st.id), { method: "POST", headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf() }, body: JSON.stringify({ props: current().p?.[PROPS] ?? {} }) });
      if (commit(detachOps(getDoc(), node.id, nodes), { label: tx(bsT(), "admin.js.bs_hl_detach_component", "Detach component") })) {
        select(nodes[0]?.id ?? null);
        announce(tx(bsT(), "admin.js.bs_ref_detached", "Detached {name}", { name: st.name }));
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
    msg.textContent = tx(bsT(), "admin.js.bs_ref_loading_usage", "Loading usage…");
    try {
      const { users, capped } = await call(url("/usage"));
      list.replaceChildren(...users.map((u) => h("li", {}, UUID.test(u.id) ? h("a", { href: adminURL(`/entities/${u.id}/edit`), target: "_blank", rel: "noopener", text: u.name || tx(bsT(), "admin.js.bs_untitled", "Untitled") }) : u.name, ` ${u.type}`)));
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
    msg.textContent = tx(bsT(), "admin.js.bs_ref_checking", "Checking the component…");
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
  const bSel = actButton(tx(bsT(), "admin.js.bs_save_template", "Save as template…"), { onclick: () => open("tpl-sel") });
  const bPage = actButton(tx(bsT(), "admin.js.bs_save_page_template", "Save page as template…"), { onclick: () => open("tpl-page") });
  const bBlk = actButton(tx(bsT(), "admin.js.bs_make_component", "Make component…"), { onclick: () => open("blk") });
  const note = wantsSlot(reuse) && h("p", { class: "hm-muted", role: "note", text: reuse.slot === "archive" ? tx(bsT(), "admin.js.bs_slot_note_archive", "Place the Content slot once: it marks where the list of posts goes.") : tx(bsT(), "admin.js.bs_slot_note_page", "Place the Content slot once: it marks where the page content goes.") });
  root.append(h("div", { class: "hm-bs-reuse" }, h("div", { class: "hm-bs-reuse__row" }, bSel, bPage, bBlk), status, note));

  const ASK = {
    "tpl-sel": { title: tx(bsT(), "admin.js.bs_tpl_sel_title", "Save as template"), label: tx(bsT(), "admin.js.bs_tpl_name", "Template name"), ok: tx(bsT(), "admin.js.bs_save_template_btn", "Save template") },
    "tpl-page": { title: tx(bsT(), "admin.js.bs_tpl_page_title", "Save page as template"), label: tx(bsT(), "admin.js.bs_tpl_name", "Template name"), ok: tx(bsT(), "admin.js.bs_save_template_btn", "Save template") },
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
    say(tx(bsT(), "admin.js.bs_tpl_saved_status", "Saved template {name}.", { name: t.name }));
    announce(tx(bsT(), "admin.js.bs_tpl_saved", "Saved template {name}", { name: t.name }));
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
      return say(tx(bsT(), "admin.js.bs_comp_created_changed", "Created the component {name}, but the element changed meanwhile. Add it from Components.", { name: b.name }));
    }
    if (!run(ops, { label: tx(bsT(), "admin.js.bs_hl_make_component", "Make component") })) return;
    select(ops[1].node.id);
    say(tx(bsT(), "admin.js.bs_comp_saved_status", "Saved component {name}. Find it in Components.", { name: b.name }));
    announce(tx(bsT(), "admin.js.bs_comp_saved", "Saved component {name}", { name: b.name }));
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
