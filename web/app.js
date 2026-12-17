// Nunatak UI. Plain JS, no dependencies, no network calls beyond this server.
(function () {
  "use strict";

  const $ = (id) => document.getElementById(id);
  const form = $("ask-form");
  const q = $("q");
  const btn = $("ask-btn");

  const EXAMPLES = [
    "Can military bases be built in Antarctica?",
    "Who has sovereignty over Svalbard?",
    "Are mineral resource activities allowed in Antarctica?",
    "How do I treat frostbite?",
    "What is the boiling point of diesel at -40°C?",
  ];

  const REASONS = {
    gate: "No passage in the library is close enough to this question.",
    model: "The model found no answer in the retrieved passages.",
    citation_check: "The draft answer was rejected because it did not cite the library correctly.",
    empty_library: "The library is empty. Run `nunatak ingest` first.",
  };

  // --- health badge ---
  async function loadHealth() {
    const el = $("health");
    try {
      const r = await fetch("api/health");
      const h = await r.json();
      const ready = h.ollama && h.ollama.reachable && h.models_ready.chat && h.models_ready.embed;
      el.textContent = ready
        ? `${h.chat_model} · ${h.chunks} passages · ${h.documents.length} docs`
        : (h.ollama && h.ollama.reachable ? "Model missing: see server log" : "Ollama not running");
      el.className = "badge " + (ready ? "ok" : "bad");
      showBanner(h);
      el.title = ready ? `Embeddings: ${h.embed_model}. Documents: ${h.documents.join(", ")}` : (h.ollama.error || "");
    } catch (e) {
      el.textContent = "Server unreachable";
      el.className = "badge bad";
      showBanner(null);
    }
  }

  // Banner when Ollama or a model is unavailable. The server re-checks every
  // 5 s; so does this page, and the banner clears by itself.
  function showBanner(h) {
    const b = document.getElementById("banner");
    let html = "";
    if (!h) {
      html = "<strong>Nunatak server unreachable.</strong> Is <code>nunatak serve</code> still running?";
    } else if (!h.ollama.reachable) {
      html = "<strong>Ollama is not running.</strong> Answers are unavailable until it starts: run <code>ollama serve</code> or open Ollama. Retrying every 5 s.";
    } else if (!h.models_ready.chat || !h.models_ready.embed) {
      const missing = [];
      if (!h.models_ready.chat) missing.push(h.chat_model);
      if (!h.models_ready.embed) missing.push(h.embed_model);
      html = "<strong>Model missing.</strong> Run " + missing.map((m) => "<code>ollama pull " + m.replace(/[<>&"]/g, "") + "</code>").join(" and ") + ".";
    } else if (h.chunks === 0) {
      html = "<strong>The library is empty.</strong> Run <code>nunatak ingest --lang en</code>.";
    }
    b.innerHTML = html;
    b.hidden = html === "";
  }

  // --- examples ---
  for (const ex of EXAMPLES) {
    const b = document.createElement("button");
    b.type = "button";
    b.textContent = ex;
    b.addEventListener("click", () => { q.value = ex; ask(); });
    $("examples").appendChild(b);
  }

  // --- passage dialog ---
  let current = { byTag: {}, claims: {}, question: "" };
  // --- highlighting: find the passage sentence that supports a claim ---
  const STOP = new Set("the of and to in a is be shall by for with as on that this or any which are from at it all their such its an have has not other may will these those under between each can do does what how who when where why there if into than then them they you your".split(" "));
  function words(s) {
    return (s.toLowerCase().match(/[a-z0-9]+/g) || []).filter((w) => w.length > 2 && !STOP.has(w));
  }
  function sentencesOf(text) {
    return text.match(/[^.!?;]+[.!?;]*\s*/g) || [text];
  }
  // bestSentence returns the index of the passage sentence sharing the most
  // words with the claim (ties: the earlier sentence), or -1.
  function bestSentence(sents, claim) {
    const want = new Set(words(claim || ""));
    let best = -1, bestScore = 0;
    sents.forEach((s, i) => {
      const score = words(s).filter((w) => want.has(w)).length;
      if (score > bestScore) { best = i; bestScore = score; }
    });
    return best;
  }

  function openPassage(tag, claim) {
    const c = current.byTag[tag];
    if (!c) return;
    $("p-tag").textContent = c.tag;
    $("p-doc").textContent = c.doc;
    $("p-page").textContent = "page " + c.page;
    const box = $("p-text");
    box.textContent = "";
    const sents = sentencesOf(c.text);
    const hit = bestSentence(sents, claim || current.claims[tag] || current.question);
    sents.forEach((s, i) => {
      if (i === hit) {
        const mark = document.createElement("mark");
        mark.textContent = s;
        box.appendChild(mark);
      } else {
        box.appendChild(document.createTextNode(s));
      }
    });
    $("p-note").textContent = hit >= 0 ? "Highlighted: the sentence that best matches the cited claim." : "";
    $("passage").showModal();
    const m = box.querySelector("mark");
    if (m) m.scrollIntoView({ block: "center" });
  }

  function chip(c, inline) {
    const b = document.createElement("button");
    b.type = "button";
    b.className = "chip" + (inline ? " inline" : "");
    b.textContent = inline ? c.tag : `${c.tag} · ${c.doc}, p.${c.page}`;
    b.title = `${c.doc}, page ${c.page}`;
    b.addEventListener("click", () => openPassage(c.tag, inline ? b.dataset.claim : undefined));
    return b;
  }

  // Render answer text, turning [S1] / [S1, S2] into clickable chips.
  // Each chip remembers the sentence it supports, for highlighting.
  function renderAnswer(el, text, byTag) {
    el.textContent = "";
    current.claims = {};
    const re = /\[\s*S\d+(?:\s*(?:[,;&-]|and)\s*(?:and\s+)?S?\d+)*\s*\]/g;
    let last = 0, m;
    while ((m = re.exec(text)) !== null) {
      el.appendChild(document.createTextNode(text.slice(last, m.index)));
      // The claim is the text since the previous sentence end.
      const upto = text.slice(0, m.index);
      const start = Math.max(upto.lastIndexOf(". "), upto.lastIndexOf("] ")) + 1;
      const claim = upto.slice(start);
      for (const n of m[0].match(/\d+/g)) {
        const c = byTag["S" + n];
        if (!c) continue;
        const b = chip(c, true);
        b.dataset.claim = claim;
        current.claims[c.tag] = (current.claims[c.tag] || "") + " " + claim;
        el.appendChild(b);
      }
      last = m.index + m[0].length;
    }
    el.appendChild(document.createTextNode(text.slice(last)));
  }

  function show(res) {
    current.byTag = {};
    current.claims = {};
    current.question = res.question;
    const rw = $("rewrites");
    if (res.rewrites && res.rewrites.length) {
      rw.textContent = "Rewrote your question as: " + res.rewrites.map((r) => "“" + r + "”").join(", ");
      rw.hidden = false;
    } else {
      rw.hidden = true;
    }
    for (const c of res.citations) current.byTag[c.tag] = c;

    const safety = $("safety");
    safety.classList.remove("none");
    if (res.safety && res.safety_passage) {
      const p = res.safety_passage;
      $("safety-src").textContent = `Word for word from ${p.doc}, page ${p.page}`;
      $("safety-text").textContent = p.text;
      safety.hidden = false;
    } else if (res.safety) {
      // A safety question with no passage that passes the gate on its own.
      $("safety-src").textContent = res.safety_note || "No emergency procedure for this in the library.";
      $("safety-text").textContent = "";
      safety.classList.add("none");
      safety.hidden = false;
    } else {
      safety.hidden = true;
    }

    const answer = $("answer");
    const text = $("answer-text");
    answer.classList.toggle("refused", res.refused);
    if (res.refused) {
      text.textContent = res.answer;
      const why = document.createElement("span");
      why.className = "why";
      why.textContent = REASONS[res.refusal_reason] || "";
      text.appendChild(why);
    } else {
      renderAnswer(text, res.answer, current.byTag);
    }

    const chips = $("chips");
    chips.textContent = "";
    for (const c of res.citations) chips.appendChild(chip(c, false));

    const secs = (res.latency_ms / 1000).toFixed(1);
    $("meta").textContent = `${secs} s · best match ${res.top_score.toFixed(2)}` + (res.safety ? " · safety mode" : "");
    $("result").hidden = false;
  }

  async function ask() {
    const question = q.value.trim();
    if (!question) return;
    btn.disabled = true;
    btn.textContent = "Searching…";
    $("error").hidden = true;
    try {
      const r = await fetch("api/ask", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ question }),
      });
      const body = await r.json();
      if (!r.ok) throw new Error(body.error || `HTTP ${r.status}`);
      show(body);
    } catch (e) {
      $("error").textContent = e.message;
      $("error").hidden = false;
    } finally {
      btn.disabled = false;
      btn.textContent = "Ask";
    }
  }

  form.addEventListener("submit", (e) => { e.preventDefault(); ask(); });
  q.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); ask(); }
  });
  // "/" focuses the question box from anywhere on the page.
  document.addEventListener("keydown", (e) => {
    if (e.key === "/" && document.activeElement !== q && !$("passage").open) { e.preventDefault(); q.focus(); }
  });

  // --- sync panel ---
  function ago(iso) {
    const s = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
    if (s < 60) return "just now";
    if (s < 3600) return Math.round(s / 60) + " min ago";
    if (s < 86400) return Math.round(s / 3600) + " h ago";
    return new Date(iso).toLocaleString();
  }

  let syncing = false;
  async function loadSync() {
    try {
      const r = await fetch("api/sync/status");
      const s = await r.json();
      $("sync-docs").textContent = s.documents !== undefined ? `${s.documents} documents · ${s.chunks} passages` : "";
      $("sync-last").textContent = s.last_sync ? "last sync " + ago(s.last_sync) : "never synced";
      const st = $("sync-station");
      if (!s.configured) {
        st.textContent = "no base station configured";
        st.className = "muted";
      } else if (s.reachable) {
        st.textContent = "station reachable (" + s.remote_files + " files)";
        st.className = "ok";
      } else {
        st.textContent = "station not reachable";
        st.className = "bad";
      }
      st.title = s.station || "Start serve with --station http://<host>:9000";
      $("sync-btn").disabled = syncing || s.running || !s.configured || !s.reachable;
    } catch (e) {
      $("sync-btn").disabled = true;
    }
  }

  $("sync-btn").addEventListener("click", async () => {
    syncing = true;
    $("sync-btn").disabled = true;
    $("sync-btn").textContent = "Syncing…";
    const msg = $("sync-msg");
    msg.hidden = false;
    msg.textContent = "Comparing libraries with the base station…";
    try {
      const r = await fetch("api/sync", { method: "POST" });
      const body = await r.json();
      if (!r.ok) throw new Error(body.error || `HTTP ${r.status}`);
      msg.textContent = body.in_sync || body.downloaded.length === 0
        ? "Already up to date."
        : `Downloaded ${body.downloaded.join(", ")}; re-indexed ${body.reindexed.length} document(s).`;
      loadHealth();
    } catch (e) {
      msg.textContent = "Sync failed: " + e.message;
    } finally {
      syncing = false;
      $("sync-btn").textContent = "Sync now";
      loadSync();
    }
  });

  loadHealth();
  loadSync();
  setInterval(loadSync, 10000);
  setInterval(loadHealth, 5000);
})();
