# Nunatak

**An offline librarian for polar field teams.** Ask a question in plain language and Nunatak answers from a small local library of PDFs (treaties, cold-injury guidance), citing the document and page for every claim. When the library doesn't cover the question, it says **"Not in the library."** instead of guessing.

It runs on one laptop with the internet switched off: one Go binary, a local LLM through [Ollama](https://ollama.com), and an optional base station on the camp LAN that keeps field laptops' libraries in sync. Built for HackNorth problem 2.4, *The Polar Librarian*.

## Setup

1. **Install Go** 1.24 or newer: https://go.dev/dl/
2. **Install Ollama** (https://ollama.com/download), start it, and pull the two models:
   ```sh
   ollama pull qwen3:8b            # answers (~5 GB)
   ollama pull nomic-embed-text    # embeddings (~270 MB)
   ```
   On machines with less free memory, use `ollama pull qwen3:4b` and `--chat-model qwen3:4b`.
3. **Fetch the library** (the only step that needs the internet):
   ```powershell
   .\scripts\fetch-library.ps1     # Windows
   ```
   ```sh
   sh scripts/fetch-library.sh     # macOS / Linux / Git Bash
   ```
   This downloads the Svalbard Treaty, the Antarctic Treaty, its Environmental Protocol and two cold-injury guides. See [library/README.md](library/README.md) for sources.
4. **Build and ingest:**
   ```sh
   go build -o nunatak.exe ./cmd/nunatak      # Windows (nunatak on macOS / Linux)
   ./nunatak.exe ingest --lang en
   ```

From here on you can switch the internet off.

## Demo

```sh
./nunatak.exe serve --port 8080           # open http://127.0.0.1:8080
```

Try: *"Is mining allowed in Antarctica?"* (casual wording, cited answer), *"Do both the Svalbard Treaty and the Antarctic Treaty restrict military use?"* (two documents), *"How should I treat frostbite?"* (safety box), *"Someone fell into a crevasse, what do we do?"* (no procedure in the library), and *"How many research stations does India operate in Antarctica?"* (rewritten, then refused).

Sync demo with two terminals:
```sh
./nunatak.exe station --library ./station-library --port 9000     # base station
./nunatak.exe serve --port 8080 --station http://127.0.0.1:9000   # field laptop: use "Sync now"
```

## The UI

![Answer with citations](docs/screenshots/02-answered-1920x1080.png)

The web UI is a "polar night instrument" (design tokens in [web/DESIGN.md](web/DESIGN.md)). It has three views:

- **Ask.** A command-line input sits above an **evidence meter**, which shows the top evidence score against the gate's floor and pass thresholds. Under it, a **pipeline trace** shows each stage live (`search 86 ms → gate ✓ → LLM 9.9 s → citations ✓`). Answers have inline citation chips linked to numbered source cards. Refusals show the closest passages that were found but not used. The safety panel is the only place expedition orange appears.
- **Library.** Documents with filter and sort, retrieve-only passage search (no LLM), and a reader. The reader shows the original PDF in the browser's own viewer beside the text exactly as Nunatak indexed it, with chunk markers. Every citation's "Open at page" lands there with the passage highlighted.
- **Insights.** Library and usage statistics in hand-drawn SVG charts, including the evidence-score distribution against the gate, plus the last eval run and its ablation. Usage statistics never store question text. They're kept in `data/stats.json` and can be reset.

Everything is embedded in the binary: Inter and JetBrains Mono are bundled with their OFL licences (`web/fonts/`), there are no CDN links, and the browser makes no external requests. Screenshots at 1920×1080 and 1366×768 are in [docs/screenshots](docs/screenshots). `scripts/ui-test.js` regenerates them and checks the UI (optional, dev only).

## Commands

| Command | What it does |
|---|---|
| `nunatak ingest [--library ./library] [--lang en]` | PDFs → pages → chunks → embeddings → `data/index.json` plus the HNSW graph `data/index.hnsw`. `--lang en` drops non-English sentences. |
| `nunatak serve [--port 8080] [--host 127.0.0.1] [--station URL]` | Web UI and HTTP API. Starts even if Ollama is down, and re-checks it every 5 s. |
| `nunatak ask "question" [--json] [--retrieve-only [--safety]]` | One-shot answer on the command line. `--retrieve-only` shows the gate decision and ranked passages without an answer. |
| `nunatak eval [--ablation]` | Scores `eval/questions.json` and writes `eval/results.md` and `eval/results.json` (shown in Insights). `--ablation` runs five setups. |
| `nunatak tune` | Replays the evidence gate over a sweep of thresholds (no LLM calls). |
| `nunatak bench [--synthetic N]` | HNSW recall@5 against brute force, and query latency for both. |
| `nunatak station --library DIR [--port 9000]` | Serves a library to field laptops on the LAN. |
| `nunatak sync --from http://host:9000` | Downloads new or changed files and re-indexes only those documents. |

Flags shared by every command (some also set by environment variables):

| Flag | Env | Default |
|---|---|---|
| `--ollama` | `NUNATAK_OLLAMA_URL` | `http://localhost:11434` |
| `--chat-model` | `NUNATAK_CHAT_MODEL` | `qwen3:8b` |
| `--embed-model` | `NUNATAK_EMBED_MODEL` | `nomic-embed-text` |
| `--keep-alive` | `NUNATAK_KEEP_ALIVE` | `30m` (how long Ollama keeps models loaded) |
| `--index` | `NUNATAK_INDEX` | `data/index.json` |
| `--library` | | `library` |
| `--vector-index` | | `hnsw` (or `brute`) |
| `--hnsw-m`, `--hnsw-ef-construction`, `--hnsw-ef-search` | | `16`, `200`, `64` |
| `--gate-floor`, `--gate-pass`, `--gate-bm25` | `NUNATAK_GATE_PASS` (pass) | `0.58`, `0.68`, `1.5` |
| `--min-score` | | alias for `--gate-pass` |
| `--expand`, `--expand-band` | | `true`, `0.10` |
| `--synonyms` | | `data/synonyms.json` |
| `--top-k` | | `5` |

### HTTP API

- `POST /api/ask` with `{"question": "..."}` returns `answer`, `refused`, `refusal_reason`, `safety`, `safety_passage` or `safety_note`, `citations: [{tag, doc, page, text}]`, `gate: {pass, rule, signals}`, `rewrites`, `top_score` and `latency_ms`.
- `GET /api/health` returns the model names, Ollama reachability (re-checked every 5 s), whether each model is pulled, the chunk and document counts, and the gate settings.
- `GET /api/sync/status`, `POST /api/sync` back the sync panel.

## How it works

```
                  ingest / sync                                         ask
 library/*.pdf ──► pages (ledongthuc/pdf, ligatures repaired)    question ─┬─► embed ─► HNSW (or brute force) ──┐
                     │  --lang en: drop non-English sentences              └─► BM25 + synonyms ─────────────────┤
                     ▼                                                                                          ▼
                  ~800-char chunks, 150 overlap                          RRF (k=60), list leaders kept ─► top 5 + signals
                     │                                                                                          │
                     ▼                                                    evidence gate: cosine, BM25/term, agreement
                  nomic-embed-text (search_document: …)                     │ refuse ──► "Not in the library."  (no LLM call)
                     │                                                      │ borderline ──► 3 LLM rewrites ─► retrieve again ─► stricter re-gate
                     ▼                                                      ▼ pass
 data/index.json (chunks, vectors, BM25 stats, tombstones)                qwen3:8b with sources [S1] (doc, p.N) …
 data/index.hnsw (graph)                                                    │
        ▲                                                                   ▼
        │ re-index only changed docs                                      citation check ─► answer + citations
 nunatak sync ◄── Merkle diff ◄── nunatak station (LAN)                   safety question? ─► best passage from safety docs,
                  (resumable, hash-verified)                                                   only if it passes the gate on its own
```

### Evidence gate

The gate decides from retrieval alone whether the library can answer, before any LLM call. It uses three logged signals:

| Signal | Meaning |
|---|---|
| top cosine | best cosine similarity between the question and any chunk (nomic task prefixes on both sides) |
| BM25 per term | best BM25 score divided by the number of query terms, so long and short questions compare |
| agreement | the top vector chunk is also in the BM25 top 10: both methods point at the same passage |

The rules, checked in order:
1. cosine ≥ 0.68: **pass**.
2. cosine < 0.58: **refuse** (clearly off-topic).
3. In between: pass only if the lists **agree** *and* BM25 per term ≥ 1.5.

**Why these numbers.** `nunatak tune` measures the signals for every eval question once, then replays the gate (output in [eval/tune.txt](eval/tune.txt)):

- On-topic questions score 0.64–0.88 cosine; off-topic ones 0.52–0.61.
- The near-miss *"How many research stations does India operate in Antarctica?"* scores 0.646, *above* the casual *"Can anyone go fishing around Svalbard?"* (0.640).
- The best single cosine threshold therefore gets 24/25, with a margin of 0.000–0.026.
- The combined gate gets **25/25**: the near-miss is refused on BM25 per term (1.29 < 1.5) while the fishing question passes (1.53).
- Floor 0.58 sits inside the widest 25/25 plateau and refuses the four least related questions outright.

The nomic-embed-text task prefixes (`search_document:` / `search_query:`) were already in use, so the earlier 0.52–0.56 off-topic range was measured with them. The improvement comes from the combined decision, not from re-embedding.

### Wording robustness

- **Synonyms.** `data/synonyms.json` is editable and expands BM25 queries into the documents' vocabulary (*mining → mineral resources activity*, *military → warlike naval base fortification*, *nuke → nuclear explosions*).
- **List leaders.** The #1 hit of each ranked list is always kept in the top 5, so a passage that is BM25's clear winner can't be fused away by RRF. This is what makes *"Is mining allowed?"* find Protocol Article 7.
- **Query expansion.** When a question is refused but borderline (cosine within 0.10 below the pass threshold and above the floor), the LLM writes 3 formal rewrites. All phrasings are retrieved and fused, then re-gated. Rewrites inflate cosine, so an expanded query passes **only on lexical agreement** (lists agree, BM25 per term ≥ 1.5). Without that rule the India near-miss passed the gate after expansion. Rewrites are logged and shown in the UI.

### Safety mode

Questions mentioning frostbite, hypothermia, injury, fire, emergency, avalanche, crevasse, bleeding, unconscious or CO poisoning trigger safety mode.

- Retrieval for the safety box is restricted to documents tagged `safety` in `library/manifest.json`.
- The box quotes the closest passage (highest cosine) word for word with its citation, but only if that restricted retrieval passes the gate **on its own**.
- Otherwise the box says *"No emergency procedure for this in the library."*

### HNSW vector index

`internal/index/hnsw` is a hand-written HNSW with no third-party ANN code:

- layered graph, neighbour-selection heuristic, M / efConstruction at build time, efSearch at query time
- cosine distance on unit vectors, seeded level assignment (deterministic builds)
- tombstone deletes for incremental updates; saved to `data/index.hnsw`, rebuilt if stale

`nunatak bench` (defaults M=16, efConstruction=200, efSearch=64, k=5):

| Data | Queries | Recall@5 | Brute force | HNSW |
|---|---|---|---|---|
| The library, 168 chunks | 25 eval questions + 200 random chunk texts | **1.0000** | 87 µs | 90 µs |
| Synthetic: 20,000 noisy copies of the real embeddings | 200 | **1.0000** | 8.1 ms | 0.44 ms (18×) |

At 168 chunks brute force is as fast; HNSW matters as the library grows. The synthetic graph takes 32 s to build. On i.i.d. random 768-d vectors, where all distances are nearly equal, recall is poor (about 0.2). Real embeddings are clustered, which is what the synthetic set imitates. Unit tests cover graph invariants, deterministic builds, recall ≥ 0.95 on synthetic data, recall after deletes and inserts, and save/load.

### Sync (base station ↔ field laptop)

```sh
# on the base station, with the master library in ./station-library
nunatak station --library ./station-library --port 9000

# on a field laptop, while on the camp LAN
nunatak sync --from http://<station-ip>:9000
# or: nunatak serve --station http://<station-ip>:9000   and press "Sync now" in the UI
```

1. **Tree.** Both sides hash every PDF and `manifest.json` (SHA-256) into a Merkle tree sorted by file name. Each leaf hash binds the name to the file hash.
2. **Walk.** The field laptop compares roots. If they differ, it walks down only into subtrees whose hash it doesn't already have, and downloads only new or changed files.
3. **Download.** Files go to `library/.sync/*.part`. After a link drop, the next sync resumes with an HTTP Range request. Each file is verified against the station's hash, then renamed into place.
4. **Re-index.** Only the changed documents are re-ingested. Their old chunks become tombstones and new chunks are added, updating BM25 and HNSW in place; the index compacts when a third of it is tombstones. A changed `manifest.json` reloads the safety documents.
5. **Local files.** Files the station doesn't have are kept and reported.

Tested on this machine: the first sync of a 3-document field laptop fetched only the 3 missing files; a second sync matched roots in one request.

## Evaluation

`eval/questions.json` has 25 questions:

- **18 answerable:** 11 formal, 4 casual wording, 2 on the safety documents, and 1 that must cite both the Svalbard and the Antarctic Treaty.
- **7 refusals**, including near-misses.

See [eval/README.md](eval/README.md). `nunatak eval --ablation`:

| Setup | Correct answers (/18) | Correct refusals (/7) | Citation accuracy | Avg latency |
|---|---|---|---|---|
| Vectors only | 16 | 7 | 81% | 1738 ms |
| + BM25 hybrid (RRF) | 18 | 7 | 86% | 1692 ms |
| + evidence gate | 18 | 7 | 86% | 1462 ms |
| + citation check | 18 | 7 | 86% | 1445 ms |
| + query expansion (full system) | 18 | 7 | 86% | 1637 ms |

Latency is with the models loaded. The cold model load is measured separately by unloading both models first:

- **chat:** 14–17 s
- **embeddings:** 0.1–11.5 s, depending on the OS file cache

How to read the ablation:

- **Hybrid retrieval** fixes the answers: it finds Protocol Article 7 and the two-document military question.
- **The gate** doesn't change correctness on this set, because qwen3:8b already declines off-topic questions when told to. What the gate adds is that refusals no longer depend on the model's judgement, and they take about 50 ms instead of an LLM call.
- **The citation check and query expansion** change nothing on this set: the model always cites, and no answerable question falls in the borderline band. Expansion costs time on the one near-miss it rewrites. Both are safety nets for questions outside the set.
- Citation accuracy counts every citation; most "wrong" ones point at a related page, such as the Protocol's Article 25 instead of Article 7.

Per-question results are in [eval/results.md](eval/results.md).

## Code layout

```
cmd/nunatak/           CLI: ingest, serve, ask, eval, tune, bench, station, sync
internal/ingest/       PDF → pages (ligature repair, English filter) → chunks; incremental re-index
internal/embed/        Ollama embeddings client
internal/llm/          Ollama chat client
internal/ollama/       shared HTTP, timeouts (embed 60 s, chat 120 s), keep_alive, actionable errors
internal/index/        JSON store, BM25, synonyms, RRF, hybrid retriever, tombstones
internal/index/hnsw/   hand-written HNSW
internal/answer/       gate, query expansion, prompt, citation mapping + check, safety mode
internal/eval/         eval runner, ablation, threshold sweep
internal/library/      manifest, Merkle tree, station server, sync client
internal/server/       HTTP handlers, Ollama health loop
internal/sysmem/       available-RAM check (Windows / Linux, no CGO)
web/                   index.html, app.js, style.css (embedded with go:embed, no CDN)
```

## Development

```sh
go vet ./...
go test ./...
```

None of the unit tests need Ollama. Tests that read the starter library PDFs skip when `library/` is empty.

`scripts/ui-test.js` is an optional browser test (dev only; needs `playwright-core` and an installed Edge or Chrome). It checks the Offline badge, keyboard submit, citation highlights, the rewrite note, the safety box, the sync panel, the Ollama-down banner, that the page makes only localhost requests, and that there are no JS errors. Last run: 19/19 checks in headless Edge.

## Known limits

- **Text PDFs only.** Scanned pages are skipped (logged at ingest). No OCR.
- **Svalbard source is bilingual.** The Svalbard PDF prints each article in Turkish and English. `--lang en` keeps the English, but the filter is a heuristic (Turkish letters, stopword ratio).
- **Some ligatures are lost.** Ligatures encoded as control characters are repaired from the font's glyph names, but the Alaska PDF drops them entirely ("re" for "fire").
- **Physical page numbers.** Citations use physical PDF pages (1 = first page of the file), not printed page numbers.
- **Thin gate margins.** The gate defaults come from 25 questions. One answerable question passes BM25 per term by 0.03. Re-run `nunatak tune` when the library or the questions change.
- **Vocabulary gaps.** Wording far from the documents can still be refused. For example, *"My partner's fingers went white and hard"* has no safety keyword and is refused. Extend `data/synonyms.json` or the safety keywords.
- **Structural citation check.** It verifies that cited sources exist, not that they support the claim.
- **General safety guidance.** The safety documents are general US state cold-injury guidance, not a polar field manual. OSHA, NIOSH and Alaska EMS PDFs refuse scripted downloads; see `library/README.md` to add them by hand.
- **Sync has no auth.** It's meant for a trusted camp LAN. It doesn't delete files removed from the station.
- **Memory.** On a 16 GB machine with qwen3:8b loaded, free RAM drops to about 1.5 GB. Nunatak warns below 4 GB, and Ollama can be stopped by the OS under pressure.
- **Out of scope:** Raspberry Pi build, multilingual answers, auth.
