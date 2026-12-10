// The media upload form with JavaScript: queue any number of files or a picked folder,
// send them in batches (js/uploadqueue.js) and list what failed. content.js still lists
// and filters the chosen files; without JavaScript the form posts as before.
import { adminBase } from "@hm/adminpath";
import { createQueue } from "@hm/uploadqueue";

function initQueue(form) {
  if (form.dataset.hmQueueReady) return;
  const input = form.querySelector('input[type="file"][name="file"]');
  if (!input) return;
  form.dataset.hmQueueReady = "1";
  const folder = form.querySelector('select[name="folder"]');
  const dir = form.querySelector("[data-hm-upload-dir]");
  const dirButton = form.querySelector("[data-hm-upload-folder-button]");
  const bar = form.querySelector("[data-hm-progress]");
  const text = form.querySelector("[data-hm-progress-text]");
  const failures = form.querySelector("[data-hm-upload-failures]");
  const failuresText = form.querySelector("[data-hm-upload-failures-text]");
  const failuresList = form.querySelector("[data-hm-upload-failures-list]");
  const retry = form.querySelector("[data-hm-upload-retry]");
  // The dialog's Upload button sits in its footer, outside the form, tied to it by form="id".
  const submit = form.querySelector('button[type="submit"]') ?? (form.id ? document.querySelector(`button[form="${form.id}"]`) : null);
  const maxFiles = Number(form.dataset.hmUploadMaxFiles) || 20;
  const maxBytes = Number(form.dataset.hmUploadMaxBytes) || Infinity;
  let queue = null;
  let running = false;

  if (dir && dirButton) {
    dirButton.hidden = false;
    dirButton.addEventListener("click", () => dir.click());
    dir.addEventListener("change", () => {
      const all = new DataTransfer();
      for (const f of [...input.files, ...dir.files]) all.items.add(f);
      input.files = all.files;
      input.dispatchEvent(new Event("change", { bubbles: true }));
      dir.value = "";
    });
  }

  const send = async (batch) => {
    const fd = new FormData();
    fd.append("folder", folder?.value ?? "/");
    for (const f of batch) fd.append("file", f, f.name);
    const url = new URL(form.action, location.href);
    url.searchParams.set("json", "1");
    const res = await fetch(url, { method: "POST", body: fd, headers: { Accept: "application/json" } });
    let json = null;
    try {
      json = await res.json();
    } catch {
      json = null;
    }
    return { status: res.status, json };
  };

  const setBusy = (busy) => {
    running = busy;
    if (!submit) return;
    submit.disabled = busy;
    if (busy) submit.setAttribute("aria-disabled", "true");
    else submit.removeAttribute("aria-disabled");
  };

  const paint = (s) => {
    const handled = s.done + s.failed.length;
    if (bar) {
      bar.hidden = false;
      bar.value = s.total ? Math.round((handled / s.total) * 100) : 0;
    }
    if (text) text.textContent = `Sending ${handled} of ${s.total}`;
  };

  const item = (cls, ...kids) => {
    const li = document.createElement("li");
    if (cls) li.className = cls;
    li.append(...kids);
    return li;
  };
  const span = (cls, msg) => {
    const el = document.createElement("span");
    if (cls) el.className = cls;
    el.textContent = msg;
    return el;
  };

  const finish = (s) => {
    setBusy(false);
    if (!s.failed.length && !s.notes.length) {
      const params = new URLSearchParams();
      params.set("folder", folder?.value ?? "/");
      const view = form.querySelector('input[name="view"]')?.value;
      if (view === "list") params.set("view", "list");
      if (s.ids.length) params.set("created", s.ids[0]);
      location.assign(`${adminBase()}/media?${params}`);
      return;
    }
    if (bar) bar.hidden = true;
    if (text) text.textContent = `Uploaded ${s.done} of ${s.total}.`;
    failuresList?.replaceChildren(
      ...s.notes.map((n) => item("", span("hm-muted", n))),
      ...s.failed.map((f) => item("hm-dropzone__file", span("", f.file.name), span("hm-field__error", f.reason))),
    );
    if (failuresText) failuresText.textContent = s.failed.length ? `${s.failed.length} failed.` : "";
    if (failures) failures.hidden = false;
    if (retry) retry.hidden = !s.failed.some((f) => f.transient);
    // What went through is not sent again by the next pick or submit.
    input.value = "";
    input.dispatchEvent(new Event("change", { bubbles: true }));
  };

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const files = [...input.files];
    if (running || !files.length) return;
    if (failures) failures.hidden = true;
    setBusy(true);
    queue = createQueue({ send, maxFiles, maxBytes, onChange: paint });
    queue.add(files);
    finish(await queue.run());
  });

  retry?.addEventListener("click", async () => {
    if (running || !queue) return;
    if (failures) failures.hidden = true;
    setBusy(true);
    finish(await queue.retryFailed());
  });

  window.addEventListener("beforeunload", (e) => {
    if (running) e.preventDefault();
  });
}

const init = (root) => root.querySelectorAll("form[data-hm-upload-queue]").forEach(initQueue);
if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", () => init(document));
else init(document);
document.addEventListener("htmx:afterSettle", (e) => init(e.target));
