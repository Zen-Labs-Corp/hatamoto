import { tx } from "@hm/shelllogic";

// Shared with the forms designer: each page has only its own owner element, so the list resolves to it.
const ownerT = () => globalThis.document?.querySelector?.("[data-hm-bs-t],[data-hm-fd-t]");

// The save reply mapped for the autosave queue: {ok,version,doc?} | {conflict,version,message} | {stop,message} | {ok:false,message}.

export function mapSaveReply(status, body = {}) {
  if (status >= 200 && status < 300 && body.ok) return { ok: true, version: body.version, doc: body.doc, status: body.status, note: body.note };
  if (status === 409 && body.conflict) return { conflict: true, version: body.version, message: body.error || tx(ownerT(), "admin.js.bs_conflict_reply", "This page was changed somewhere else.") };
  if (status === 409 || status === 422) return { stop: true, message: body.error || tx(ownerT(), "admin.js.bs_save_failed", "The page could not be saved."), code: body.code };
  if (status === 401 || status === 403) return { stop: true, message: tx(ownerT(), "admin.js.bs_session_ended", "Your session has ended. Reload the page to sign in again.") };
  return { ok: false, message: body.error || tx(ownerT(), "admin.js.bs_save_failed", "The page could not be saved.") };
}
