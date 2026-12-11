// A plugin page opens a core screen: the frameplug fixture's page calls hatamoto.openAdmin({screen, id}).
// With a click, a form submission opens on its form's Submissions tab (drawer open) and an entry opens on its
// edit screen. A random id gets core's refusal as an error toast and the window stays put; an unknown screen
// is rejected in the frame; a call without a click is refused. The form made for the check is deleted.
// Run: bash scripts/admin-qa/run-local.sh plugin-open-admin.mjs   Exit 1 on any problem.
import { launch, newSession, base, admin } from "./lib.mjs";

let bad = 0;
const check = (ok, msg, detail = "") => {
  console.log(`${ok ? "PASS" : "FAIL"}  ${msg}${!ok && detail ? "  " + detail : ""}`);
  if (!ok) bad++;
};

const b = await launch("chromium");
const p = await newSession(b, { width: 1440 });
const errors = [];
p.on("pageerror", (e) => errors.push(e.message));
const pageUrl = `${base}${admin}/plugins/frameplug/app`;
const pframe = () => p.frames().find((f) => f.url().includes("/plugin-ui/frameplug/index.html"));
const csrf = () => p.evaluate(() => document.querySelector('meta[name="csrf-token"]')?.content ?? "");

async function open() {
  await p.goto(pageUrl, { waitUntil: "load" });
  await p.waitForFunction(() => document.querySelector("iframe.hm-pluginframe")?.contentWindow, null, { timeout: 10000 });
  for (let i = 0; i < 50 && !(await pframe()?.locator("#state").textContent().catch(() => ""))?.startsWith("bridge ready"); i++) await p.waitForTimeout(200);
}
const out = async () => JSON.parse((await pframe().locator("#out").textContent()) || "{}");
// ask picks the screen and id in the frame and clicks the button there.
async function ask(screen, id) {
  // The same refusal reads the same twice: clear #out so a new answer is a change.
  await pframe().evaluate(() => { document.getElementById("out").textContent = ""; });
  const before = "";
  await pframe().locator("#oa-screen").selectOption(screen);
  await pframe().locator("#oa-id").fill(id);
  await pframe().locator("#openadmin").click();
  return before;
}
const waitOut = async (before) => {
  await pframe().waitForFunction((x) => document.getElementById("out").textContent !== x, before, { timeout: 15000 });
  return out();
};

// ---- a form with one submission, and an entry to open ----
await p.goto(`${base}${admin}/forms`);
const name = "QA open admin " + Math.random().toString(36).slice(2, 7);
const made = await p.evaluate(
  async ({ admin, token, name }) => {
    const res = await fetch(`${admin}/forms`, { method: "POST", body: new URLSearchParams({ name, _csrf: token }), credentials: "same-origin", headers: { "X-CSRF-Token": token } });
    return res.url;
  },
  { admin, token: await csrf(), name },
);
const formId = made.match(/\/forms\/design\/([0-9a-f-]{36})/)?.[1];
check(!!formId, "a form is made");
if (!formId) {
  await b.close();
  process.exit(1);
}
const endpoint = await p.evaluate(
  async ({ admin, id, token }) => {
    const html = await (await fetch(`${admin}/forms/design/${id}`, { credentials: "same-origin" })).text();
    const boot = JSON.parse(new DOMParser().parseFromString(html, "text/html").querySelector("script[data-hm-fd-boot]").textContent);
    const body = { version: boot.version, name: boot.name, description: boot.description ?? "", status: "active", settings: boot.settings, fields: [{ id: "f_a", type: "text", label: "Name", name: "name", position: 0 }] };
    const res = await fetch(`${admin}/forms/${id}/definition`, { method: "PUT", credentials: "same-origin", headers: { "Content-Type": "application/json", "X-CSRF-Token": token }, body: JSON.stringify(body) });
    return res.status === 200 ? boot.endpoint : "";
  },
  { admin, id: formId, token: await csrf() },
);
const sent = endpoint ? await p.request.post(endpoint.startsWith("/") ? base + endpoint : endpoint, { data: { name: "Jane Doe" } }) : null;
check(!!sent?.ok(), "one submission is sent through the public endpoint");
const tab = `${base}${admin}/forms/design/${formId}/submissions`;
await p.goto(tab);
const sid = await p.locator("tr[data-hm-ss-row]").first().getAttribute("data-hm-ss-id");
check(!!sid, "the submission has an id");

await p.goto(`${base}${admin}/entities`);
const eid = (await p.$$eval(`a[href^="${admin}/entities/"]`, (as) => as.map((a) => a.getAttribute("href")))).map((h) => h.match(/entities\/([0-9a-f-]{36})/)?.[1]).find(Boolean);
check(!!eid, "found an entry");

// ---- no click: refused, nothing moves ----
await open();
// The evaluate itself counts as a gesture, so wait it out first.
const noClick = await pframe().evaluate((id) => new Promise((r) => setTimeout(r, 6000)).then(() => hatamoto.openAdmin({ screen: "form.submission", id })).then(() => "resolved", (e) => String(e.message)), sid);
check(/click/.test(noClick) && p.url() === pageUrl, "no click: refused and the window stays", noClick);

// ---- (A1) a submission opens its drawer ----
await ask("form.submission", sid);
await p.waitForURL(`**/forms/design/${formId}/submissions?s=${sid}`, { timeout: 15000 }).catch(() => {});
check(p.url().endsWith(`/forms/design/${formId}/submissions?s=${sid}`), "submission: the window goes to the Submissions tab with ?s=", p.url());
await p.waitForSelector("[data-hm-ss-drawer-body]", { state: "attached", timeout: 10000 }).catch(() => {});
check((await p.locator("dialog[open] [data-hm-ss-drawer-body]").count()) === 1, "submission: the drawer is open");

// ---- (A2) an entry opens its edit screen ----
await open();
await ask("entity.edit", eid);
// Core sends an entry that has neither the page nor the blog editor on to /entities/<id>, so both end in its edit screen.
const editUrl = new RegExp(`/entities/${eid}(/edit)?$`);
await p.waitForURL(editUrl, { timeout: 15000 }).catch(() => {});
check(editUrl.test(new URL(p.url()).pathname), "entry: the window goes to the edit screen", p.url());

// ---- (A3) refusals ----
await open();
const missing = "00000000-0000-4000-8000-00000000dead";
let before = await ask("entity.edit", missing);
let r = await waitOut(before);
check(r.ok === false && r.error?.code === "permission_denied" && !("url" in r), "unknown id: the page gets {ok:false} and no address", JSON.stringify(r));
await p.waitForSelector("#hm-toasts-alert .hm-toast", { timeout: 5000 }).catch(() => {});
check(((await p.locator("#hm-toasts-alert").textContent()) || "").includes("That item no longer exists or you cannot open it."), "unknown id: an error toast with the refusal");
check(p.url() === pageUrl, "unknown id: the window does not move", p.url());

before = await ask("form.submission", "7");
r = await waitOut(before);
check(r.ok === false && r.error?.code === "permission_denied", "not a UUID: the same refusal", JSON.stringify(r));

before = await ask("nope", sid);
r = await waitOut(before);
check(r.refused === "unknown screen" && p.url() === pageUrl, "unknown screen: rejected in the frame, no move", JSON.stringify(r));

// ---- clean up ----
await p.goto(`${base}${admin}/forms`);
const del = await p.evaluate(async ({ admin, id, token }) => (await fetch(`${admin}/forms/delete/${id}`, { method: "POST", body: new URLSearchParams({ _csrf: token }), credentials: "same-origin", headers: { "X-CSRF-Token": token } })).status, { admin, id: formId, token: await csrf() });
check(del < 400, "the form is deleted", String(del));
check(errors.length === 0, "no page errors", errors.join(" | "));

await b.close();
console.log(bad ? `\n${bad} problem(s)` : "\nall good");
process.exit(bad ? 1 : 0);
