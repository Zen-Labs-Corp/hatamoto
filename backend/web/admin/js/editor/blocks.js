// The blog editor's own nodes: callout, FAQ, video embed, html block and the
// image with a caption. Each serialises to markup the server's sanitiser keeps
// (classes on div, figure/figcaption, an allowlisted iframe) and the public
// theme can style; FAQ blocks are what the public page turns into FAQPage.
import { Extension, Node, mergeAttributes } from "@tiptap/core";
import Image from "@tiptap/extension-image";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import { Decoration, DecorationSet } from "@tiptap/pm/view";
import { parseEmbedURL } from "@hm/editor/embed";
import { cleanPastedHTML } from "@hm/editor/paste";
import { imageNodeView, imageDetailsKeys } from "@hm/editor/kit";
import { tx } from "@hm/shelllogic";

const editorT = () => globalThis.document?.querySelector?.("[data-hm-editor-t]");

export const Callout = Node.create({
  name: "callout",
  group: "block",
  content: "block+",
  defining: true,
  parseHTML: () => [{ tag: "div.callout" }],
  renderHTML: ({ HTMLAttributes }) => ["div", mergeAttributes(HTMLAttributes, { class: "callout" }), 0],
});

export const FaqQuestion = Node.create({
  name: "faqQuestion",
  content: "inline*",
  defining: true,
  parseHTML: () => [{ tag: "h3.faq-q", priority: 60 }],
  renderHTML: () => ["h3", { class: "faq-q" }, 0],
});

export const FaqAnswer = Node.create({
  name: "faqAnswer",
  content: "block+",
  defining: true,
  parseHTML: () => [{ tag: "div.faq-a" }],
  renderHTML: () => ["div", { class: "faq-a" }, 0],
});

export const FaqItem = Node.create({
  name: "faqItem",
  content: "faqQuestion faqAnswer",
  defining: true,
  parseHTML: () => [{ tag: "div.faq-item" }],
  renderHTML: () => ["div", { class: "faq-item" }, 0],
  addKeyboardShortcuts() {
    // Enter at the end of a question moves to its answer instead of splitting it.
    return {
      Enter: ({ editor }) => {
        const { $from, empty } = editor.state.selection;
        if (!empty || $from.parent.type.name !== "faqQuestion") return false;
        if ($from.parentOffset !== $from.parent.content.size) return false;
        return editor.commands.setTextSelection($from.after() + 2);
      },
    };
  },
});

export const Faq = Node.create({
  name: "faq",
  group: "block",
  content: "faqItem+",
  defining: true,
  parseHTML: () => [{ tag: "div.faq" }],
  renderHTML: () => ["div", { class: "faq" }, 0],
});

const cutCount = (doc) => {
  let n = 0;
  doc.descendants((node) => void (node.type.name === "cut" && n++));
  return n;
};

/**
 * The cut: where an entry whose access is limited stops being public. It is the
 * publisher contract's `<hr class="hm-cut">`; one per entry, so a second insert
 * is refused and so is any change that would leave two.
 */
export const Cut = Node.create({
  name: "cut",
  group: "block",
  atom: true,
  addOptions: () => ({ onRefuse: null }),
  parseHTML: () => [{ tag: "hr.hm-cut", priority: 60 }],
  renderHTML: () => ["hr", { class: "hm-cut" }],
  addCommands() {
    return {
      // A second cut is refused: nothing is inserted and onRefuse tells the writer.
      insertCut:
        () =>
        ({ state, commands }) =>
          cutCount(state.doc) === 0 ? commands.insertContent([{ type: "cut" }, { type: "paragraph" }]) : (this.options.onRefuse?.(), true),
    };
  },
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey("cutOnce"),
        filterTransaction: (tr, state) => !tr.docChanged || cutCount(tr.doc) <= Math.max(1, cutCount(state.doc)),
      }),
    ];
  },
});

/** A YouTube or Vimeo player. Only allowlisted addresses are ever read or written. */
export const Embed = Node.create({
  name: "embed",
  group: "block",
  atom: true,
  draggable: true,
  addAttributes() {
    return { src: { default: null }, title: { default: "Video" } };
  },
  parseHTML() {
    return [
      {
        tag: "div.embed",
        getAttrs: (el) => {
          const f = el.querySelector("iframe");
          const e = f && parseEmbedURL(f.getAttribute("src") ?? "", { any: true });
          return e && e.src === f.getAttribute("src") ? { src: e.src, title: e.title } : false;
        },
      },
    ];
  },
  renderHTML({ node }) {
    const e = parseEmbedURL(node.attrs.src, { any: true });
    if (!e) return ["div", { class: "embed" }];
    return ["div", { class: "embed" }, ["iframe", { src: e.src, width: "560", height: "315", title: e.title, loading: "lazy", allowfullscreen: "true", frameborder: "0" }]];
  },
  addNodeView() {
    // The admin's CSP frames nothing but itself, so the editor shows a card; the
    // player appears on the public page and in the sandboxed preview.
    return ({ node }) => {
      const dom = document.createElement("div");
      dom.className = "embed hm-embed-card";
      dom.setAttribute("contenteditable", "false");
      const e = parseEmbedURL(node.attrs.src, { any: true });
      dom.textContent = e ? tx(editorT(), "admin.js.ed_embed_card", "{title} ({id}). It plays on the published page.", { title: e.title, id: e.id }) : tx(editorT(), "admin.js.ed_video", "Video");
      return { dom };
    };
  },
});

/**
 * Raw html the editor does not model. The source is cleaned to the sanitiser's
 * tag set (classes kept) when it is read and written, and shown as source in the
 * editor: nothing in it is ever rendered inside the admin.
 */
export const HtmlBlock = Node.create({
  name: "htmlBlock",
  group: "block",
  atom: true,
  draggable: true,
  addAttributes() {
    return { html: { default: "" } };
  },
  parseHTML() {
    return [{ tag: "div.html-block", getAttrs: (el) => ({ html: cleanPastedHTML(el.innerHTML, { verbatim: true }) }) }];
  },
  renderHTML({ node }) {
    // Built in an inert document so the markup does not load anything on the way out.
    const doc = document.implementation.createHTMLDocument("");
    const el = doc.createElement("div");
    el.className = "html-block";
    el.innerHTML = cleanPastedHTML(String(node.attrs.html ?? ""), { verbatim: true });
    return { dom: el };
  },
  addNodeView() {
    return ({ node, editor, getPos }) => {
      const dom = document.createElement("div");
      dom.className = "html-block hm-html-block";
      const label = document.createElement("label");
      label.className = "hm-field__label";
      label.textContent = tx(editorT(), "admin.js.ed_html_block_label", "HTML block (cleaned to the allowed tags when saved)");
      const area = document.createElement("textarea");
      area.className = "hm-field__control hm-html-block__src";
      area.spellcheck = false;
      area.rows = 5;
      area.value = node.attrs.html;
      area.id = `hm-html-block-${Math.random().toString(36).slice(2, 8)}`;
      label.htmlFor = area.id;
      dom.append(label, area);
      area.addEventListener("input", () => {
        const pos = getPos();
        if (typeof pos !== "number") return;
        editor.view.dispatch(editor.state.tr.setNodeMarkup(pos, undefined, { html: area.value }));
      });
      return {
        dom,
        stopEvent: (e) => e.target === area,
        ignoreMutation: () => true,
        update: (n) => n.type === node.type,
      };
    };
  },
});

/**
 * Image with an optional caption, stored as <figure><img><figcaption> when it
 * has one and as a plain <img> when not. Alt text and caption are edited from the
 * picture itself (kit.js imageNodeView): click it, then "Add alt text" or "Add caption".
 */
export const CaptionedImage = Image.extend({
  addAttributes() {
    return { ...this.parent?.(), caption: { default: "", rendered: false } };
  },
  parseHTML() {
    return [
      {
        tag: "figure",
        priority: 60,
        getAttrs: (el) => {
          const img = el.querySelector("img[src]");
          if (!img) return false;
          return { src: img.getAttribute("src"), alt: img.getAttribute("alt") ?? "", title: img.getAttribute("title"), caption: el.querySelector("figcaption")?.textContent?.trim() ?? "" };
        },
      },
      ...(this.parent?.() ?? []),
    ];
  },
  renderHTML({ node, HTMLAttributes }) {
    const img = ["img", mergeAttributes(this.options.HTMLAttributes, HTMLAttributes)];
    return node.attrs.caption ? ["figure", {}, img, ["figcaption", {}, node.attrs.caption]] : img;
  },
  addNodeView() {
    return imageNodeView("caption");
  },
  addKeyboardShortcuts() {
    return imageDetailsKeys(this.editor, this.name);
  },
});

/** Marks the top-level block holding the caret (focus mode dims the others). */
export const CurrentBlock = Extension.create({
  name: "currentBlock",
  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey("hmCurrentBlock"),
        props: {
          decorations(state) {
            const { $from } = state.selection;
            if ($from.depth < 1) return null;
            return DecorationSet.create(state.doc, [Decoration.node($from.before(1), $from.after(1), { class: "hm-be-current" })]);
          },
        },
      }),
    ];
  },
});
