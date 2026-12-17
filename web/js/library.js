// The Library view: document list, retrieve-only search, and the reader
// (original PDF beside the text exactly as indexed).
import { $, h, clear, fmtBytes, fmtInt, dateTime, fmtMs } from "./dom.js";
import { api, fileURL } from "./api.js";
import { store } from "./store.js";
import { overlap, highlighted } from "./highlight.js";
import { openAt } from "./ask.js";

let docs = [];
let reader = { id: null, pages: null, page: 1 };
let observer = null;

export async function loadDocs() {
  const data = await api.library();
  docs = data.documents || [];
  return docs;
}
export const getDocs = () => docs;

export function initLibrary() {
  $("lib-filter").addEventListener("input", renderDocs);
  $("lib-sort").addEventListener("change", renderDocs);
  $("lib-search-form").addEventListener("submit", (e) => { e.preventDefault(); search($("lib-q").value); });
  $("lib-q").addEventListener("input", () => { if (!$("lib-q").value.trim()) $("lib-hits-wrap").hidden = true; });
  $("reader-back").addEventListener("click", () => { location.hash = "#/library"; });
  $("pg").addEventListener("change", () => goPage(Number($("pg").value), true));
  $("pg-prev").addEventListener("click", () => goPage(reader.page - 1, true));
  $("pg-next").addEventListener("click", () => goPage(reader.page + 1, true));
}

function renderDocs() {
  const f = $("lib-filter").value.trim().toLowerCase();
  const sort = $("lib-sort").value;
  let list = docs.filter((d) => !f || d.title.toLowerCase().includes(f) || d.id.includes(f) || d.tags.some((t) => t.includes(f)));
  list = list.sort((a, b) => sort === "pages" ? b.pages - a.pages : sort === "chunks" ? b.chunks - a.chunks : a.title.localeCompare(b.title));
  const grid = clear($("docs"));
  if (!list.length) grid.append(h("p", { class: "search-meta" }, "No documents match."));
  for (const d of list) {
    grid.append(h("button", { class: "doc", type: "button", onclick: () => { location.hash = `#/library/${encodeURIComponent(d.id)}/1`; } },
      h("div", { class: "tags" }, d.tags.map((t) => h("span", { class: "tagchip" + (t === "safety" ? " tag-safety" : "") }, t))),
      h("h3", {}, d.title),
      h("span", { class: "file" }, d.file),
      h("p", { class: "preview" }, d.preview),
      h("dl", {},
        h("div", {}, h("dt", {}, "Pages"), h("dd", {}, d.pages)),
        h("div", {}, h("dt", {}, "Passages"), h("dd", {}, d.chunks)),
        h("div", {}, h("dt", {}, "Size"), h("dd", {}, fmtBytes(d.size))),
        h("div", {}, h("dt", {}, "Ingested"), h("dd", { title: dateTime(d.ingested) }, new Date(d.ingested).toLocaleDateString("en-GB", { day: "2-digit", month: "short" }))))));
  }
}

export async function showList() {
  $("reader-view").hidden = true;
  $("lib-list").hidden = false;
  $("pdf").removeAttribute("src");
  if (!docs.length) await loadDocs().catch(() => {});
  renderDocs();
}

async function search(q) {
  q = q.trim();
  if (!q) return;
  const wrap = $("lib-hits-wrap");
  wrap.hidden = false;
  $("lib-hits-meta").textContent = "Searching…";
  const ol = clear($("lib-hits"));
  try {
    const res = await api.search(q, 10);
    $("lib-hits-meta").textContent = `${res.hits.length} passages · retrieve only, no LLM · ${fmtMs(res.ms)} · gate would ${res.gate.pass ? "pass" : "refuse"} (${res.gate.rule})`;
    for (const hit of res.hits) {
      ol.append(h("li", {}, h("button", { class: "hit", type: "button", onclick: () => openAt(hit.doc, hit.page, hit.text) },
        h("div", { class: "meta" }, h("span", {}, h("b", {}, hit.doc_title), " · p. " + hit.page), h("span", {}, "score " + hit.score.toFixed(2))),
        h("p", { class: "hit-text" }, highlighted(hit.text.length > 360 ? hit.text.slice(0, 360) + "…" : hit.text, q)))));
    }
  } catch (e) {
    $("lib-hits-meta").textContent = "Search failed: " + e.message;
  }
}

// --- reader ---

export async function showReader(id, page) {
  $("lib-list").hidden = true;
  $("reader-view").hidden = false;
  if (reader.id !== id) {
    reader = { id, pages: null, page: 1 };
    clear($("reader")).append(h("p", { class: "no-text" }, "Loading…"));
    try {
      reader.pages = await api.pages(id);
    } catch (e) {
      clear($("reader")).append(h("p", { class: "no-text" }, "Could not load this document: " + e.message));
      return;
    }
    renderReader();
  }
  goPage(page || 1, false, true);
}

function renderReader() {
  const dp = reader.pages;
  $("reader-title").textContent = dp.title;
  $("pg-total").textContent = dp.pages;
  $("pg").max = dp.pages;
  const box = clear($("reader"));
  let chunks = 0;
  for (const p of dp.items) {
    box.append(h("div", { class: "page-div", id: "rp-" + p.page, dataset: { page: p.page } }, "PAGE " + p.page));
    if (!p.segments.length) {
      box.append(h("p", { class: "no-text" }, "No extractable text on this page (scanned image, or filtered out by --lang)."));
      continue;
    }
    const para = h("p", {});
    for (const s of p.segments) {
      chunks++;
      const label = s.chunk_id.split("#").slice(1).join(" ");
      para.append(h("span", { class: "chunk-mark", title: s.chunk_id + (s.overlap ? ` · ${s.overlap} characters shared with the previous chunk are not repeated` : "") }, label), " ",
        h("span", { class: "seg", dataset: { chunk: s.chunk_id, page: p.page } }, s.text), " ");
    }
    box.append(para);
  }
  $("reader-chunks").textContent = chunks + " chunks";
  if (observer) observer.disconnect();
  observer = new IntersectionObserver((entries) => {
    for (const e of entries) {
      if (e.isIntersecting) {
        const n = Number(e.target.dataset.page);
        $("pg").value = n;
        document.querySelectorAll(".page-div").forEach((d) => d.classList.toggle("current", Number(d.dataset.page) === n));
      }
    }
  }, { root: $("reader"), rootMargin: "0px 0px -70% 0px" });
  box.querySelectorAll(".page-div").forEach((d) => observer.observe(d));
}

// goPage moves both panes to page n.
function goPage(n, updateHash, first) {
  const dp = reader.pages;
  if (!dp) return;
  n = Math.max(1, Math.min(dp.pages || 1, Number(n) || 1));
  const changed = n !== reader.page || first;
  reader.page = n;
  $("pg").value = n;
  if (updateHash) history.replaceState(null, "", `#/library/${encodeURIComponent(reader.id)}/${n}`);

  // Left pane: the browser's own PDF viewer, at page n.
  const url = fileURL(reader.id, n);
  $("pdf-open").href = url;
  $("pdf-open2").href = url;
  const canPDF = navigator.pdfViewerEnabled !== false;
  $("pdf").hidden = !canPDF;
  $("pdf-fallback").hidden = canPDF;
  if (canPDF && (changed || !$("pdf").getAttribute("src"))) $("pdf").src = url;

  // Right pane: scroll to the page and highlight a pending passage.
  document.querySelectorAll("#reader mark.passage").forEach((m) => m.replaceWith(...m.childNodes));
  const hl = store.pendingHighlight;
  let target = $("rp-" + n);
  if (hl && hl.doc === reader.id && hl.page === n) {
    store.pendingHighlight = null;
    let best = null, score = 0;
    document.querySelectorAll(`#reader .seg[data-page="${n}"]`).forEach((seg) => {
      const s = overlap(seg.textContent, hl.text);
      if (s > score) { score = s; best = seg; }
    });
    if (best) {
      const mark = h("mark", { class: "passage" });
      best.replaceWith(mark);
      mark.append(best);
      target = mark;
    }
  }
  if (target) target.scrollIntoView({ block: target.tagName === "MARK" ? "center" : "start" });
}

export function drawerList(onPick) {
  const ul = clear($("drawer-list"));
  for (const d of docs) {
    ul.append(h("li", {}, h("button", { type: "button", onclick: () => onPick(d) },
      h("span", { class: "t" }, d.title),
      h("span", { class: "m" }, `${d.pages} pages · ${fmtInt(d.chunks)} passages · ${d.tags.join(", ") || "untagged"}`))));
  }
}
