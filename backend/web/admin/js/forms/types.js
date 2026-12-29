// The field types the designer offers, in palette order: label, hint, palette group, icon key, `fresh`
// (the palette shows a New badge) and the family a field can be switched within. The keys are form.FieldType* (backend/internal/form/model.go);
// icon keys are names of the server's icon set. The hints are read from the page's forms owner element (tx); the labels stay English data (they are saved with a new field).

import { tx } from "@hm/shelllogic";

const fdT = () => globalThis.document?.querySelector?.("[data-hm-fd-t]");

export const GROUP_ORDER = ["fields", "choices", "layout", "advanced"];

export const TYPES = {
  text: { label: "Short text", hint: tx(fdT(), "admin.js.fd_hint_text", "One line: a name, a subject"), group: "fields", icon: "pen", family: "input" },
  email: { label: "Email", hint: tx(fdT(), "admin.js.fd_hint_email", "An email address, checked"), group: "fields", icon: "mail", family: "input" },
  phone: { label: "Phone", hint: tx(fdT(), "admin.js.fd_hint_phone", "A phone number"), group: "fields", icon: "smartphone", family: "input" },
  textarea: { label: "Long text", hint: tx(fdT(), "admin.js.fd_hint_textarea", "Several lines: a message"), group: "fields", icon: "file-text", family: "input" },
  url: { label: "Website", hint: tx(fdT(), "admin.js.fd_hint_url", "A link starting with http"), group: "fields", icon: "link", family: "input" },
  number: { label: "Number", hint: tx(fdT(), "admin.js.fd_hint_number", "A number, with an optional range"), group: "fields", icon: "list-ordered", family: "input" },
  date: { label: "Date", hint: tx(fdT(), "admin.js.fd_hint_date", "A calendar date"), group: "fields", icon: "calendar", family: "input" },
  select: { label: "Dropdown", hint: tx(fdT(), "admin.js.fd_hint_select", "Pick one from a list"), group: "choices", icon: "chevron-down", family: "choice" },
  radio: { label: "Single choice", hint: tx(fdT(), "admin.js.fd_hint_radio", "Pick one, all options visible"), group: "choices", icon: "list", family: "choice" },
  checkbox: { label: "Checkboxes", hint: tx(fdT(), "admin.js.fd_hint_checkbox", "Pick any number of options"), group: "choices", icon: "check-circle", family: "choice" },
  consent: { label: "Consent", hint: tx(fdT(), "admin.js.fd_hint_consent", "A box the visitor must tick"), group: "choices", icon: "shield-check", family: "consent", fresh: true },
  heading: { label: "Heading", hint: tx(fdT(), "admin.js.fd_hint_heading", "A title between fields"), group: "layout", icon: "heading", family: "text-block", fresh: true },
  paragraph: { label: "Text block", hint: tx(fdT(), "admin.js.fd_hint_paragraph", "A few lines of explanation"), group: "layout", icon: "align-left", family: "text-block", fresh: true },
  divider: { label: "Divider", hint: tx(fdT(), "admin.js.fd_hint_divider", "A line between sections"), group: "layout", icon: "minus", family: "divider", fresh: true },
  file: { label: "File upload", hint: tx(fdT(), "admin.js.fd_hint_file", "One upload per field"), group: "advanced", icon: "upload", family: "file", fresh: true },
  hidden: { label: "Hidden value", hint: tx(fdT(), "admin.js.fd_hint_hidden", "Filled in for you, not shown"), group: "advanced", icon: "eye-off", family: "hidden", fresh: true },
};

/** The type's name as shown (palette, inspector, aria); TYPES[t].label stays the English default a new field is saved with. */
export function typeLabel(type) {
  switch (type) {
    case "text": return tx(fdT(), "admin.js.fd_type_text", "Short text");
    case "email": return tx(fdT(), "admin.js.fd_type_email", "Email");
    case "phone": return tx(fdT(), "admin.js.fd_type_phone", "Phone");
    case "textarea": return tx(fdT(), "admin.js.fd_type_textarea", "Long text");
    case "url": return tx(fdT(), "admin.js.fd_type_url", "Website");
    case "number": return tx(fdT(), "admin.js.fd_type_number", "Number");
    case "date": return tx(fdT(), "admin.js.fd_type_date", "Date");
    case "select": return tx(fdT(), "admin.js.fd_type_select", "Dropdown");
    case "radio": return tx(fdT(), "admin.js.fd_type_radio", "Single choice");
    case "checkbox": return tx(fdT(), "admin.js.fd_type_checkbox", "Checkboxes");
    case "consent": return tx(fdT(), "admin.js.fd_type_consent", "Consent");
    case "heading": return tx(fdT(), "admin.js.fd_type_heading", "Heading");
    case "paragraph": return tx(fdT(), "admin.js.fd_type_paragraph", "Text block");
    case "divider": return tx(fdT(), "admin.js.fd_type_divider", "Divider");
    case "file": return tx(fdT(), "admin.js.fd_type_file", "File upload");
    case "hidden": return tx(fdT(), "admin.js.fd_type_hidden", "Hidden value");
    default: return undefined;
  }
}

/** The types a field of this type can be switched to without losing its answer shape (itself included). */
export const compatible = (type) => Object.keys(TYPES).filter((t) => TYPES[t].family === TYPES[type].family);

/** Display-only types: no answer, no name. */
export const isLayout = (type) => TYPES[type]?.group === "layout";

/** The largest upload a field takes when it sets none, in MB (form.DefaultFileMaxMB). */
export const DEFAULT_FILE_MB = 10;

/** The line under a file tile: the allowed extensions and the size limit, e.g. ".pdf, .docx · up to 10 MB". */
export function fileHint(f) {
  const accept = (f.validation?.accept ?? []).map((e) => `.${e}`).join(", ");
  const mb = f.validation?.max_mb ?? DEFAULT_FILE_MB;
  return accept ? tx(fdT(), "admin.js.fd_file_hint", "{types} · up to {mb} MB", { types: accept, mb }) : tx(fdT(), "admin.js.fd_file_hint_none", "No file types chosen · up to {mb} MB", { mb });
}
