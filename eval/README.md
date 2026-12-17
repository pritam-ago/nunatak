# Eval

`questions.json` holds 25 cases: 18 answerable and 7 that must be refused.

```json
{"q": "question text", "expect": "answer" | "refuse",
 "doc": "file-name-without-.pdf", "page": 3,
 "alt":  [{"doc": "...", "page": 5}],
 "also": [{"doc": "...", "page": 1}]}
```

- `expect: "answer"`: correct if Nunatak answers and cites `doc` within ±1 page of `page` (or any `alt` page instead), plus every `also` page (cross-document questions).
- `expect: "refuse"`: correct if Nunatak replies `Not in the library.`
- Pages are physical PDF page numbers (1 = first page of the file), the same numbers ingest stores. Every expected page was checked against the extracted text, not against the retriever.

What the set covers:

| Kind | Count |
|---|---|
| Formal treaty and Protocol questions | 11 |
| Casual wording ("Is mining allowed?", "Can the army set up camp…", "set off a nuke") | 4 |
| Safety documents (frostbite rewarming, hypothermia stages) | 2 |
| Cross-document (Svalbard + Antarctic Treaty on military use) | 1 |
| Off-topic or near-miss refusals (diesel at -40°C, Longyearbyen population, Indian stations, …) | 7 |

## Commands

```sh
nunatak eval                    # full system; writes eval/results.md
nunatak eval --ablation         # vectors only → +BM25 → +gate → +citation check → +expansion
nunatak tune                    # gate threshold sweep, no LLM calls; output saved in eval/tune.txt
nunatak bench --synthetic 20000 # HNSW recall@5 and latency; output saved in eval/bench.txt
```

Latency is measured with the models already loaded. Before the questions, eval unloads both models and times the first embedding and chat calls; it reports that cold load separately.

Results from the latest run are in [results.md](results.md).
