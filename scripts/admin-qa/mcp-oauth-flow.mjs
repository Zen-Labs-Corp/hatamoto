// MCP sign-in in Chromium: /oauth/authorize, the admin sign-in, the consent screen and the return
// hop to a loopback client callback, for the owner (Allow), the editor and an author (Cancel); then the
// Connected apps lists (Your profile, Settings) and Disconnect.
// Needs a public address: run-local.sh exports PUBLIC_BASE_URL for this script.
import http from "node:http";
import crypto from "node:crypto";
import path from "node:path";
import { launch, newSession, base, admin, outDir, password, writeResult } from "./lib.mjs";

const b64url = (buf) => Buffer.from(buf).toString("base64url");
const failures = [];
const check = (ok, what) => {
  if (!ok) failures.push(what);
  console.log(`${ok ? "ok  " : "FAIL"} ${what}`);
};
// settle waits for the page to load and its animations to finish, so a shot never catches a fade.
const settle = async (p) => {
  await p.waitForLoadState("networkidle");
  await p.waitForFunction(() => document.getAnimations().every((a) => a.playState !== "running"));
};
const shot = (page, name) => page.screenshot({ path: path.join(outDir, name), fullPage: true });

// The client's callback: a loopback http server that records each hit.
const hits = [];
const waiters = [];
const cb = http.createServer((req, res) => {
  const u = new URL(req.url, "http://127.0.0.1");
  res.end("ok");
  if (u.pathname !== "/cb") return; // a browser also asks for /favicon.ico
  hits.push(u);
  waiters.splice(0).forEach((w) => w());
});
await new Promise((r) => cb.listen(0, "127.0.0.1", r));
const redirect = `http://127.0.0.1:${cb.address().port}/cb`;
const nextHit = async () => {
  if (!hits.length) {
    let timer;
    await Promise.race([new Promise((r) => waiters.push(r)), new Promise((_, j) => { timer = setTimeout(() => j(new Error("no callback hit")), 15000); })]).finally(() => clearTimeout(timer));
  }
  return hits.shift();
};

const browser = await launch();
const owner = await newSession(browser, { width: 1440 });
let anon, editor, author;
try {
  // The owner turns MCP sign-in on.
  await owner.goto(`${base}${admin}/settings/connected-apps`);
  await owner.setChecked("#mcp_oauth", true, { force: true });
  await Promise.all([owner.waitForLoadState("load"), owner.click('form[action$="/settings/connected-apps"] button[type=submit]')]);
  await owner.goto(`${base}${admin}/settings/connected-apps`);
  check(await owner.isChecked("#mcp_oauth"), "the switch is on");

  const reg = await fetch(`${base}/oauth/register`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ client_name: "Example MCP client", redirect_uris: [redirect] }),
  });
  const client = await reg.json();
  check(reg.status === 201 && !!client.client_id, "client registered");

  const flow = () => {
    const verifier = b64url(crypto.randomBytes(32));
    const state = "st-" + b64url(crypto.randomBytes(6));
    const q = new URLSearchParams({
      client_id: client.client_id, redirect_uri: redirect, response_type: "code",
      code_challenge: b64url(crypto.createHash("sha256").update(verifier).digest()),
      code_challenge_method: "S256", resource: base + "/mcp", state,
    });
    return { verifier, state, url: `${base}/oauth/authorize?${q}` };
  };

  // Signed-out visitor: the neutral continue page, and the neutral error page.
  anon = await newSession(browser, { signedIn: false, width: 1440 });
  const f1 = flow();
  let resp = await anon.goto(f1.url);
  check(resp.status() === 200, "authorize answers 200");
  await shot(anon, "step5b-authorize-continue.png");
  const errPage = await newSession(browser, { signedIn: false, width: 1440 });
  resp = await errPage.goto(`${base}/oauth/authorize?client_id=bad`);
  check(resp.status() === 400, "an invalid request answers 400");
  await shot(errPage, "step5b-authorize-error.png");

  // Owner signs in and allows.
  await Promise.all([anon.waitForURL((u) => u.pathname === `${admin}/login`), anon.click("a:has-text(\"Continue to sign in\")")]);
  await anon.fill("#email", process.env.QA_EMAIL || "owner@qa.test");
  await anon.fill("#password", password);
  await Promise.all([anon.waitForURL((u) => u.pathname === `${admin}/oauth/consent`), anon.click(`form[action="${admin}/login"] button[type=submit]`)]);
  check(!!new URL(anon.url()).searchParams.get("req"), "sign-in lands on the consent page with its request");
  await anon.getByText("Read and edit").click();
  await shot(anon, "step5b-consent-owner-1440.png");
  await anon.click('button.hm-btn--primary:has-text("Allow")');
  let hit = await nextHit();
  check(hit.searchParams.get("state") === f1.state, "callback state matches");
  check(hit.searchParams.get("iss") === base, "callback iss is the site");
  const code = hit.searchParams.get("code");
  check(!!code, `callback carries a code (${(code || "").length} chars)`);
  const tok = await fetch(`${base}/oauth/token`, {
    method: "POST",
    headers: { "content-type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({
      grant_type: "authorization_code", client_id: client.client_id, code, redirect_uri: redirect,
      code_verifier: f1.verifier, resource: base + "/mcp",
    }),
  });
  const tj = await tok.json();
  check(tok.status === 200 && !!tj.access_token, "the code exchanges for a token");

  // The person's own list on Your profile, then the owner's list and Disconnect.
  await anon.goto(`${base}${admin}/profile#connected-apps`);
  await settle(anon);
  check((await anon.locator("#connected-apps").getByText("Example MCP client").count()) > 0, "the person sees the app on Your profile");
  await shot(anon, "step6-profile-connected-apps-1440.png");
  await owner.goto(`${base}${admin}/settings/connected-apps`);
  await settle(owner);
  check((await owner.getByText("Read and edit").count()) > 0, "the owner list shows the access");
  await shot(owner, "step6-settings-connected-apps-1440.png");
  await owner.click('#connected-apps-list button[aria-haspopup="menu"]');
  await owner.click('#connected-apps-list a[role="menuitem"]:has-text("Disconnect")');
  await owner.waitForSelector("#hm-confirm[open]", { timeout: 10000 });
  await settle(owner);
  check(((await owner.locator("#hm-confirm-message").textContent()) || "").includes("can no longer act as"), "Disconnect asks first");
  await shot(owner, "step6-settings-disconnect-confirm-1440.png");
  await owner.waitForTimeout(700); // the confirm ignores clicks for its first 500 ms
  await Promise.all([owner.waitForLoadState("load"), owner.locator("[data-hm-confirm-ok]").click()]);
  await settle(owner);
  check((await owner.content()).includes("No MCP clients are connected"), "the owner list is empty after Disconnect");
  await shot(owner, "step6-settings-connected-apps-empty-1440.png");
  const mcp = await fetch(`${base}/mcp`, {
    method: "POST",
    headers: { authorization: `Bearer ${tj.access_token}`, "content-type": "application/json" },
    body: "{}",
  });
  check(mcp.status === 401, "the disconnected token is refused");

  // Editor signs in and cancels.
  editor = await newSession(browser, { signedIn: false, width: 390, theme: "dark" });
  const f2 = flow();
  await editor.goto(f2.url);
  await Promise.all([editor.waitForURL((u) => u.pathname === `${admin}/login`), editor.click("a:has-text(\"Continue to sign in\")")]);
  await editor.fill("#email", process.env.QA_EDITOR_EMAIL || "editor@qa.test");
  await editor.fill("#password", password);
  await Promise.all([editor.waitForURL((u) => u.pathname === `${admin}/oauth/consent`), editor.click(`form[action="${admin}/login"] button[type=submit]`)]);
  check((await editor.content()).includes("Your role leaves out"), "the editor sees what the role leaves out");
  await settle(editor);
  await shot(editor, "step5b-consent-editor-390.png");
  await editor.click('button:has-text("Cancel")');
  hit = await nextHit();
  check(hit.searchParams.get("error") === "access_denied" && hit.searchParams.get("state") === f2.state, "cancel returns access_denied with the state");
  await editor.waitForURL((u) => u.pathname === "/cb"); // the return page has finished its hop
  await editor.goto(`${base}${admin}/profile#connected-apps`);
  await settle(editor);
  check((await editor.content()).includes("No apps are connected"), "the editor sees the empty state on Your profile");
  await shot(editor, "step6-profile-empty-390.png");

  // Author signs in, reads the limited text and cancels.
  author = await newSession(browser, { signedIn: false, width: 390 });
  const f3 = flow();
  await author.goto(f3.url);
  await Promise.all([author.waitForURL((u) => u.pathname === `${admin}/login`), author.click("a:has-text(\"Continue to sign in\")")]);
  await author.fill("#email", process.env.QA_AUTHOR_EMAIL || "author@qa.test");
  await author.fill("#password", password);
  await Promise.all([author.waitForURL((u) => u.pathname !== `${admin}/login`), author.click(`form[action="${admin}/login"] button[type=submit]`)]);
  if (new URL(author.url()).pathname.endsWith("/profile/complete")) {
    // A new account completes its profile once (a name is enough); the sign-in then goes on to the consent page.
    await author.fill("#name", "QA Author");
    await Promise.all([author.waitForURL((u) => u.pathname === `${admin}/oauth/consent`), author.getByRole("button", { name: "Save and continue" }).click()]);
  }
  check((await author.content()).includes("With the Author role, this app can create drafts and change your own content"), "the author sees the limited text");
  await author.getByText("Read and edit").click();
  await settle(author);
  await shot(author, "step5b-consent-author-390.png");
  await author.click('button:has-text("Cancel")');
  hit = await nextHit();
  check(hit.searchParams.get("error") === "access_denied", "the author cancel returns access_denied");
} catch (e) {
  failures.push(String(e && e.message));
  console.log("FAIL", e && e.message);
} finally {
  await browser.close();
  cb.close();
}
writeResult("mcp-oauth-flow.json", { failures });
if (failures.length) process.exitCode = 1;
