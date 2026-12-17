// Optional browser test for the Nunatak UI (dev only; Nunatak itself needs
// no Node). It drives an installed Edge or Chrome headlessly.
//
//   1. nunatak station --library <copy-of-library> --port 9001 --host 127.0.0.1
//   2. nunatak serve --port 8093 --station http://127.0.0.1:9001
//   3. nunatak serve --port 8094 --ollama http://127.0.0.1:11999   (Ollama "down")
//   4. npm install playwright-core   (in any scratch folder)
//      node scripts/ui-test.js <screenshot-dir>
//
// Env: NUNATAK_UI (default http://127.0.0.1:8093), NUNATAK_UI_DOWN
// (default http://127.0.0.1:8094), BROWSER (path to msedge/chrome).
const { chromium } = require("playwright-core");
const fs = require("fs");
const BASE = process.env.NUNATAK_UI || "http://127.0.0.1:8093";
const DOWN = process.env.NUNATAK_UI_DOWN || "http://127.0.0.1:8094";
const BROWSER = process.env.BROWSER || [
  "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe",
  "C:/Program Files/Google/Chrome/Application/chrome.exe",
  "/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/microsoft-edge",
].find((p) => fs.existsSync(p));
const out = process.argv[2] || ".";
const results = [];
const check = (name, ok, detail = "") => { results.push(`${ok ? "PASS" : "FAIL"}  ${name}${detail ? "  — " + detail : ""}`); };

(async () => {
  const browser = await chromium.launch({ executablePath: BROWSER, headless: true });
  const page = await browser.newPage({ viewport: { width: 1100, height: 900 } });
  const hosts = new Set();
  page.on("request", (r) => hosts.add(new URL(r.url()).host));
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => { if (m.type() === "error") errors.push(m.text() + " " + (m.location().url || "")); });

  await page.goto(BASE + "/");
  await page.waitForFunction(() => document.getElementById("health").classList.contains("ok"), null, { timeout: 15000 });
  check("Offline badge visible", await page.isVisible("text=Offline ✓"));
  check("Health badge shows model and passages", /qwen3:8b · \d+ passages/.test(await page.textContent("#health")), await page.textContent("#health"));
  await page.waitForFunction(() => document.getElementById("sync-station").textContent.includes("reachable"), null, { timeout: 15000 });
  check("Sync panel shows station reachable", (await page.textContent("#sync-station")).includes("station reachable"), await page.textContent("#sync-station"));
  check("Sync now enabled when station reachable", !(await page.isDisabled("#sync-btn")));
  await page.screenshot({ path: out + "/ui-1-home.png" });

  // Keyboard submit: focus with "/", type, press Enter.
  await page.click("body");
  await page.keyboard.press("/");
  check("'/' focuses the question box", await page.evaluate(() => document.activeElement.id === "q"));
  await page.keyboard.type("Is mining allowed in Antarctica?");
  await page.keyboard.press("Enter");
  await page.waitForSelector("#result:not([hidden])", { timeout: 120000 });
  await page.waitForFunction(() => document.getElementById("ask-btn").textContent === "Ask");
  const answer = await page.textContent("#answer-text");
  check("Enter submits and an answer appears", answer.length > 20 && !answer.includes("Not in the library"), answer.slice(0, 90));
  const inline = await page.$$("#answer-text .chip.inline");
  check("Inline citation chips rendered", inline.length > 0, inline.length + " chips");
  await inline[0].click();
  await page.waitForSelector("dialog#passage[open]");
  const mark = await page.$("dialog#passage mark");
  check("Opened citation shows doc and page", (await page.textContent("#p-page")).startsWith("page "), (await page.textContent("#p-doc")) + " " + (await page.textContent("#p-page")));
  check("Opened citation highlights a sentence", !!mark, mark ? (await mark.textContent()).slice(0, 90) : "no <mark>");
  await page.screenshot({ path: out + "/ui-2-citation.png" });
  await page.keyboard.press("Escape");

  // Borderline near-miss: expansion runs, then refused.
  await page.fill("#q", "How many research stations does India operate in Antarctica?");
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => document.getElementById("ask-btn").textContent === "Ask" && !document.getElementById("result").hidden, null, { timeout: 120000 });
  await page.waitForTimeout(300);
  check("Refusal shows 'Not in the library'", (await page.textContent("#answer-text")).includes("Not in the library"));
  check("'Rewrote your question as…' note visible", await page.isVisible("#rewrites"), (await page.textContent("#rewrites")).slice(0, 100));
  await page.screenshot({ path: out + "/ui-3-rewrite-refusal.png" });

  // Safety question with a passage.
  await page.fill("#q", "How should I treat frostbite?");
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => document.getElementById("ask-btn").textContent === "Ask" && !document.getElementById("safety").hidden, null, { timeout: 120000 });
  check("Safety box shows a passage word for word", (await page.textContent("#safety-text")).length > 50, await page.textContent("#safety-src"));
  await page.screenshot({ path: out + "/ui-4-safety.png", fullPage: true });

  // Safety question without a procedure.
  await page.fill("#q", "Someone fell into a crevasse, what do we do?");
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => document.getElementById("ask-btn").textContent === "Ask" && document.getElementById("safety").classList.contains("none"), null, { timeout: 120000 });
  check("No-procedure note shown", (await page.textContent("#safety-src")).includes("No emergency procedure"));
  await page.screenshot({ path: out + "/ui-5-no-procedure.png" });

  // Sync now.
  await page.click("#sync-btn");
  await page.waitForFunction(() => /up to date|Downloaded|failed/.test(document.getElementById("sync-msg").textContent), null, { timeout: 60000 });
  check("Sync now runs", (await page.textContent("#sync-msg")).includes("up to date"), await page.textContent("#sync-msg"));
  await page.waitForFunction(() => document.getElementById("sync-last").textContent.includes("last sync"), null, { timeout: 15000 }).catch(() => {});
  check("Last sync time shown", (await page.textContent("#sync-last")).includes("last sync"), await page.textContent("#sync-last"));
  await page.screenshot({ path: out + "/ui-6-sync.png" });

  // Banner when Ollama is down.
  const p2 = await browser.newPage({ viewport: { width: 1100, height: 600 } });
  await p2.goto(DOWN + "/");
  await p2.waitForSelector("#banner:not([hidden])", { timeout: 15000 });
  check("Ollama-down banner shown", (await p2.textContent("#banner")).includes("Ollama is not running"), (await p2.textContent("#banner")).slice(0, 80));
  check("Sync button disabled without a station", await p2.isDisabled("#sync-btn"));
  await p2.screenshot({ path: out + "/ui-7-ollama-down.png" });

  check("Only localhost requests", [...hosts].every((h) => h === new URL(BASE).host || h === new URL(DOWN).host), [...hosts].join(", "));
  check("No JavaScript errors", errors.length === 0, errors.join(" | "));
  await browser.close();
  console.log(results.join("\n"));
})().catch((e) => { console.log(results.join("\n")); console.error("TEST ERROR:", e.message); process.exit(1); });
