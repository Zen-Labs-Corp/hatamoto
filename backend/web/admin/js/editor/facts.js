// The fact embed: an inline atom that stands for one field of one entry. The stored HTML is only
// the reference (<span class="hm-fact" data-fact-entry data-fact-field></span>); the value is
// filled in when the page is rendered, so the editor shows a chip and never serialises the preview.
import { Node } from "@tiptap/core";

/** A chip's text: the value last seen when it was picked, else the field path. */
export const chipLabel = (attrs) => attrs.preview || attrs.field;

export const FactEmbed = Node.create({
  name: "factEmbed",
  group: "inline",
  inline: true,
  atom: true,
  selectable: true,
  addAttributes() {
    return {
      entry: { default: "", parseHTML: (el) => el.getAttribute("data-fact-entry") || "", renderHTML: (a) => ({ "data-fact-entry": a.entry }) },
      field: { default: "", parseHTML: (el) => el.getAttribute("data-fact-field") || "", renderHTML: (a) => ({ "data-fact-field": a.field }) },
      // Editor-only: the picked value, shown in the chip and never written out.
      preview: { default: "", rendered: false },
    };
  },
  parseHTML() {
    return [{ tag: "span[data-fact-entry]", priority: 60 }];
  },
  renderHTML({ HTMLAttributes }) {
    return ["span", { class: "hm-fact", ...HTMLAttributes }];
  },
  addNodeView() {
    return ({ node }) => {
      const dom = document.createElement("span");
      dom.className = "hm-fact";
      dom.contentEditable = "false";
      const draw = (attrs) => {
        dom.title = attrs.field;
        dom.textContent = chipLabel(attrs);
      };
      draw(node.attrs);
      return {
        dom,
        update: (next) => next.type === node.type && (draw(next.attrs), true),
      };
    };
  },
});
