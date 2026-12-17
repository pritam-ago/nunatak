# Nunatak

**An offline librarian for polar field teams.** Ask a question in plain language and Nunatak answers from a small local library of PDFs (treaties, safety manuals), citing the document and page for every claim. When the library doesn't cover the question, it says **"Not in the library."** instead of guessing.

It runs on one laptop with the internet switched off: one Go binary and a local LLM through [Ollama](https://ollama.com). Built for HackNorth problem 2.4, *The Polar Librarian*.

## Setup

1. **Install Go** 1.24 or newer: https://go.dev/dl/
2. **Install Ollama** (https://ollama.com/download), start it, and pull the two models:
   ```sh
   ollama pull qwen3:8b            # answers (~5 GB)
   ollama pull nomic-embed-text    # embeddings (~270 MB)
   ```
3. **Fetch the library** (the only step that needs the internet):
   ```powershell
   .\scripts\fetch-library.ps1     # Windows
   ```
   ```sh
   sh scripts/fetch-library.sh     # macOS / Linux / Git Bash
   ```
   Or drop any text PDFs into `library/`. See [library/README.md](library/README.md).
4. **Build:**
   ```sh
   go build -o nunatak.exe ./cmd/nunatak      # Windows
   go build -o nunatak ./cmd/nunatak          # macOS / Linux
   ```

From here on you can switch the internet off.

## Commands

```sh
nunatak ingest --library ./library        # PDFs -> chunks -> embeddings -> data/index.json
nunatak serve --port 8080                 # web UI at http://127.0.0.1:8080
nunatak ask "Are mineral resource activities allowed in Antarctica?"
nunatak ask --json "..."                  # full response as JSON
nunatak ask --retrieve-only "..."         # ranked passages and scores, no LLM call
nunatak eval --file eval/questions.json   # scores the eval set, writes eval/results.md
```

Flags shared by every command (each can also be set by an environment variable):

| Flag | Env | Default |
|---|---|---|
| `--ollama` | `NUNATAK_OLLAMA_URL` | `http://localhost:11434` |
| `--chat-model` | `NUNATAK_CHAT_MODEL` | `qwen3:8b` |
| `--embed-model` | `NUNATAK_EMBED_MODEL` | `nomic-embed-text` |
| `--index` | `NUNATAK_INDEX` | `data/index.json` |
| `--min-score` | `NUNATAK_MIN_SCORE` | `0.55` |
| `--top-k` | | `5` |

`serve` listens on `127.0.0.1` by default. Pass `--host 0.0.0.0` to share it with other devices on the camp network.

### HTTP API

- `POST /api/ask` with `{"question": "..."}` returns `{"answer", "refused", "refusal_reason", "safety", "safety_passage", "citations": [{"tag","doc","page","text"}], "top_score", "latency_ms"}`
- `GET /api/health` returns the model names, Ollama reachability, whether each model is pulled, the chunk count and the document list

## How it works

```
             ingest (once)                                 ask (every question)
 library/*.pdf                                question
   │ ledongthuc/pdf, per page                    │
   ▼                                             ├─► embed query ─► cosine, brute force ─┐
 pages ─► ~800-char chunks (150 overlap) ───┐    └─► BM25 (k1=1.2, b=0.75) ──────────────┤
   │                                        │                                            ▼
   ▼                                        │                         RRF (k=60) ─► top 5 chunks
 nomic-embed-text (Ollama, batched)         │                                            │
   │                                        │            best cosine < min-score? ──yes──► "Not in the library."
   ▼                                        │                                            │ no      (no LLM call)
 data/index.json  ◄── chunks + vectors + BM25 stats                                      ▼
                                                         qwen3:8b with sources [S1] (doc, p.N) …
                                                                                         │
                                                      no valid [Sx] tag, or a tag ──yes──► "Not in the library."
                                                      for a source not provided?         │ no
                                                                                         ▼
                                                                answer + citations (doc, page, passage)
```

- **Evidence gate.** If the best cosine similarity is below `--min-score`, Nunatak refuses without calling the LLM. Every query logs its top score so the threshold can be tuned; `ask --retrieve-only` shows the scores without an LLM call.
- **Citation check.** The model must tag every claim `[S1]`, `[S2]`… Answers with no valid tag, or with a tag for a source it wasn't given, are replaced by `Not in the library.` and logged.
- **Safety mode.** Questions that mention frostbite, hypothermia, injury, fire, emergency, avalanche, crevasse, bleeding, unconscious or CO poisoning set `safety: true`. The UI then shows the top retrieved passage word for word in a red *Emergency steps from the manual* box above the answer.
- **Offline.** The UI is embedded in the binary with no CDN links. The only network traffic is to Ollama on localhost.

### Code layout

```
cmd/nunatak/        CLI: ingest, serve, ask, eval
internal/ingest/    PDF -> pages -> chunks
internal/embed/     Ollama embeddings client
internal/llm/       Ollama chat client
internal/ollama/    shared HTTP, timeouts (embed 60 s, chat 120 s), actionable errors
internal/index/     JSON store, BM25, brute-force vectors, RRF, Retriever interface
internal/answer/    gate, prompt, citation mapping + check, safety mode
internal/eval/      eval runner and report
internal/server/    HTTP handlers
web/                index.html, app.js, style.css (embedded with go:embed)
```

Vector search sits behind `index.VectorSearcher`, so an HNSW index can replace brute force without touching the rest. The answer engine depends only on the `index.Retriever` and `llm.Chatter` interfaces.

## Development

```sh
go vet ./...
go test ./...
```

Unit tests cover the chunker, BM25 scoring, RRF, citation parsing, mapping and checking, the gate and safety mode (with a fake LLM), the HTTP handlers and eval scoring. None of them need Ollama.

## Known limits (MVP)

- **Text PDFs only.** Scanned pages have no text layer and are skipped (logged at ingest). No OCR.
- **Ligatures.** Some PDF fonts encode "fi", "ff" or "Th" as control characters, which are dropped, so a few words lose letters ("ratication"). Embeddings cope; BM25 misses those words.
- **Svalbard source is bilingual.** The Svalbard PDF prints each article in Turkish and English on the same page; see [library/README.md](library/README.md).
- **Page numbers are physical PDF pages** (1 = first page of the file), not the page numbers printed in the document.
- **Brute-force vector search and a JSON index.** Fine for hundreds or thousands of chunks; HNSW and a binary format come later.
- **The gate threshold is global.** 0.55 suits `nomic-embed-text` on this library (on-topic questions score about 0.75, off-topic about 0.52 to 0.56), but a near-miss question can pass the gate and then relies on the model and the citation check to refuse.
- **Vocabulary gaps.** Retrieval relies on the question's wording overlapping the text. "Is mining allowed?" misses the Protocol's ban on "mineral resource activities" and is refused, while "Are mineral resource activities allowed?" is answered and cited. A reranker or query expansion would help.
- **Thin refusal margin.** Off-topic questions score 0.52 to 0.56, just under the 0.55 gate. Ones that slip through are refused by the model and the citation check, at the cost of an LLM call. Watch the logged `top_score` as the library grows.
- **The citation check is structural.** It checks that cited sources exist, not that they support the claim.
- **Safety mode is a keyword list,** English only, and the starter library has no field safety manual yet.
- **No reranker, no multilingual support, no auth, no sync** with a base station. Those come in later phases.
