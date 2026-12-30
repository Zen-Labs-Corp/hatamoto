// The Style tab's control chrome (a lazy chunk): the row every control sits in. A leading dot says whether the
// value is set here (filled), comes from elsewhere (ring) or is unset (none); a source label says where from, in
// text ("Set here", "From class .card", "Inherited from Desktop", "Custom value"); an icon button resets the value set here.
// The decision itself (rowState, sourceOf) is the pure controls.js.
import { h, actButton, chip } from "@hm/builder/dom";
import { attachScrub } from "@hm/builder/scrub";
import { tx } from "@hm/shelllogic";
import { sourceOf, probe, splitValue, joinValue, boundsFor, stepFor, stepValue, tokenOrder, tokenLabel, hexFor, loadRecent, pushRecent } from "@hm/builder/controls";

const bsT = () => globalThis.document?.querySelector?.("[data-hm-bs-t]");
/** English lowercases a property name inside a sentence; a pack's name keeps its own case (the owner exists only under a pack). */
const lowerEn = (s) => (bsT()?.dataset?.hmT ? s : s.toLowerCase());

/**
 * row({id, name, label, body, status, note, onReset, scrub}) -> {el, reset, paint(state)}.
 * name: the field's name for "Reset <name>"; label: its <label> or group label element; body: the control elements;
 * status / note: the description and error elements (the control's aria-describedby points at them).
 * scrub {get() -> number, apply(n, opts), step, bounds, short}: dragging the label sideways changes the value (1 step per
 * pixel, Shift x10, one undo step per drag); the field stays the keyboard path. short is the label's visible short form
 * ("Sz"); the full name stays its accessible name.
 * compact: elements for a one-line row with no label (the Fill row): they sit in one 28px field with the reset button at its end, the body and chip under it.
 * paint(state) takes a controls.rowState() result (with classValue) and fills the source chip.
 */
export function row({ id, name, label, body, status, note, onReset, scrub, compact = null }) {
  if (scrub) scrubLabel(label, { id, name, ...scrub });
  const dot = h("span", { class: "hm-bs-dot", "aria-hidden": "true" });
  const src = chip("", { class: "hm-bs-src", hidden: true });
  const reset = actButton("", { class: "hm-bs-reset", "aria-label": tx(bsT(), "admin.js.bs_cu_reset", "Reset {name}", { name }), "aria-describedby": `${id}-s`, onclick: onReset });
  const line = compact && h("div", { class: "hm-bs-fld hm-bs-fill" }, ...compact, reset);
  const el = compact ? h("div", { class: "hm-field hm-bs-field hm-bs-fillrow" }, line, ...body, src, status, note) : h("div", { class: "hm-field hm-bs-field" }, h("div", { class: "hm-bs-head" }, dot, label, reset), ...body, src, status, note);
  return {
    el,
    reset,
    paint(state) {
      const s = sourceOf(state);
      (line ?? dot).dataset.dot = state.dot;
      src.dataset.source = s.kind;
      src.textContent = s.text;
      src.hidden = !s.text;
      reset.hidden = state.dot !== "set";
    },
  };
}

/** An icon of the server-rendered builder icon template, cloned (a bare marker span when the template is missing). */
export const tplIcon = (name) => document.querySelector?.("template[data-hm-bs-ico]")?.content?.querySelector(`[data-ico="${name}"]`)?.cloneNode(true) ?? h("span", { "data-ico": name });

/** Shows the short form of name in label with the full name after it, visually hidden (WCAG 2.5.3 Label in Name). */
export function shortLabel(label, name, short) {
  if (!short || short === name) return;
  label.textContent = "";
  label.append(h("span", { text: short }), h("span", { class: "hm-visually-hidden", text: ` ${lowerEn(name)}` }));
}

/**
 * Makes the row's label a scrub handle. A short visible form ("Sz") is followed by the full name, visually hidden, so the
 * accessible name ("Sz font size") contains the visible text (WCAG 2.5.3 Label in Name): the visible text is not aria-hidden.
 */
function scrubLabel(label, { id, name, get, apply, step, bounds, short }) {
  label.classList.add("hm-bs-scrub");
  label.setAttribute("title", tx(bsT(), "admin.js.bs_cu_drag", "Drag to change"));
  shortLabel(label, name, short);
  attachScrub(label, { axis: "h", get, apply, step, bounds, session: `ls:${id}` });
}

let drags = 0; // slider drag sessions: one drag is one undo step (store.commit coalesce key)

/**
 * lengthControl({id, entry, name, palette, describe, apply, inline, short, scrub}) -> {el, num, sync(value, inherited)}: a token select
 * (when the key has tokens), the number field (id, so the row's label names it), a unit select and a slider, each with its own
 * accessible name ("<name> token", "<name>", "<name> unit", "<name> slider"). apply(value | null, opts) validates and commits; it
 * returns whether the value was taken. Arrow keys step by 1 (Shift 10); a slider drag shares one session key.
 * inline: the 28px scrub field of the primary rows, see inlineLength: no select and no slider, and the result also has `label`.
 */
export function lengthControl({ id, entry, name, palette, describe, apply, inline = false, short, scrub }) {
  if (inline) return inlineLength({ id, entry, name, palette, describe, apply, short, scrub });
  const p = probe(entry);
  const options = [...p.units, ...(p.auto ? ["auto"] : [])];
  let unit = p.units.includes("px") ? "px" : (p.units[0] ?? ""); // the last real unit: what a typed number gets
  let custom = null;
  let session = null;
  let shown = ""; // what an unset field shows as its placeholder (inherited or from the preset): arrow keys start from it
  const tokens = tokenOrder(entry, palette);
  const tok = tokens.length
    ? h("select", { class: "hm-field__control hm-bs-ctl hm-bs-tok", "aria-label": tx(bsT(), "admin.js.bs_cu_site_size", "{name} site size", { name }), "aria-describedby": describe }, h("option", { value: "", text: tx(bsT(), "admin.js.bs_st_custom", "Custom") }), ...tokens.map((t) => h("option", { value: t, text: tokenLabel(entry, t, palette) })))
    : null;
  const num = h("input", { id, class: "hm-field__control hm-bs-ctl hm-bs-num", type: "number", step: String(stepFor(entry, unit)), autocomplete: "off", "aria-describedby": describe });
  const sel = options.length
    ? h("select", { class: "hm-field__control hm-bs-ctl hm-bs-unit", "aria-label": tx(bsT(), "admin.js.bs_cu_unit", "{name} unit", { name }), disabled: options.length === 1 }, ...options.map((u) => h("option", { value: u, text: u })))
    : null;
  const slider = h("input", { type: "range", class: "hm-bs-slider", "aria-label": tx(bsT(), "admin.js.bs_cu_slider", "{name} slider", { name }) });
  const el = h("div", { class: "hm-bs-len" }, tok, h("div", { class: "hm-bs-len__n" }, num, sel), slider);

  const join = (n, u = unit) => joinValue({ kind: "num", num: n, unit: u });
  const fit = () => {
    num.step = String(stepFor(entry, unit));
    const b = boundsFor(entry.key, entry, unit);
    Object.assign(slider, { min: String(b.min), max: String(b.max), step: String(stepFor(entry, unit)) });
  };
  function sync(value, inherited = "") {
    const s = splitValue(entry, value);
    custom?.remove();
    custom = null;
    if (s.kind === "num" && s.num !== "" && (s.unit !== "" || p.bare)) unit = s.unit; // a bare "0" says no unit: keep the key's own
    if (tok) tok.value = s.kind === "token" ? s.token : "";
    if (s.kind === "custom" && tok) {
      custom = h("option", { value: s.raw, text: tx(bsT(), "admin.js.bs_st_custom_value", "{value} (custom)", { value: s.raw }) });
      tok.append(custom);
      tok.value = s.raw;
    }
    shown = inherited === null ? "" : String(inherited);
    num.placeholder = s.kind === "custom" && !tok ? tx(bsT(), "admin.js.bs_st_custom_value", "{value} (custom)", { value: s.raw }) : shown;
    if (sel) sel.value = s.kind === "auto" ? s.kind : options.includes(unit) ? unit : (options[0] ?? "");
    num.value = s.kind === "num" ? s.num : "";
    num.disabled = s.kind === "auto";
    fit();
    slider.value = s.kind === "num" && s.num !== "" ? s.num : slider.min;
  }

  /** The inherited / preset value as a number: a token is resolved through the palette ("space-4" -> "1rem"). */
  const shownNum = () => {
    let v = splitValue(entry, shown);
    if (v.kind === "token") v = splitValue({ ...entry, tokens: {} }, (v.token.startsWith("space-") ? palette?.space?.[v.token.slice(6)] : palette?.fs?.[v.token]) ?? "");
    return v.kind === "num" && v.num !== "" ? v : null;
  };
  /** Where an arrow key starts: the typed number, else the inherited / preset value when it is a number (its unit is taken when this key allows it), else the key's default (0, held to the slider's range). */
  const startAt = () => {
    if (num.value.trim() !== "") return Number(num.value);
    const from = shownNum();
    if (from) {
      if (from.unit !== "" || p.bare) unit = from.unit; // a bare "0" names no unit: keep this key's own
      return Number(from.num);
    }
    const b = boundsFor(entry.key, entry, unit);
    return Math.min(b.max, Math.max(b.min, 0));
  };
  tok?.addEventListener("change", () => apply(tok.value || null));
  num.addEventListener("change", () => apply(join(num.value.trim())));
  num.addEventListener("keydown", (e) => {
    if ((e.key !== "ArrowUp" && e.key !== "ArrowDown") || e.altKey || e.ctrlKey || e.metaKey) return;
    e.preventDefault();
    const from = startAt();
    if (sel) sel.value = unit;
    fit();
    const next = String(stepValue(from, e.key === "ArrowUp" ? 1 : -1, stepFor(entry, unit), e.shiftKey, boundsFor(entry.key, entry, unit)));
    num.value = next;
    apply(join(next)); // no session: each press is its own undo step
  });
  sel?.addEventListener("change", () => {
    if (sel.value === "auto") return void apply(sel.value);
    unit = sel.value;
    fit();
    if (num.value.trim() !== "") apply(join(num.value.trim()));
  });
  const drag = (final) => () => {
    session ??= `s:${id}:${++drags}`;
    apply(join(slider.value), { coalesce: session });
    if (final) session = null;
  };
  slider.addEventListener("input", drag(false));
  slider.addEventListener("change", drag(true));
  for (const ev of ["pointercancel", "blur"]) slider.addEventListener(ev, () => (session = null)); // a drag that ends without a change event
  return { el, num, sync };
}

/** A number as the displayed unit says: a space or font-size token is resolved through the palette ("space-4" -> 1rem), anything else is split as the entry reads it. */
function resolveLength(entry, palette, value) {
  const s = splitValue(entry, value);
  if (s.kind !== "token") return s;
  const t = /^space-\d+$/.test(s.token) ? palette?.space?.[s.token.slice(6)] : entry.kind === "fs" ? palette?.fs?.[s.token] : undefined;
  const r = t === undefined ? s : splitValue({ ...entry, tokens: {} }, t);
  return r.kind === "num" ? r : s;
}

/**
 * The 28px scrub field of the primary rows: a short scrub label (full name visually hidden), a text field that takes a number
 * (written in the unit shown), a token name (space-4), auto or a length with its unit, and a unit suffix when the unit is not px.
 * No token select and no slider; the full row with them stays in the section's More list. -> {el, label, num, sync(value, inherited)}.
 */
function inlineLength({ id, entry, name, palette, describe, apply, short, scrub }) {
  const p = probe(entry);
  const fallback = p.units.includes("px") ? "px" : (p.units[0] ?? "");
  let unit = fallback;
  let shown = ""; // an unset field's placeholder (inherited or from the class)
  const label = h("label", { class: "hm-field__label hm-bs-fld__lb", for: id, text: name });
  if (scrub) scrubLabel(label, { id, name, short, ...scrub });
  else shortLabel(label, name, short);
  const num = h("input", { id, class: "hm-field__control hm-bs-num hm-bs-fld__n", type: "text", inputmode: "decimal", autocomplete: "off", spellcheck: "false", "aria-describedby": describe });
  const suffix = h("span", { class: "hm-bs-fld__u", "aria-hidden": "true", hidden: true });
  const el = h("div", { class: "hm-bs-fld" }, label, num, suffix);
  const plain = /^-?(\d+\.?\d*|\.\d+)$/;
  const text = (s) => (s.kind === "num" ? s.num : s.kind === "token" ? s.token : s.kind === "auto" ? "auto" : (s.raw ?? ""));
  function sync(value, inherited = "") {
    const s = splitValue(entry, value); // a token stays a token here: its resolved number would show in a unit the field does not
    unit = s.kind === "num" && s.num !== "" && (s.unit !== "" || p.bare) ? s.unit : fallback; // the unit written next is the one shown (px without a suffix)
    shown = inherited === null ? "" : String(inherited);
    num.value = text(s);
    num.placeholder = text(resolveLength(entry, palette, shown));
    suffix.textContent = unit;
    suffix.hidden = !(s.kind === "num" && s.num !== "" && unit !== "" && unit !== "px");
  }
  num.addEventListener("change", () => {
    const t = num.value.trim();
    apply(t === "" ? null : plain.test(t) ? joinValue({ kind: "num", num: t, unit }) : t);
  });
  num.addEventListener("keydown", (e) => {
    if ((e.key !== "ArrowUp" && e.key !== "ArrowDown") || e.altKey || e.ctrlKey || e.metaKey) return;
    e.preventDefault();
    const typed = num.value.trim();
    const at = plain.test(typed) ? null : resolveLength(entry, palette, typed || shown); // a token steps from its own size, in that size's unit
    if (at?.kind === "num" && at.unit !== "" && typed !== "") unit = at.unit;
    const from = at ? Number(at.num || 0) : Number(typed);
    const next = String(stepValue(from, e.key === "ArrowUp" ? 1 : -1, stepFor(entry, unit), e.shiftKey, boundsFor(entry.key, entry, unit)));
    num.value = next;
    apply(joinValue({ kind: "num", num: next, unit })); // no session: each press is its own undo step
  });
  return { el, label, num, sync };
}

/**
 * stopSlider({name, options, apply}) -> {el, sync(value)}: a slider over an enum's ordered stops (opacity), one drag one undo step.
 * options: the stop values in order; apply(value, opts) commits one. The thumb reads as the opacity value (aria-valuetext);
 * unset, it sits at the inherited value, else at "1" (fully opaque).
 */
export function stopSlider({ name, options, apply }) {
  let session = null;
  const el = h("input", { type: "range", class: "hm-bs-slider", min: "0", max: String(options.length - 1), step: "1", "aria-label": tx(bsT(), "admin.js.bs_cu_slider", "{name} slider", { name }) });
  const text = () => el.setAttribute("aria-valuetext", options[Number(el.value)] ?? "");
  const drag = (final) => () => {
    text();
    session ??= `s:${name}:${++drags}`;
    apply(options[Number(el.value)], { coalesce: session });
    if (final) session = null;
  };
  const end = () => (session = null); // a drag that ends without a change event (cancel, blur) still closes its session
  el.addEventListener("input", drag(false));
  el.addEventListener("change", drag(true));
  el.addEventListener("pointercancel", end);
  el.addEventListener("blur", end);
  return {
    el,
    sync(value, inherited = null) {
      const at = options.indexOf(value ?? inherited);
      el.value = String(at >= 0 ? at : Math.max(0, options.indexOf("1")));
      text();
    },
  };
}

let openColour = null; // the key whose popover was open when its panel was rebuilt: the new swatch takes the focus back
const FOCUSABLE = "button:not([disabled]), input:not([disabled]):not([type=hidden]), select:not([disabled])";

/**
 * colourControl({id, entry, name, palette, describe, apply}) -> {el, hex, text, sync(own, shown), close()}: a swatch button that opens
 * a popover (the admin's .hm-popover-panel and Popover API: Esc and an outside click close it, focus returns to the
 * swatch) with the site's colours, a native colour input, a hex field and Clear. Choosing a palette colour commits its
 * token name, never its hex. Tab wraps inside the panel: the popover is non-modal, so without this Tab would walk
 * out of it and leave it open behind the field. Colours reach the DOM only through the --hm-bs-sw custom property (CSSOM).
 * Palette colours show their plain names (Brand, Text...); an unset swatch says "None" on a checker; the last six custom colours
 * of this user are offered again; onEditSiteColours (owners only) adds an "Edit site colours" button.
 * sync(own, shown): own is the value set here, shown what to paint when it is unset (inherited or preset).
 */
export function colourControl({ id, entry, name, palette, describe, apply, user = "", onEditSiteColours = null }) {
  const popId = `hm-bs-pop${id}`;
  let session = null;
  const paintSw = (node, css) => (css ? node.style.setProperty("--hm-bs-sw", css) : node.style.removeProperty("--hm-bs-sw"));
  const swatch = h("button", { type: "button", id, class: "hm-bs-swatch", popovertarget: popId, "aria-expanded": "false", "aria-describedby": describe }, h("span", { class: "hm-bs-none", "aria-hidden": "true", text: tx(bsT(), "admin.js.bs_st_none", "None") }));
  const err = h("p", { class: "hm-bs-err", id: `${id}-pe`, hidden: true, text: tx(bsT(), "admin.js.bs_st_err_color", "Use a palette colour or a hex value like #1e293b.") });
  const hex = h("input", { type: "text", class: "hm-field__control hm-bs-ctl hm-bs-hex", autocomplete: "off", spellcheck: "false", placeholder: "#rrggbb", "aria-label": tx(bsT(), "admin.js.bs_cu_hex", "Hex colour"), "aria-describedby": `${id}-pe` });
  const native = h("input", { type: "color", class: "hm-bs-native", "aria-label": tx(bsT(), "admin.js.bs_cu_custom_colour", "Custom colour") });
  const clear = actButton(tx(bsT(), "admin.js.bs_cu_clear", "Clear"));
  const recentList = h("div", { class: "hm-bs-recent__l" });
  const recent = h("div", { class: "hm-bs-recent", hidden: true }, h("p", { class: "hm-bs-pal__t", text: tx(bsT(), "admin.js.bs_cu_recent", "Recent") }), recentList);
  const paintRecent = () => {
    const list = loadRecent(user);
    recent.hidden = !list.length;
    recentList.replaceChildren(
      ...list.map((c) => {
        const b = h("button", { type: "button", class: "hm-bs-copt hm-bs-copt--sw", "aria-label": tx(bsT(), "admin.js.bs_cu_recent_colour", "Recent colour {colour}", { colour: c }), title: c });
        paintSw(b, c);
        b.addEventListener("click", () => take(c) && close());
        return b;
      }),
    );
  };
  const remember = (v) => /^#[0-9a-f]{3,8}$/i.test(v ?? "") && (pushRecent(user, v), paintRecent());
  const site = onEditSiteColours ? actButton(tx(bsT(), "admin.js.bs_cu_edit_site_colours", "Edit site colours"), { class: "hm-bs-site", onclick: () => (close(), onEditSiteColours()) }) : null;
  const noneLabel = h("span", { class: "hm-bs-none-l hm-muted", text: tx(bsT(), "admin.js.bs_st_none", "None") });
  const text = h("span", { class: "hm-bs-colour__t", "aria-hidden": "true" }); // the swatch's colour or token name, for a one-line row (the swatch button names it for a screen reader)
  text.addEventListener("click", () => swatch.click());
  const opts = palette.colors.map((c) => {
    const dot = h("span", { class: "hm-bs-sw", "aria-hidden": "true" });
    paintSw(dot, c.hex || c.css);
    return { c, b: h("button", { type: "button", class: "hm-bs-copt", "aria-pressed": "false", title: `${c.label ?? c.name} ${c.hex}`.trim() }, dot, h("span", { text: c.label ?? c.name }), h("span", { class: "hm-muted", text: c.hex })) };
  });
  const panel = h("div", { class: "hm-popover-panel", id: popId, popover: "auto", role: "dialog", "aria-label": tx(bsT(), "admin.js.bs_cu_colour_dialog", "{name} colour", { name }) },
    h("div", { class: "hm-popover-panel__body" },
      h("p", { class: "hm-bs-pal__t", text: tx(bsT(), "admin.js.bs_cu_site_colours", "Site colours") }),
      h("div", { class: "hm-bs-copts" }, ...opts.map((o) => o.b)),
      recent,
      h("label", { class: "hm-bs-custom" }, h("span", { text: tx(bsT(), "admin.js.bs_st_custom", "Custom") }), noneLabel, native),
      hex, err, clear, site));
  const el = h("div", { class: "hm-bs-colour" }, swatch, panel);

  let current = null; // the value set here, for Clear
  const close = () => panel.matches(":popover-open") && panel.hidePopover();
  const take = (v, opt) => {
    const ok = apply(v, opt);
    err.hidden = ok || v === null;
    return ok;
  };
  function sync(own, shown) {
    current = own;
    const v = own ?? shown ?? null;
    const token = v !== null && Object.hasOwn(entry.tokens ?? {}, v) ? v : null;
    const resolved = token ? (palette.colors.find((c) => c.name === token)?.hex ?? "") : (v ?? "");
    paintSw(swatch, resolved || null);
    text.textContent = v === null ? tx(bsT(), "admin.js.bs_st_none", "None") : token ? (palette.colors.find((c) => c.name === token)?.label ?? token) : (resolved || v);
    text.toggleAttribute("data-none", v === null);
    swatch.toggleAttribute("data-empty", !resolved);
    swatch.toggleAttribute("data-none", v === null); // the word None is shown only when the name says so too
    const colour = v === null ? "" : token ? (palette.colors.find((c) => c.name === token)?.label ?? token) : tx(bsT(), "admin.js.bs_cu_custom", "custom");
    swatch.setAttribute("aria-label", v === null ? tx(bsT(), "admin.js.bs_cu_aria_none", "{name}, None, not set", { name }) : own === null ? tx(bsT(), "admin.js.bs_cu_aria_inherited", "{name}, {colour}, {value}, inherited", { name, colour, value: resolved || v }) : tx(bsT(), "admin.js.bs_cu_aria_set", "{name}, {colour}, {value}", { name, colour, value: resolved || v }));
    for (const { c, b } of opts) b.setAttribute("aria-pressed", String(own === c.name));
    native.value = hexFor(v, palette) || "#000000";
    native.toggleAttribute("data-empty", own === null || !!token);
    noneLabel.hidden = !(own === null || !!token);
    paintRecent();
    if (document.activeElement !== hex) hex.value = own !== null && !token ? own : resolved;
  }

  for (const { c, b } of opts)
    b.addEventListener("click", () => {
      if (take(c.name)) close();
    });
  const drag = (final) => () => {
    session ??= `s:${id}:${++drags}`;
    take(native.value, { coalesce: session });
    if (final) (session = null), remember(native.value);
  };
  native.addEventListener("input", drag(false));
  native.addEventListener("change", drag(true));
  for (const ev of ["pointercancel", "blur"]) native.addEventListener(ev, () => (session = null));
  hex.addEventListener("change", () => take(hex.value.trim().toLowerCase() || null) && remember(hex.value.trim().toLowerCase()));
  clear.addEventListener("click", () => {
    if (current === null || take(null)) close(); // nothing set here: nothing to commit (no empty undo step)
  });
  panel.addEventListener("keydown", (e) => {
    if (e.key !== "Tab") return;
    const f = [...panel.querySelectorAll(FOCUSABLE)].filter((x) => !x.closest("[hidden]"));
    const [first, last] = [f[0], f.at(-1)];
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  });
  panel.addEventListener("toggle", (e) => (openColour = e.newState === "open" ? entry.key : null));
  if (openColour === entry.key)
    queueMicrotask(() => {
      if (swatch.isConnected && (!document.activeElement || document.activeElement === document.body)) swatch.focus();
      openColour = null;
    });
  return { el, hex, text, sync, close };
}
