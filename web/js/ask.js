// The Ask view: command line, evidence meter, trace, answer and sources.
import { $, h, clear, fmtMs } from "./dom.js";
import { api } from "./api.js";
import { store } from "./store.js";
import { highlighted } from "./highlight.js";
import { setGate, meterLoading, meterShow, meterReset, traceLoading, traceShow, traceStop } from "./meter.js";

const CITE = /\[\s*S\d+(?:\s*(?:[,;&-]|and)\s*(?:and\s+)?S?\d+)*\s*\]/g;
let busy = false;
let seq = 0;

export function openAt(doc, page, text) {
  store.pendingHighlight = { doc, page, text };
  location.hash = `#/library/${encodeURIComponent(doc)}/${page}`;
}

export async function initAsk() {
  $("ask-form").addEventListener("submit", (e) => { e.preventDefault(); ask($("q").value); });
  $("q").addEventListener("keydown", (e) => {
    if (e.key === "Escape") { $("q").value = ""; e.stopPropagation(); }
  });
  try {
    const r = await fetch("suggestions.json");
    const list = await r.json();
    const box = $("suggestions");
    for (const s of list) {
      box.append(h("button", { class: "suggestion", type: "button", onclick: () => { $("q").value = s.q; ask(s.q); } },
        s.q, h("span", { class: "tag" }, s.tag)));
    }
  } catch { /* suggestions are optional */ }
}

export function applyGate(health) {
  if (health && health.gate) setGate(health.gate.floor, health.gate.pass);
}

function showOnly(which) {
  for (const id of ["result", "refused", "error"]) $(id).hidden = id !== which;
}

export async function ask(question) {
  const q = (question || "").trim();
  if (!q || busy) return;
  busy = true;
  const mySeq = ++seq;
  $("q").value = q;
  $("ask-btn").disabled = true;
  $("intro").hidden = true;
  $("safety").hidden = true;
  showOnly(null);
  meterLoading(true);
  traceLoading();
  const slow = setTimeout(() => { if (mySeq === seq) $("loading-note").hidden = false; }, 5000);
  try {
    const resp = await api.ask(q);
    const item = { id: Date.now() + "-" + mySeq, q, resp };
    store.history.unshift(item);
    store.current = item.id;
    store.emit();
    render(resp);
  } catch (e) {
    traceStop();
    meterLoading(false);
    meterReset();
    clear($("trace"));
    $("error").textContent = e.status === 503 || /Ollama/.test(e.message)
      ? "The local model is not reachable. Start Ollama (ollama serve) and ask again. " + e.message
      : e.message;
    showOnly("error");
  } finally {
    clearTimeout(slow);
    $("loading-note").hidden = true;
    meterLoading(false);
    $("ask-btn").disabled = false;
    busy = false;
  }
}

// render shows a response (also used to re-show a history item).
export function render(resp) {
  $("intro").hidden = true;
  $("q").value = resp.question || $("q").value;
  if (resp.gate_floor || resp.gate_threshold) setGate(resp.gate_floor, resp.gate_threshold);
  meterShow(resp.top_score || 0, !!(resp.gate && resp.gate.pass));
  traceShow(resp.stages);
  renderSafety(resp);
  if (resp.refused) renderRefused(resp);
  else renderAnswer(resp);
}

function renderSafety(resp) {
  const box = $("safety");
  box.classList.remove("none");
  if (resp.safety && resp.safety_passage) {
    const p = resp.safety_passage;
    $("safety-src").textContent = `from ${p.doc_title || p.doc}, p. ${p.page}`;
    $("safety-text").textContent = p.text;
    clear($("safety-foot")).append(h("button", { type: "button", onclick: () => openAt(p.doc, p.page, p.text) }, "Open at page " + p.page + " →"));
    box.hidden = false;
  } else if (resp.safety) {
    box.classList.add("none");
    $("safety-src").textContent = "";
    $("safety-text").textContent = resp.safety_note || "No emergency procedure for this in the library.";
    clear($("safety-foot"));
    box.hidden = false;
  } else {
    box.hidden = true;
  }
}

function rewritesLine(el, rewrites) {
  if (rewrites && rewrites.length) {
    clear(el).append(h("b", {}, "Rewrote your question as"), rewrites.map((r) => "“" + r + "”").join("  ·  "));
    el.hidden = false;
  } else el.hidden = true;
}

function renderAnswer(resp) {
  const byTag = {};
  for (const c of resp.citations || []) byTag[c.tag] = c;
  const claims = {};

  // Answer text with inline citation chips.
  const p = clear($("answer"));
  const text = resp.answer || "";
  let last = 0, m;
  CITE.lastIndex = 0;
  while ((m = CITE.exec(text)) !== null) {
    p.append(text.slice(last, m.index));
    const upto = text.slice(0, m.index);
    const start = Math.max(upto.lastIndexOf(". "), upto.lastIndexOf("] ")) + 1;
    const claim = upto.slice(start);
    for (const n of m[0].match(/\d+/g)) {
      const tag = "S" + n;
      if (!byTag[tag]) continue;
      claims[tag] = (claims[tag] || "") + " " + claim;
      p.append(h("button", {
        class: "cite", type: "button", dataset: { tag },
        "aria-label": `Source ${tag}: ${byTag[tag].doc_title || byTag[tag].doc}, page ${byTag[tag].page}`,
        onmouseenter: () => focusSource(tag, true), onmouseleave: () => focusSource(tag, false),
        onfocus: () => focusSource(tag, true), onblur: () => focusSource(tag, false),
        onclick: () => { const card = $("src-" + tag); if (card) card.scrollIntoView({ behavior: "smooth", block: "center" }); },
      }, "[" + tag + "]"));
    }
    last = m.index + m[0].length;
  }
  p.append(text.slice(last));

  // Source cards, numbered to match the chips.
  const ol = clear($("sources"));
  const cites = [...(resp.citations || [])].sort((a, b) => Number(a.tag.slice(1)) - Number(b.tag.slice(1)));
  for (const c of cites) {
    ol.append(h("li", { class: "source", id: "src-" + c.tag },
      h("div", { class: "source-head" },
        h("span", { class: "source-tag" }, c.tag),
        h("span", { class: "source-title" }, c.doc_title || c.doc),
        h("span", { class: "source-page" }, "p. " + c.page)),
      h("p", { class: "source-text" }, highlighted(c.text, claims[c.tag] || resp.answer)),
      h("div", { class: "source-foot" },
        h("span", {}, "score " + (c.score || 0).toFixed(2)),
        h("button", { class: "link-btn", type: "button", onclick: () => openAt(c.doc, c.page, c.text) }, "Open at page " + c.page + " →"))));
  }

  const llm = (resp.stages || []).find((s) => s.name === "llm");
  const v = clear($("verified"));
  v.append(h("span", { class: "check" }, "✓ " + cites.length + " citation" + (cites.length === 1 ? "" : "s") + " checked"),
    h("span", {}, "answered in " + fmtMs(resp.latency_ms)),
    llm ? h("span", {}, "model " + fmtMs(llm.ms)) : null);
  rewritesLine($("rewrites"), resp.rewrites);
  showOnly("result");
}

function focusSource(tag, on) {
  const card = $("src-" + tag);
  if (card) card.classList.toggle("on", on);
  document.querySelectorAll(`.cite[data-tag="${tag}"]`).forEach((b) => b.classList.toggle("on", on));
}

const WHY = {
  gate: (r) => [`The best evidence was `, h("span", { class: "mono" }, (r.top_score || 0).toFixed(2)),
    ` — below the gate (`, h("span", { class: "mono" }, `${(r.gate_threshold || 0).toFixed(2)}`),
    `, or ${(r.gate_floor || 0).toFixed(2)} with matching keywords). The model was not asked.`],
  model: () => ["Passages passed the evidence gate, but the model found no answer in them, so it said so instead of guessing."],
  citation_check: () => ["The draft answer did not cite the library correctly, so it was withheld."],
  empty_library: () => ["The library is empty. Run nunatak ingest first."],
};

function renderRefused(resp) {
  const why = clear($("refused-why"));
  why.append(...(WHY[resp.refusal_reason] || WHY.gate)(resp));
  rewritesLine($("refused-rewrites"), resp.rewrites);
  const ol = clear($("nearest"));
  for (const n of resp.nearest || []) {
    ol.append(h("li", {},
      h("div", { class: "meta" }, h("span", {}, (n.doc_title || n.doc) + " · p. " + n.page), h("span", {}, "score " + (n.score || 0).toFixed(2))),
      h("p", {}, n.text.length > 280 ? n.text.slice(0, 280) + "…" : n.text),
      h("button", { class: "link-btn", type: "button", onclick: () => openAt(n.doc, n.page, n.text) }, "Open at page " + n.page + " →")));
  }
  $("nearest-box").hidden = !(resp.nearest && resp.nearest.length);
  $("nearest-box").open = false;
  showOnly("refused");
}

export function showHistory(id) {
  const item = store.history.find((x) => x.id === id);
  if (!item) return;
  store.current = id;
  store.emit();
  if (location.hash.startsWith("#/ask") === false) location.hash = "#/ask";
  render(item.resp);
}
