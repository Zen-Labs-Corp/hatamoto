// Pick your look (import wizard, last step), at 1440 and 390.
// State A: the starter theme is not installed and the registry is off, so the step says it can't be
// installed, keeps the current theme and points at the Themes page. State B: the starter is installed
// (the contract-theme fixture, pushed with `theme dev`), so it is preselected and previewable.
// Also checks the Design card and the "Pick your look" button on the report. No console errors.
// Seeds one finished run straight into the throwaway QA database.
// Run: PG_BIN=<postgres bin> SHOTS=<dir> bash scripts/admin-qa/run-local.sh import-look.mjs   Exit 1 on any problem.
import fs from "node:fs";
import path from "node:path";
import { execFileSync, spawn } from "node:child_process";
import { fileURLToPath } from "node:url";
import { launch, newSession, base, admin } from "./lib.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const psql = (...args) => execFileSync(process.env.PG_BIN ? path.join(process.env.PG_BIN, "psql") : "psql", [process.env.DATABASE_URL, "-v", "ON_ERROR_STOP=1", "-At", ...args], { encoding: "utf8" }).trim();
const SHOTS = process.env.SHOTS || "";
if (SHOTS) fs.mkdirSync(SHOTS, { recursive: true });
const shot = (page, name) => (SHOTS ? page.screenshot({ path: path.join(SHOTS, name), fullPage: true }) : null);

let bad = 0;
const check = (ok, msg, detail = "") => {
  console.log(`${ok ? "PASS" : "FAIL"}  ${msg}${!ok && detail ? "  " + detail : ""}`);
  if (!ok) bad++;
};

const runId = "5a1c2e7e-4b0d-4a52-9d57-0f6d1b7c9a10";
const result = {
  run_id: runId,
  created: 12,
  site_mode: "empty",
  design: {
    profile: {
      theme: "Astra",
      theme_slug: "astra",
      colors: { primary: "#1e6fd9", accent: "#f59e0b", text: "#1f2937" },
      heading_font: { family: "Merriweather", provider: "google" },
      body_font: { family: "Inter", provider: "google" },
      header: "logo-left",
      footer_columns: 3,
      site_type: "business",
    },
    source: "static+preset",
    logo: "imported",
    notes: ["Proxima Nova (Adobe Fonts) is approximated as Montserrat"],
  },
};
const sq = (s) => s.replaceAll("'", "''");
psql(
  "-c",
  `INSERT INTO hatamoto_import_runs (id, source, source_ref, status, phase, options, report, started_at, finished_at)
   VALUES ('${runId}', 'wordpress', 'https://old.example.test', 'completed', 'done', '{}'::jsonb, '${sq(JSON.stringify(result))}'::jsonb, now(), now())
   ON CONFLICT DO NOTHING`,
);

const b = await launch("chromium");
const p = await newSession(b, { width: 1440 });
const errors = [];
p.on("pageerror", (e) => errors.push(String(e)));
p.on("console", (m) => m.type() === "error" && errors.push(m.text()));
const look = `${base}${admin}/settings/import/wordpress/${runId}/look`;

// State A: the starter is not installed and the registry cannot be reached.
await p.goto(look, { waitUntil: "load" });
check((await p.locator("h1").first().innerText()).includes("Pick your look"), "the step opens");
check((await p.locator("#look-matched").innerText()).includes("We matched your old site (Astra)"), "the matched card names the old theme");
check((await p.locator("body").innerText()).includes("can't be installed right now"), "the callout says the starter can't be installed");
check((await p.locator('a:has-text("Apply matched look")').count()) === 0 && (await p.locator("body").innerText()).includes("Apply matched look on the Themes page"), "the callout points at the Themes page");
check((await p.locator('a:has-text("Keep current theme")').count()) === 1, "the keep link is there");
check((await p.locator('input[name="theme"]:checked').count()) === 0, "no theme is selected");
await shot(p, "import-look-unreachable-1440.png");
const p390 = await newSession(b, { width: 390 });
await p390.goto(look, { waitUntil: "load" });
check((await p390.locator('a:has-text("Keep current theme")').count()) === 1, "390: the keep link is there");
await shot(p390, "import-look-unreachable-390.png");
await p390.context().close();

// State B: install the fixture theme the way a developer does, without activating it.
let installed = false;
let why = "";
try {
  const child = spawn(process.env.HATAMOTO_BIN, ["theme", "dev", path.join(here, "fixtures/contract-theme/ikigai"), "--dev", "--no-activate"], { env: process.env, stdio: ["ignore", "pipe", "pipe"] });
  let out = "";
  const done = new Promise((resolve) => {
    const on = (d) => {
      out += d;
      if (/pushed |NOT PUSHED/.test(out)) resolve();
    };
    child.stdout.on("data", on);
    child.stderr.on("data", on);
    child.on("exit", resolve);
    setTimeout(resolve, 30000);
  });
  await done;
  installed = /pushed /.test(out);
  why = out.trim().split("\n").slice(-2).join(" | ");
  child.kill();
} catch (e) {
  why = String(e);
}
if (!installed) {
  console.log(`FAIL starter-installed state skipped: ${why}`);
  bad++;
} else {
  await p.goto(look, { waitUntil: "load" });
  check((await p.locator('input[name="theme"][value="ikigai"]:checked').count()) === 1, "the starter is selected");
  const radios = await p.locator('input[name="theme"]').count();
  check(radios >= 1 && radios <= 4, "at most three alternatives besides the starter", `${radios}`);
  check((await p.locator('a[href$="/preview/theme/ikigai"]').count()) === 1, "the starter has a Preview link");
  check((await p.locator("body").innerText()).includes("Matches your old site"), "the starter says it matches the old site");
  check((await p.locator('button[type="submit"]:has-text("Use Starter")').count()) === 1, "the button reads Use Starter");
  check((await p.locator("body").innerText()).includes("can't be installed") === false, "no callout once the starter is installed");
  await shot(p, "import-look-1440.png");
  const q = await newSession(b, { width: 390 });
  await q.goto(look, { waitUntil: "load" });
  await shot(q, "import-look-390.png");
  await q.context().close();
}

// The report.
await p.goto(`${base}${admin}/settings/import/wordpress/${runId}`, { waitUntil: "load" });
const card = await p.locator("#import-design").innerText().catch(() => "");
check(card.includes("Design") && card.includes("#1e6fd9"), "the report has a Design card with the colours", card.slice(0, 80));
check(card.includes("Montserrat"), "the Design card shows the approximated font");
check((await p.locator(`a[href$="/${runId}/look"]:has-text("Pick your look")`).count()) === 1, "the report has the Pick your look button");
await shot(p, "import-report-design-1440.png");

check(errors.length === 0, "no console errors", errors.join(" | "));
await b.close();
console.log(bad ? `\n${bad} problem(s)` : "\nall passed");
process.exit(bad ? 1 : 0);
