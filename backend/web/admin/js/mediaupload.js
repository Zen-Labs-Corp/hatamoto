// The media upload form with JavaScript: queue any number of files or a picked folder,
// send them in batches (js/uploadqueue.js) and list what failed. content.js still lists
// and filters the chosen files; without JavaScript the form posts as before.
import { adminBase } from "@hm/adminpath";
import { tx, txn } from "@hm/shelllogic";
import { createQueue, formatSize, percent } from "@hm/uploadqueue";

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
  const rows = form.querySelector("[data-hm-upload-rows]");
  const failuresText = form.querySelector("[data-hm-upload-failures-text]");
  const failuresList = form.querySelector("[data-hm-upload-failures-list]");
  const retry = form.querySelector("[data-hm-upload-retry]");
  const next = form.querySelector("[data-hm-upload-next]");
  // The dialog's Upload button sits in its footer, outside the form, tied to it by form="id".
  const submit = form.querySelector('button[type="submit"]') ?? (form.id ? document.querySelector(`button[form="${form.id}"]`) : null);
  const maxFiles = Number(form.dataset.hmUploadMaxFiles) || 20;
  const maxBytes = Number(form.dataset.hmUploadMaxBytes) || Infinity;
  let queue = null;
  let running = false;
  let target = "/"; // the folder chosen at submit; later batches and retries keep it
  let lastPaint = 0;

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

  const csrf = () => document.querySelector('meta[name="csrf-token"]')?.content ?? "";

  // XMLHttpRequest, not fetch: fetch has no upload progress. The global fetch wrapper
  // adds the CSRF token to fetch only, so it is set here.
  const send = (batch, progress) =>
    new Promise((resolve, reject) => {
      const fd = new FormData();
      fd.append("folder", target);
      for (const f of batch) fd.append("file", f, f.name);
      const url = new URL(form.action, location.href);
      url.searchParams.set("json", "1");
      const x = new XMLHttpRequest();
      x.open("POST", url);
      x.setRequestHeader("Accept", "application/json");
      x.setRequestHeader("X-CSRF-Token", csrf());
      x.upload.onprogress = (e) => {
        if (e.lengthComputable) progress?.(e.loaded, e.total);
      };
      x.onload = () => {
        let json = null;
        try {
          json = JSON.parse(x.responseText);
        } catch {
          json = null;
        }
        resolve({ status: x.status, json });
      };
      x.onerror = x.onabort = x.ontimeout = () => reject(new Error("network"));
      x.send(fd);
    });

  const setBusy = (busy) => {
    running = busy;
    if (folder) folder.disabled = busy;
    if (!submit) return;
    submit.disabled = busy;
    if (busy) submit.setAttribute("aria-disabled", "true");
    else submit.removeAttribute("aria-disabled");
  };

  const label = (r) => (r.files.length === 1 ? r.files[0].name : txn(form, "admin.js.n_files", r.files.length, "{n} files", "{n} file"));
  const shown = new Map(); // a request's files (the same array for its whole life) -> its row
  // One row per request in flight; the bars move on every event, the live region does not.
  const paintRows = (s) => {
    if (!rows) return;
    const live = new Set(s.sending.map((r) => r.files));
    for (const [key, row] of shown) {
      if (live.has(key)) continue;
      row.li.remove();
      shown.delete(key);
    }
    for (const r of s.sending) {
      let row = shown.get(r.files);
      if (!row) {
        const bar = document.createElement("progress");
        bar.className = "hm-progress";
        bar.max = 100;
        bar.setAttribute("aria-label", tx(form, "admin.js.up_uploading", "Uploading {name}", { name: label(r) }));
        const pct = span("hm-muted", "0%");
        row = { li: item("hm-dropzone__file", span("", label(r)), span("hm-muted", formatSize(r.size)), bar, pct), bar, pct };
        shown.set(r.files, row);
        rows.append(row.li);
      }
      const p = percent(r.loaded, r.total);
      row.bar.value = p;
      row.pct.textContent = `${p}%`;
    }
    rows.hidden = shown.size === 0;
  };

  const clearRows = () => {
    rows?.replaceChildren();
    shown.clear();
    if (rows) rows.hidden = true;
  };

  const paint = (s) => {
    paintRows(s);
    const handled = s.done + s.failed.length;
    if (bar) {
      // A lone request has its own row bar; a second bar at another value reads as broken.
      bar.hidden = s.sending.length === 1;
      bar.value = s.total ? Math.round((handled / s.total) * 100) : 0;
    }
    // The text is a live region: it is rewritten at most once a second, the bar is not.
    const now = Date.now();
    if (text && now - lastPaint >= 1000) {
      lastPaint = now;
      let msg = tx(form, "admin.js.up_sending", "Sending {done} of {total}", { done: handled, total: s.total });
      if (s.sending.length === 1) msg += `. ${label(s.sending[0])}`;
      text.textContent = msg;
    }
  };

  const mediaURL = (s) => {
    const params = new URLSearchParams();
    params.set("folder", target);
    const view = form.querySelector('input[name="view"]')?.value;
    if (view === "list") params.set("view", "list");
    if (s.ids.length) params.set("created", s.ids[0]);
    return `${adminBase()}/media?${params}`;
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
    clearRows();
    if (!s.failed.length && !s.notes.length) {
      location.assign(mediaURL(s));
      return;
    }
    if (bar) bar.hidden = true;
    // One announcement: the summary below is the live region, so the progress text is cleared.
    if (text) text.textContent = "";
    failuresList?.replaceChildren(
      ...s.notes.map((n) => item("", span("hm-muted", n))),
      ...s.failed.map((f) => item("hm-dropzone__file", span("", f.file.name), span("hm-field__error", f.reason))),
    );
    const canRetry = s.failed.some((f) => f.transient);
    if (failuresText) {
      failuresText.classList.toggle("hm-field__error", s.failed.length > 0);
      failuresText.textContent = s.failed.length
        ? tx(form, "admin.js.up_failed_some", "Uploaded {done} of {total}. {failed} failed.{retry}", {
            done: s.done,
            total: s.total,
            failed: s.failed.length,
            retry: canRetry ? tx(form, "admin.js.up_retry_hint", " Retry failed sends them again.") : "",
          })
        : tx(form, "admin.js.up_with_notes", "Uploaded {done} of {total}, with notes.", { done: s.done, total: s.total });
    }
    if (failuresList) failuresList.hidden = false;
    if (retry) retry.hidden = !canRetry;
    if (next) {
      next.hidden = s.failed.length > 0;
      next.href = mediaURL(s);
    }
    // What went through is not sent again by the next pick or submit.
    input.value = "";
    input.dispatchEvent(new Event("change", { bubbles: true }));
    // Focus goes to what the user can act on, never to <body>.
    (canRetry ? retry : s.failed.length ? failuresText : next)?.focus();
  };

  // Clears the last outcome; the summary element stays (it is the live region).
  const resetResult = () => {
    lastPaint = 0;
    clearRows();
    if (failuresText) failuresText.textContent = "";
    if (failuresList) failuresList.hidden = true;
    if (retry) retry.hidden = true;
    if (next) next.hidden = true;
  };

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const files = [...input.files];
    if (running || !files.length) return;
    target = folder?.value ?? "/";
    resetResult();
    setBusy(true);
    queue = createQueue({
      send,
      reasons: {
        network: () => tx(form, "admin.js.up_network", "Network error."),
        answered: (status) => tx(form, "admin.js.up_answered", "The server answered {status}.", { status }),
        failed: (status) => tx(form, "admin.js.up_failed_http", "The upload failed (HTTP {status}).", { status }),
      },
      maxFiles,
      maxBytes,
      onChange: paint,
    });
    queue.add(files);
    const result = queue.run();
    text?.focus(); // the button the user pressed is now disabled
    finish(await result);
  });

  retry?.addEventListener("click", async () => {
    if (running || !queue) return;
    resetResult();
    setBusy(true);
    const result = queue.retryFailed();
    text?.focus(); // Retry failed is hidden now
    finish(await result);
  });

  window.addEventListener("beforeunload", (e) => {
    if (running) e.preventDefault();
  });
}

const init = (root) => root.querySelectorAll("form[data-hm-upload-queue]").forEach(initQueue);
if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", () => init(document));
else init(document);
document.addEventListener("htmx:afterSettle", (e) => init(e.target));
