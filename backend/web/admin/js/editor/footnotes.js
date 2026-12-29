// Footnotes. The inline markers (footnoteRef) are the single source of truth: they hold the
// number and the note. The end list (footnotes) is derived from them by FootnoteSync, which
// keeps exactly one list at the end of the document, removes it when no marker is left and
// renumbers by marker order. Markup comes from longform.js and equals the server fixtures.
// Pasted footnotes may lose their ids if paste.js strips them (that file is not changed here).
import { Node, Extension } from "@tiptap/core";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import { footnoteRefSpec, footnotesSpec, numberNotes, CLASSES } from "@hm/editor/longform";
import { tx } from "@hm/shelllogic";

const editorT = () => globalThis.document?.querySelector?.("[data-hm-editor-t]");

const sameList = (a, b) => a.length === b.length && a.every((v, i) => v === b[i]);

/** Note text of an <li>: its text without the back link, trimmed. */
export function noteText(li) {
  let out = "";
  for (const child of li.childNodes ?? []) {
    if (child.nodeType === 1 && String(child.className ?? "").split(/\s+/).includes(CLASSES.fnBack)) continue;
    out += child.textContent ?? "";
  }
  return out.trim();
}

/**
 * True when nothing but empty paragraphs follows the top-level child at index. The editor keeps an
 * empty paragraph after a last block it cannot type in (the trailing-node rule), and the list is
 * still "at the end" with it there; treating it as moved would make the two rules undo each other forever.
 */
export function onlyEmptyParagraphsAfter(doc, index) {
  for (let i = index + 1; i < doc.childCount; i++) {
    const n = doc.child(i);
    if (n.type.name !== "paragraph" || n.content.size) return false;
  }
  return true;
}

/** The top element of a parsed fragment (works on detached trees). */
function rootOf(el) {
  let n = el;
  while (n.parentNode) n = n.parentNode;
  return n;
}

/**
 * What the document should hold, given the marker notes in order and the lists found.
 * lists: [{ items: string[], atEnd: boolean }]. Returns the numbered refs, the items and
 * whether the existing lists already are the one correct list (nothing to change).
 */
export function deriveFootnotes(notes, lists) {
  const refs = numberNotes(notes);
  const items = notes.slice();
  if (!refs.length) return { refs, items, ok: lists.length === 0 };
  const ok = lists.length === 1 && lists[0].atEnd && sameList(lists[0].items, items);
  return { refs, items, ok };
}

/**
 * How to bring the lists in line: "keep" (nothing), "update" (one list already last: rewrite its
 * items in place, so no node is removed and no trailing empty paragraph is added) or "rebuild"
 * (several, misplaced or no list: remove them and insert one before the trailing empty paragraphs).
 */
export function footnoteListPlan(want, lists) {
  if (want.ok) return "keep";
  if (want.refs.length && lists.length === 1 && lists[0].atEnd) return "update";
  return "rebuild";
}

/** Position to insert the end list at: before the run of empty paragraphs closing the document. */
export function endListPosition(doc) {
  let pos = doc.content.size;
  for (let i = doc.childCount - 1; i >= 0; i--) {
    const n = doc.child(i);
    if (n.type.name !== "paragraph" || n.content.size) break;
    pos -= n.nodeSize;
  }
  return pos;
}

export const FootnoteRef = Node.create({
  name: "footnoteRef",
  group: "inline",
  inline: true,
  atom: true,
  selectable: true,
  addAttributes() {
    return { n: { default: 1, rendered: false }, note: { default: "", rendered: false } };
  },
  parseHTML() {
    return [
      {
        tag: `sup.${CLASSES.fnRef}`,
        priority: 60,
        getAttrs: (el) => {
          const n = Number(el.textContent.trim()) || 1;
          const li = rootOf(el).querySelector?.(`li#fn-${n}`);
          return { n, note: li ? noteText(li) : "" };
        },
      },
    ];
  },
  renderHTML({ node }) {
    return footnoteRefSpec(node.attrs.n);
  },
});

export const Footnotes = Node.create({
  name: "footnotes",
  group: "block",
  atom: true,
  selectable: false,
  addAttributes() {
    return { items: { default: [], rendered: false } };
  },
  parseHTML() {
    return [
      {
        tag: `ol.${CLASSES.footnotes}`,
        priority: 60,
        getAttrs: (el) => ({ items: [...el.querySelectorAll(":scope > li")].map(noteText) }),
      },
    ];
  },
  renderHTML({ node }) {
    return footnotesSpec(node.attrs.items);
  },
  addNodeView() {
    return ({ node, editor }) => {
      let current = node;
      const dom = document.createElement("ol");
      dom.className = "hm-ed__footnotes";
      dom.setAttribute("contenteditable", "false");
      const setNote = (index, value) => {
        let i = 0;
        let tr = editor.state.tr;
        editor.state.doc.descendants((n, pos) => {
          if (n.type.name !== "footnoteRef") return;
          if (i++ === index) tr = tr.setNodeMarkup(pos, undefined, { ...n.attrs, note: value });
        });
        if (tr.docChanged) editor.view.dispatch(tr);
      };
      const build = () => {
        dom.replaceChildren();
        current.attrs.items.forEach((text, i) => {
          const li = document.createElement("li");
          li.className = "hm-ed__footnote";
          const input = document.createElement("input");
          input.type = "text";
          input.className = "hm-field__control";
          input.value = text;
          input.placeholder = tx(editorT(), "admin.js.ed_fn_placeholder", "Footnote text");
          input.setAttribute("aria-label", tx(editorT(), "admin.js.ed_fn_aria", "Footnote {n} text", { n: i + 1 }));
          input.addEventListener("input", () => setNote(i, input.value));
          li.append(input);
          dom.append(li);
        });
      };
      build();
      return {
        dom,
        stopEvent: (e) => e.target instanceof HTMLInputElement,
        ignoreMutation: () => true,
        update: (n) => {
          if (n.type !== current.type) return false;
          const count = current.attrs.items.length;
          current = n;
          if (n.attrs.items.length !== count) build();
          else
            dom.querySelectorAll("input").forEach((input, i) => {
              if (document.activeElement !== input) input.value = n.attrs.items[i] ?? "";
            });
          return true;
        },
      };
    };
  },
});

/** Renumber the markers and regenerate the end list after every document change. */
export const FootnoteSync = Extension.create({
  name: "footnoteSync",
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey("hmFootnotes"),
        appendTransaction(trs, _old, state) {
          if (!trs.some((t) => t.docChanged)) return null;
          const refs = [];
          const lists = [];
          state.doc.descendants((node, pos, parent, index) => {
            if (node.type.name === "footnoteRef") refs.push({ node, pos });
            else if (node.type.name === "footnotes") lists.push({ node, pos, atEnd: parent === state.doc && onlyEmptyParagraphsAfter(state.doc, index) });
            return node.type.name !== "footnotes";
          });
          const want = deriveFootnotes(refs.map((r) => r.node.attrs.note), lists.map((l) => ({ items: l.node.attrs.items, atEnd: l.atEnd })));
          const stale = refs.filter((r, i) => r.node.attrs.n !== want.refs[i].n);
          if (!stale.length && want.ok) return null;
          const tr = state.tr;
          for (const r of stale) tr.setNodeMarkup(r.pos, undefined, { ...r.node.attrs, n: want.refs[refs.indexOf(r)].n });
          const plan = footnoteListPlan(want, lists.map((l) => ({ atEnd: l.atEnd })));
          if (plan === "update") {
            tr.setNodeMarkup(lists[0].pos, undefined, { ...lists[0].node.attrs, items: want.items });
          } else if (plan === "rebuild") {
            // Delete from the end so earlier positions stay valid, then add the one list.
            for (const l of lists.slice().reverse()) tr.delete(l.pos, l.pos + l.node.nodeSize);
            if (refs.length) tr.insert(endListPosition(tr.doc), state.schema.nodes.footnotes.create({ items: want.items }));
          }
          return tr.setMeta("addToHistory", false);
        },
      }),
    ];
  },
});

export function insertFootnote(editor, note = "") {
  return editor.chain().focus().insertContent({ type: "footnoteRef", attrs: { note } }).run();
}
