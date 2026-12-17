// Optional browser test and screenshot tool for the Nunatak UI (dev only;
// Nunatak itself needs no Node). Drives an installed Edge or Chrome.
//
//   nunatak serve --port 8093                                  (normal)
//   nunatak serve --port 8094 --ollama http://127.0.0.1:11999  (Ollama "down")
//   npm install playwright-core      (in any scratch folder)
//   node scripts/ui-test.js docs/screenshots [--seed]
//
// --seed first asks ~10 varied questions through the API so the Insights
// charts have data. Env: NUNATAK_UI, NUNATAK_UI_DOWN, BROWSER.
const { chromium } = require("playwright-core");
const fs = require("fs");
const path = require("path");

const OUT = process.argv[2] || ".";
const SEED = process.argv.includes("--seed");
const BASE = process.env.NUNATAK_UI || "http://127.0.0.1:8093";
const DOWN = process.env.NUNATAK_UI_DOWN || "http://127.0.0.1:8094";
const BROWSER = process.env.BROWSER || [
  "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe",
  "C:/Program Files/Google/Chrome/Application/chrome.exe",
  "/usr/bin/google-chrome", "/usr/bin/chromium", "/usr/bin/microsoft-edge",
].find((p) => fs.existsSync(p));
const SIZES = [[1920, 1080], [1366, 768]];

const results = [];
const check = (name, ok, detail = "") => results.push(`${ok ? "PASS" : "FAIL"}  ${name}${detail ? "  — " + detail : ""}`);

async function seed() {
  const qs = [
    "Who has sovereignty over Svalbard?", "Are nuclear explosions permitted in Antarctica?",
    "Which committee does the Environmental Protocol establish?", "What are the stages of hypothermia?",
    "Can Norway build a naval base in Svalbard?", "Who won the 1998 football World Cup?",
    "How fast can an emperor penguin swim?", "Is military activity allowed in Antarctica?",
    "How many research stations does India operate in Antarctica?", "Someone fell into a crevasse, what do we do?",
  ];
  for (const q of qs) {
    const r = await fetch(BASE + "/api/ask", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ question: q }) });
    const j = await r.json();
    console.log(`seed: ${j.refused ? "refused " : "answered"} ${(j.top_score || 0).toFixed(2)}  ${q}`);
  }
}

async function shoot(page, name) {
  for (const [w, hgt] of SIZES) {
    await page.setViewportSize({ width: w, height: hgt });
    await page.waitForTimeout(250);
    await page.screenshot({ path: path.join(OUT, `${name}-${w}x${hgt}.png`) });
  }
  await page.setViewportSize({ width: SIZES[0][0], height: SIZES[0][1] });
}

async function askUI(page, q) {
  await page.fill("#q", q);
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => !document.getElementById("ask-btn").disabled && document.getElementById("trace").children.length > 0
    && (!document.getElementById("result").hidden || !document.getElementById("refused").hidden || !document.getElementById("error").hidden), null, { timeout: 180000 });
  await page.waitForTimeout(700); // meter animation
}

(async () => {
  if (SEED) await seed();
  const browser = await chromium.launch({ executablePath: BROWSER, headless: true });
  const page = await browser.newPage({ viewport: { width: 1920, height: 1080 } });
  const hosts = new Set();
  const errors = [];
  page.on("request", (r) => hosts.add(new URL(r.url()).host));
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });

  await page.goto(BASE + "/#/ask");
  await page.waitForFunction(() => /passages/.test(document.getElementById("pill-lib").textContent), null, { timeout: 20000 });
  check("Status bar: OFFLINE pill", (await page.textContent("#pill-offline")).includes("OFFLINE"));
  check("Status bar: library pill", /docs · .* passages/.test(await page.textContent("#pill-lib")), await page.textContent("#pill-lib"));
  check("Suggestions loaded from JSON", (await page.$$(".suggestion")).length === 4);
  const fontsOk = await page.evaluate(async () => { await document.fonts.ready; return document.fonts.check("16px Inter") && document.fonts.check("16px 'JetBrains Mono'"); });
  check("Bundled fonts loaded", fontsOk);
  await shoot(page, "01-home");

  // Keyboard: "/" focuses, Esc clears.
  await page.click("body", { position: { x: 5, y: 900 } });
  await page.keyboard.press("/");
  check("'/' focuses the input", await page.evaluate(() => document.activeElement.id === "q"));
  await page.keyboard.type("test");
  await page.keyboard.press("Escape");
  check("Esc clears the input", (await page.inputValue("#q")) === "");

  // Answered with citations.
  await askUI(page, "Is mining allowed in Antarctica?");
  const cites = await page.$$("#answer .cite");
  check("Answered: inline citation chips", cites.length > 0, cites.length + " chips");
  check("Answered: source cards", (await page.$$("#sources .source")).length > 0);
  check("Answered: verified line", (await page.textContent("#verified")).includes("checked"), await page.textContent("#verified"));
  check("Meter marker shown", await page.$eval("#marker", (m) => m.classList.contains("on") && m.classList.contains("pass")));
  check("Trace shows LLM timing", /LLM \d/.test(await page.textContent("#trace")), await page.textContent("#trace"));
  await cites[0].hover();
  check("Hovering a chip highlights its source", await page.$eval("#sources .source.on", () => true).catch(() => false));
  await shoot(page, "02-answered");

  // Reader opened from a citation.
  await page.click("#sources .source .link-btn");
  await page.waitForSelector("#reader-view:not([hidden]) .page-div", { timeout: 20000 });
  await page.waitForTimeout(1500);
  check("Reader opened from citation", (await page.textContent("#reader-title")).length > 3, await page.textContent("#reader-title") + " p." + await page.inputValue("#pg"));
  check("Reader highlights the cited passage", await page.$("#reader mark.passage").then((m) => !!m));
  check("PDF iframe served locally", (await page.getAttribute("#pdf", "src") || "").startsWith("api/library/"));
  await shoot(page, "03-reader-from-citation");
  await page.goBack();

  // Refused.
  await page.goto(BASE + "/#/ask");
  await askUI(page, "What is the boiling point of diesel at -40°C?");
  check("Refused panel", !(await page.isHidden("#refused")));
  check("Refused: marker left of gate", await page.$eval("#marker", (m) => m.classList.contains("fail")));
  check("Refused: trace says LLM skipped", (await page.textContent("#trace")).includes("LLM skipped"), await page.textContent("#trace"));
  await page.click("#nearest-box summary");
  await shoot(page, "04-refused");

  // Safety.
  await askUI(page, "How should I treat frostbite?");
  check("Safety panel shown", !(await page.isHidden("#safety")) && (await page.textContent("#safety-src")).includes("p."));
  await shoot(page, "05-safety");

  // History rail re-shows without asking again.
  const before = (await (await fetch(BASE + "/api/stats")).json()).usage.questions;
  await page.click("#history li:last-child button");
  await page.waitForTimeout(400);
  const after = (await (await fetch(BASE + "/api/stats")).json()).usage.questions;
  check("History re-shows a result without asking", before === after && (await page.inputValue("#q")).includes("mining"));

  // Library list and search.
  await page.goto(BASE + "/#/library");
  await page.waitForSelector(".doc");
  check("Library list", (await page.$$(".doc")).length >= 3, (await page.$$(".doc")).length + " docs");
  await shoot(page, "06-library");
  await page.fill("#lib-q", "radioactive waste disposal");
  await page.click("#lib-search-form button[type=submit]");
  await page.waitForSelector("#lib-hits .hit");
  check("Library search (no LLM)", (await page.textContent("#lib-hits-meta")).includes("no LLM"));
  await shoot(page, "07-library-search");

  // Drawer.
  await page.click("#drawer-btn");
  await page.waitForSelector("#drawer-list li");
  check("Docs drawer lists documents", (await page.$$("#drawer-list li")).length >= 3);
  await page.click("#drawer-close");

  // Insights.
  await page.goto(BASE + "/#/insights");
  await page.waitForSelector("#insights .tile");
  await page.waitForTimeout(500);
  check("Insights: evidence histogram", await page.$("text=Evidence score distribution").then((x) => !!x));
  check("Insights: eval table", (await page.$$("table.data tbody tr")).length > 5);
  for (const [w, hgt] of SIZES) {
    await page.setViewportSize({ width: w, height: hgt });
    await page.waitForTimeout(250);
    await page.screenshot({ path: path.join(OUT, `08-insights-${w}x${hgt}.png`), fullPage: true });
  }
  await page.setViewportSize({ width: 1920, height: 1080 });

  // Whiteout theme.
  await page.goto(BASE + "/#/ask");
  await page.click("#theme-btn");
  await askUI(page, "Is mining allowed in Antarctica?");
  await shoot(page, "09-whiteout");
  await page.click("#theme-btn");

  // Ollama down.
  const p2 = await browser.newPage({ viewport: { width: 1920, height: 1080 } });
  p2.on("request", (r) => hosts.add(new URL(r.url()).host));
  await p2.goto(DOWN + "/#/ask");
  await p2.waitForSelector("#banner:not([hidden])", { timeout: 20000 });
  check("Ollama down: banner", (await p2.textContent("#banner")).includes("Ollama is not running"));
  check("Ollama down: model pill red", await p2.$eval("#pill-model", (p) => p.classList.contains("bad")));
  await shoot(p2, "10-ollama-down");

  const allowed = new Set([new URL(BASE).host, new URL(DOWN).host]);
  check("No external network requests", [...hosts].every((x) => allowed.has(x)), [...hosts].join(", "));
  check("No console errors", errors.length === 0, errors.join(" | "));
  await browser.close();
  console.log(results.join("\n"));
  if (results.some((r) => r.startsWith("FAIL"))) process.exitCode = 1;
})().catch((e) => { console.log(results.join("\n")); console.error("TEST ERROR:", e); process.exit(1); });
