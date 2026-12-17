// The Insights view: library stats, usage stats and the last eval run.
import { $, h, clear, fmtMs, fmtBytes, fmtInt, dateTime, ago } from "./dom.js";
import { api } from "./api.js";
import { store } from "./store.js";
import { barsH, histogram, lines, stacked } from "./charts.js";

const tile = (k, v, sub) => h("div", { class: "tile" }, h("div", { class: "k" }, k), h("div", { class: "v" }, v), sub ? h("div", { class: "s" }, sub) : null);
const chart = (title, caption, body, wide) => h("figure", { class: "chart" + (wide ? " wide" : ""), style: "margin:0" },
  h("h3", {}, title), h("figcaption", { class: "cap" }, caption), body);
const legend = (items) => h("div", { class: "legend" }, items.map(([name, color]) => h("span", {}, h("i", { style: `background:var(${color})` }), name)));
const empty = (msg) => h("p", { class: "empty-chart" }, msg);
const secs = (ms) => (ms / 1000).toFixed(ms < 10000 ? 2 : 1) + " s";

export async function showInsights() {
  const root = clear($("insights"));
  root.append(h("p", { class: "search-meta" }, "Loading…"));
  const [stats, evalRes] = await Promise.all([api.stats().catch(() => ({})), api.evalLatest().catch(() => null)]);
  const gate = (store.health && store.health.gate) || { floor: 0.58, pass: 0.68 };
  clear(root);
  root.append(librarySection(stats.library), usageSection(stats.usage, gate), evalSection(evalRes));
}

function librarySection(lib) {
  const sec = h("section", { "aria-labelledby": "ins-lib" }, h("h2", { class: "section-title", id: "ins-lib", style: "margin-top:0" }, "Library"));
  if (!lib) return sec.append(empty("Library statistics are not available.")), sec;
  sec.append(h("div", { class: "tiles" },
    tile("Documents", fmtInt(lib.documents)),
    tile("Pages", fmtInt(lib.pages)),
    tile("Passages", fmtInt(lib.passages), "~800 characters each"),
    tile("Words", fmtInt(lib.words), "as indexed"),
    tile("Index on disk", fmtBytes(lib.index_bytes), "JSON + HNSW graph"),
    tile("Embedding dims", fmtInt(lib.dims), lib.vector_index + " vector index"),
    tile("Last ingest", ago(lib.last_ingest), dateTime(lib.last_ingest))));
  const per = lib.per_doc.map((d) => ({ label: d.title, value: d.passages }));
  const hist = lib.length_hist.map((v, i) => ({ label: i === lib.length_hist.length - 1 ? `${i * 100}+` : `${i * 100}`, values: [v] }));
  sec.append(h("div", { class: "charts" },
    chart("Passages per document", "How many indexed passages each document contributes to retrieval.", barsH(per, { color: "--glacier" })),
    chart("Passage length", "Passages by length in characters (chunks target ~800 with ~150 overlap; page ends make shorter ones).",
      histogram(hist, [{ name: "passages", color: "--glacier" }], { xLabel: "characters (bucket start)", yLabel: "passages" }))));
  return sec;
}

function usageSection(u, gate) {
  const sec = h("section", { "aria-labelledby": "ins-use" });
  const head = h("h2", { class: "section-title", id: "ins-use" }, "Usage");
  sec.append(head);
  if (!u) return sec.append(empty("Usage statistics are not available.")), sec;
  const resetBtn = h("button", { class: "btn danger", type: "button", onclick: () => $("confirm-reset").showModal() }, "Reset stats");
  sec.append(h("div", { class: "table-tools" },
    h("p", { class: "privacy" }, `Since ${dateTime(u.since)}. Question text is never written to disk: only outcome, scores, timings and cited pages.`),
    resetBtn));
  sec.append(h("div", { class: "tiles" },
    tile("Questions", fmtInt(u.questions)),
    tile("Answered", fmtInt(u.answered)),
    tile("Refused", fmtInt(u.refused), u.questions ? u.refused_pct.toFixed(0) + "% of questions" : ""),
    tile("Safety triggers", fmtInt(u.safety)),
    tile("Avg answer", u.answered ? secs(u.avg_answer_ms) : "—", "end to end"),
    tile("Avg refusal", u.refused ? fmtMs(u.avg_refusal_ms) : "—", "most skip the LLM"),
    tile("Model cold load", u.cold_load_ms ? secs(u.cold_load_ms) : "—", "first LLM call this session")));

  const recs = u.records || [];
  const charts = h("div", { class: "charts" });
  sec.append(charts);

  // Evidence distribution: the key chart.
  const LO = 0.4, STEP = 0.025, N = 24;
  const bins = Array.from({ length: N }, (_, i) => ({ label: (LO + i * STEP).toFixed(2), values: [0, 0] }));
  for (const r of recs) {
    const i = Math.max(0, Math.min(N - 1, Math.floor((r.score - LO) / STEP)));
    bins[i].values[r.outcome === "answered" ? 0 : 1]++;
  }
  charts.append(chart("Evidence score distribution",
    "Top evidence (cosine) per question. Answered questions should sit right of the gate, refused ones left of it; the gap between them is the margin of safety.",
    recs.length ? h("div", {}, histogram(bins, [{ name: "answered", color: "--glacier" }, { name: "refused", color: "--muted-red" }], {
      xLabel: "top evidence score (cosine)", yLabel: "questions", tickEvery: 4, width: 1200, height: 280,
      vlines: [{ at: (gate.floor - LO) / STEP, label: "floor " + gate.floor.toFixed(2), color: "--frost", dash: true },
        { at: (gate.pass - LO) / STEP, label: "gate " + gate.pass.toFixed(2), color: "--ice" }],
    }), legend([["answered", "--glacier"], ["refused", "--muted-red"]])) : empty("Ask some questions to see the distribution."), true));

  // Latency over time.
  const last = recs.slice(-50);
  charts.append(chart("Latency, last 50 questions", "Search, model and total time per question, oldest to latest (refusals skip the model).",
    last.length ? h("div", {}, lines([
      { name: "total", color: "--ice", values: last.map((r) => r.total_ms / 1000), dash: true },
      { name: "LLM", color: "--glacier", values: last.map((r) => (r.stages.llm ?? null) && r.stages.llm / 1000) },
      { name: "search", color: "--verified", values: last.map((r) => (r.stages.search ?? 0) / 1000) },
    ], { xLabel: "questions", yLabel: "seconds", fmt: (v) => v.toFixed(1) }), legend([["total", "--ice"], ["LLM", "--glacier"], ["search", "--verified"]])) : empty("No questions yet.")));

  // Most cited.
  const ranked = (items, label) => {
    if (!items.length) return empty("Nothing cited yet.");
    const max = Math.max(...items.map((i) => i.count));
    return h("ol", { class: "ranked" }, items.map((i) => h("li", {},
      h("div", {}, h("div", { class: "lbl" }, label(i)), h("div", { class: "bar", style: `width:${(100 * i.count) / max}%` })),
      h("span", { class: "n" }, i.count))));
  };
  charts.append(chart("Most-cited documents and pages", "Which sources answers actually rely on.",
    h("div", { style: "display:grid;grid-template-columns:1fr 1fr;gap:24px" },
      ranked(u.top_docs.slice(0, 6), (i) => i.doc), ranked(u.top_pages.slice(0, 6), (i) => `${i.doc} · p. ${i.page}`))));

  // Pipeline breakdown.
  const order = [["search", "--verified"], ["expand", "--frost"], ["gate", "--ice"], ["safety", "--frost"], ["llm", "--glacier"], ["citation_check", "--line"]];
  const segs = order.filter(([n]) => u.stage_avg_ms[n] != null).map(([n, c]) => ({ name: n === "llm" ? "LLM" : n.replace("_", " "), value: u.stage_avg_ms[n], color: c }));
  charts.append(chart("Pipeline breakdown", "Average time per stage when it runs. The model dominates; retrieval and the gate cost milliseconds.",
    segs.length ? h("div", {}, stacked(segs), h("div", { class: "legend", style: "margin-top:12px" },
      segs.map((g) => h("span", {}, h("i", { style: `background:var(${g.color})` }), `${g.name} ${fmtMs(g.value)}`)))) : empty("No questions yet."), true));
  return sec;
}

function evalSection(ev) {
  const sec = h("section", { "aria-labelledby": "ins-eval" }, h("h2", { class: "section-title", id: "ins-eval" }, "Evaluation"));
  if (!ev) return sec.append(empty("No eval results yet. Run: nunatak eval --ablation")), sec;
  const s = ev.summary;
  sec.append(h("p", { class: "privacy" }, `Last run ${dateTime(ev.when)}. ${ev.meta.split("\n")[0].replace(/`/g, "")}`));
  sec.append(h("div", { class: "tiles" },
    tile("Answerable correct", `${s.answerable_correct}/${s.answerable}`, "cites the expected page ±1"),
    tile("Refusals correct", `${s.refuse_correct}/${s.refuse}`, "said Not in the library"),
    tile("Citation accuracy", (100 * s.citation_accuracy).toFixed(0) + "%", `${s.citation_correct}/${s.citation_total} citations`),
    tile("Avg latency", secs(s.avg_latency_ms), "warm model"),
    ev.cold_load ? tile("Cold load", secs(ev.cold_load.chat_ms), "chat model, measured by eval") : null));

  if (ev.ablation && ev.ablation.length) {
    sec.append(h("div", { class: "chart", style: "margin-top:16px" }, h("h3", {}, "Ablation"),
      h("p", { class: "cap" }, "Each row adds one component to the one above."),
      h("table", { class: "data" },
        h("thead", {}, h("tr", {}, h("th", {}, "Setup"), h("th", { class: "num" }, "Answers"), h("th", { class: "num" }, "Refusals"), h("th", { class: "num" }, "Citation accuracy"), h("th", { class: "num" }, "Avg latency"))),
        h("tbody", {}, ev.ablation.map((a) => h("tr", {},
          h("td", {}, a.name), h("td", { class: "num" }, `${a.answerable_correct}/${a.answerable}`), h("td", { class: "num" }, `${a.refuse_correct}/${a.refuse}`),
          h("td", { class: "num" }, (100 * a.citation_accuracy).toFixed(0) + "%"), h("td", { class: "num" }, secs(a.avg_latency_ms))))))));
  }

  const tbody = h("tbody");
  const only = h("input", { type: "checkbox" });
  const fill = () => {
    clear(tbody);
    for (const q of ev.questions.filter((q) => !only.checked || !q.correct)) {
      tbody.append(h("tr", {},
        h("td", {}, q.q),
        h("td", { class: "mono" }, q.expect === "answer" ? q.want : "refuse"),
        h("td", { class: "mono" }, q.refused ? "refused (" + q.reason + ")" : "answered"),
        h("td", { class: "num" }, q.score.toFixed(2)),
        h("td", { class: q.correct ? "pass" : "fail" }, q.correct ? "✓ pass" : "✕ fail"),
        h("td", { class: "mono" }, q.cited.join(", ") || "—")));
    }
    if (!tbody.children.length) tbody.append(h("tr", {}, h("td", { colspan: 6, class: "mono" }, "No failures.")));
  };
  only.addEventListener("change", fill);
  fill();
  sec.append(h("div", { class: "chart", style: "margin-top:16px" },
    h("div", { class: "table-tools" }, h("h3", {}, `Per question (${ev.questions.length})`), h("label", { class: "check-label" }, only, "Fails only")),
    h("table", { class: "data" },
      h("thead", {}, h("tr", {}, h("th", {}, "Question"), h("th", {}, "Expected"), h("th", {}, "Actual"), h("th", { class: "num" }, "Score"), h("th", {}, "Result"), h("th", {}, "Cited"))),
      tbody)));
  return sec;
}

export function initInsights() {
  $("reset-cancel").addEventListener("click", () => $("confirm-reset").close());
  $("reset-ok").addEventListener("click", async () => {
    $("confirm-reset").close();
    await api.resetStats().catch(() => {});
    showInsights();
  });
}
