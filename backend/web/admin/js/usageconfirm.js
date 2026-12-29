// Save confirmation for an entry other pages use: the server renders the dialog; this opens it before the form posts.
// Advisory only: without script the form posts directly, and autosave (fetch) never passes through here.

/** Whether a save of an entry that live pages use needs the confirmation. */
export function needsConfirm({ live, status, submitter }) {
  if (submitter === "preview") return false;
  return live || status === "published" || submitter === "publish";
}

/** Wires one form to its dialog; null when the dialog is missing. */
export function mountUsageConfirm(form) {
  const dlg = document.getElementById(form.dataset.hmUsageDialog);
  if (!dlg) return null;
  const live = form.hasAttribute("data-hm-usage-live");
  let pass = false;
  let pending = null;
  // Capture: runs before the blog editor's own submit handler.
  form.addEventListener(
    "submit",
    (e) => {
      if (pass) {
        pass = false;
        return;
      }
      const status = form.elements.status?.value;
      if (!needsConfirm({ live, status, submitter: e.submitter?.value })) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      pending = e.submitter ?? null;
      const unpublish = dlg.querySelector("[data-hm-usage-unpublish]");
      if (unpublish) unpublish.hidden = !(live && form.elements.status && status !== "published");
      dlg.showModal();
    },
    { capture: true },
  );
  dlg.querySelector("[data-hm-usage-ok]")?.addEventListener("click", () => {
    pass = true;
    queueMicrotask(() => form.requestSubmit(pending ?? undefined));
  });
  dlg.addEventListener("close", () => {
    if (!pass) pending?.focus();
  });
  return dlg;
}

for (const f of globalThis.document?.querySelectorAll("form[data-hm-usage-dialog]") ?? []) mountUsageConfirm(f);
