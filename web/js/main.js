// Entry point: router, status bar, theme, history rail, drawer, keys.
import { $, h, clear, ago, fmtInt } from "./dom.js";
import { api } from "./api.js";
import { store } from "./store.js";
import { drawTopo } from "./topo.js";
import { initAsk, applyGate, showHistory } from "./ask.js";
import { initLibrary, showList, showReader, loadDocs, drawerList } from "./library.js";
import { initInsights, showInsights } from "./insights.js";

// --- router: #/ask, #/library, #/library/<id>/<page>, #/insights ---
async function route() {
  const parts = location.hash.replace(/^#\/?/, "").split("/").map(decodeURIComponent);
  const view = ["ask", "library", "insights"].includes(parts[0]) ? parts[0] : "ask";
  for (const v of ["ask", "library", "insights"]) $("view-" + v).hidden = v !== view;
  document.querySelectorAll(".nav a").forEach((a) => {
    if (a.dataset.view === view) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current");
  });
  if (view === "library") {
    if (parts[1]) await showReader(parts[1], Number(parts[2]) || 1);
    else await showList();
  } else if (view === "insights") {
    await showInsights();
  }
  if (view === "ask") document.title = "Nunatak · Ask";
  else document.title = "Nunatak · " + view[0].toUpperCase() + view.slice(1);
}

// --- status bar ---
function setPill(id, text, cls) {
  const p = $(id);
  p.textContent = "";
  if (cls) p.append(h("span", { class: "dot" }));
  p.append(text);
  p.className = "pill" + (cls ? " " + cls : "") + (id === "pill-sync" ? " hide-md" : "");
}

async function refreshHealth() {
  const banner = $("banner");
  try {
    const hl = await api.health();
    store.health = hl;
    applyGate(hl);
    const up = hl.ollama && hl.ollama.reachable;
    const ready = up && hl.models_ready.chat && hl.models_ready.embed;
    setPill("pill-model", up ? (ready ? hl.chat_model : "model missing") : "OLLAMA DOWN", ready ? "" : "bad");
    setPill("pill-lib", `${hl.documents.length} docs · ${fmtInt(hl.chunks)} passages`);
    let msg = null;
    if (!up) msg = [h("strong", {}, "Ollama is not running. "), "Answers are unavailable until it starts: run ", h("code", {}, "ollama serve"), " or open Ollama. Checking again every 5 s."];
    else if (!ready) {
      const missing = [!hl.models_ready.chat && hl.chat_model, !hl.models_ready.embed && hl.embed_model].filter(Boolean);
      msg = [h("strong", {}, "Model missing. "), "Run ", ...missing.map((m) => h("code", {}, "ollama pull " + m))];
    } else if (!hl.chunks) msg = [h("strong", {}, "The library is empty. "), "Run ", h("code", {}, "nunatak ingest --lang en"), "."];
    banner.hidden = !msg;
    if (msg) clear(banner).append(...msg);
  } catch {
    setPill("pill-model", "SERVER UNREACHABLE", "bad");
    clear(banner).append(h("strong", {}, "Nunatak server unreachable. "), "Is ", h("code", {}, "nunatak serve"), " still running?");
    banner.hidden = false;
  }
}

async function refreshSync() {
  try {
    const s = await api.syncStatus();
    const p = $("pill-sync");
    if (s.last_sync) { setPill("pill-sync", "synced " + ago(s.last_sync)); p.hidden = false; }
    else if (s.configured) { setPill("pill-sync", "not synced yet"); p.hidden = false; }
    else p.hidden = true;
  } catch { $("pill-sync").hidden = true; }
}

// --- theme ---
function setTheme(t) {
  document.documentElement.dataset.theme = t;
  $("theme-label").textContent = t === "dark" ? "Whiteout" : "Night";
  $("theme-btn").setAttribute("aria-label", t === "dark" ? "Switch to whiteout theme" : "Switch to night theme");
  try { localStorage.setItem("nunatak-theme", t); } catch { /* private mode */ }
}

// --- history rail ---
function renderHistory() {
  const ol = clear($("history"));
  if (!store.history.length) ol.append(h("li", { class: "rail-note" }, "No questions yet."));
  for (const it of store.history) {
    const r = it.resp;
    const cls = r.safety ? "dot-safety" : r.refused ? "dot-refused" : "";
    ol.append(h("li", {}, h("button", {
      type: "button", "aria-current": it.id === store.current ? "true" : "false", title: it.q, onclick: () => showHistory(it.id),
    }, h("span", { class: "dot " + cls }), it.q.length > 70 ? it.q.slice(0, 69) + "…" : it.q)));
  }
}

// --- drawer ---
function toggleDrawer(open) {
  $("drawer").hidden = !open;
  $("drawer-btn").setAttribute("aria-expanded", String(open));
  if (open) {
    loadDocs().then(() => drawerList((d) => { toggleDrawer(false); location.hash = `#/library/${encodeURIComponent(d.id)}/1`; })).catch(() => {});
    $("drawer-close").focus();
  }
}

function init() {
  drawTopo($("topo"));
  let theme = "dark";
  try { theme = localStorage.getItem("nunatak-theme") || "dark"; } catch { /* ignore */ }
  setTheme(theme);
  $("theme-btn").addEventListener("click", () => setTheme(document.documentElement.dataset.theme === "dark" ? "whiteout" : "dark"));
  $("rail-toggle").addEventListener("click", () => {
    const c = $("rail").classList.toggle("collapsed");
    $("rail-toggle").setAttribute("aria-expanded", String(!c));
    $("rail-toggle").setAttribute("aria-label", c ? "Expand history" : "Collapse history");
  });
  $("drawer-btn").addEventListener("click", () => toggleDrawer($("drawer").hidden));
  $("drawer-close").addEventListener("click", () => toggleDrawer(false));

  document.addEventListener("keydown", (e) => {
    const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement.tagName);
    if (e.key === "/" && !typing) {
      e.preventDefault();
      if (!location.hash.startsWith("#/ask") && location.hash) location.hash = "#/ask";
      setTimeout(() => $("q").focus(), 0);
    } else if (e.key === "Escape") {
      if (!$("drawer").hidden) toggleDrawer(false);
      else if (document.activeElement === $("q")) $("q").value = "";
    }
  });

  store.listeners.add(renderHistory);
  renderHistory();
  initAsk();
  initLibrary();
  initInsights();
  window.addEventListener("hashchange", route);
  route();
  refreshHealth();
  refreshSync();
  setInterval(refreshHealth, 5000);
  setInterval(refreshSync, 30000);
}

init();
