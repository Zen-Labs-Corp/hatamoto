import { tx } from "@hm/shelllogic";

const fdT = () => globalThis.document?.querySelector?.("[data-hm-fd-t]");

// "Form check": what a form usually needs before it goes live, as a short list of
// {id, label, ok, hint}. Text is read from the page's forms owner element (tx); a hint says what to do when ok is false.

const isInput = (f) => f.type !== "heading" && f.type !== "paragraph" && f.type !== "divider";

export function formCheck(doc) {
  const fields = doc.fields ?? [];
  const s = doc.settings ?? {};
  const names = fields.filter((f) => isInput(f) && f.name).map((f) => f.name);
  const dup = names.length !== new Set(names).size;
  return [
    { id: "email", label: tx(fdT(), "admin.js.fd_check_email", "Has an email field"), ok: fields.some((f) => f.type === "email"), hint: tx(fdT(), "admin.js.fd_check_email_hint", "Add an Email field so you can reply.") },
    { id: "spam", label: tx(fdT(), "admin.js.fd_check_spam", "Spam protection is on"), ok: !!s.enable_captcha, hint: tx(fdT(), "admin.js.fd_check_spam_hint", "Turn on spam protection in Settings.") },
    { id: "notify", label: tx(fdT(), "admin.js.fd_check_notify", "Someone is notified"), ok: typeof s.notify_email === "string" && s.notify_email.trim() !== "", hint: tx(fdT(), "admin.js.fd_check_notify_hint", "Enter an address to notify in Settings.") },
    { id: "names", label: tx(fdT(), "admin.js.fd_check_names", "Every field name is unique"), ok: !dup, hint: tx(fdT(), "admin.js.fd_check_names_hint", "Two fields share a name; rename one.") },
    { id: "replyto", label: tx(fdT(), "admin.js.fd_check_replyto", "Reply-To is an email field"), ok: !s.notify_reply_to || fields.some((f) => f.type === "email" && f.name === s.notify_reply_to), hint: tx(fdT(), "admin.js.fd_check_replyto_hint", "The Reply-To field was renamed or removed; choose it again in Settings.") },
    // Stored answers are personal data: when they are kept, ask for consent.
    { id: "consent", label: tx(fdT(), "admin.js.fd_check_consent", "Asks for consent when answers are stored"), ok: !!s.store_off || fields.some((f) => f.type === "consent"), hint: tx(fdT(), "admin.js.fd_check_consent_hint", "Add a Consent field: answers are stored.") },
  ];
}
